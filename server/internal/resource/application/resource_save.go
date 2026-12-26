package application

import (
	"context"
	"errors"
	"fmt"
	"mayfly-go/internal/resource/application/dto"
	"mayfly-go/internal/resource/domain/entity"
	"mayfly-go/internal/resource/imsg"
	tagdto "mayfly-go/internal/tag/application/dto"
	tagentity "mayfly-go/internal/tag/domain/entity"
	tagimsg "mayfly-go/internal/tag/imsg"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/stringx"
	"slices"
	"strings"
)

// 资源保存：目标解析、归一化与校验、落库与变更记录、保存后通知。

const (
	// maxPageSize 列表分页单页上限（超限回落默认页大小）
	maxPageSize = 200
	// defaultPageSize 列表默认页大小
	defaultPageSize = 10
	// createCodeRetry 新增资源 code 随机串冲突时的最大重试次数
	createCodeRetry = 5
	// codeSuffixLen 新增资源 code 随机后缀长度（CodePrefix + 10 <= 32 由注册期自检保证）
	codeSuffixLen = 10
)

// saveTarget 保存目标解析结果（请求校验 + 旧行加载 + 类型运行时/自定义属性定义）
type saveTarget struct {
	isCreate   bool
	typ        int8
	rt         *typeRuntime
	customDefs []*entity.ResourceAttrDef
}

func (s *resourceAppImpl) Save(ctx context.Context, req *dto.SaveReq) (*dto.ResourceVO, error) {
	tgt, err := s.resolveSaveTarget(ctx, req)
	if err != nil {
		return nil, err
	}
	attempts := 1
	if tgt.isCreate {
		attempts = createCodeRetry
	}
	var lastErr error
	var resultCode string
	for attempt := 0; attempt < attempts; attempt++ {
		createdCode := ""
		if tgt.isCreate {
			createdCode = tgt.rt.def.CodePrefix + stringx.RandLower(codeSuffixLen)
		}
		err = base.Tx(ctx, func(txCtx context.Context) error {
			run := &saveRun{s: s, ctx: txCtx, req: req, tgt: tgt, createdCode: createdCode}
			if err := run.prepare(); err != nil {
				return err
			}
			if err := run.build(); err != nil {
				return err
			}
			if err := run.normalizeAndValidate(); err != nil {
				return err
			}
			if err := run.persist(); err != nil {
				return err
			}
			resultCode = run.nr.Code
			// 提交后通知（回调内吞错，避免 ErrAfterCommit 把已提交判成失败）
			s.notifyAfterSave(txCtx, tgt.rt, run.nr)
			return nil
		})
		if err == nil {
			break
		}
		if errors.Is(err, errCodeConflict) {
			lastErr = ErrResourceExist
			continue
		}
		return nil, err
	}
	if err != nil {
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, err
	}
	return s.savedVO(ctx, tgt.typ, tgt.rt, resultCode)
}

// resolveSaveTarget 解析保存目标：校验请求体、定位旧行（修改时以库中旧行类型为准）、
// 取类型运行时与自定义属性定义。
func (s *resourceAppImpl) resolveSaveTarget(ctx context.Context, req *dto.SaveReq) (*saveTarget, error) {
	if req == nil {
		return nil, newAttrErr(ErrInvalidAttr, imsg.ErrRequestBodyRequired, "request required")
	}
	if req.Status != nil {
		return nil, newAttrErr(ErrInvalidAttr, imsg.ErrStatusViaSave, "status cannot be modified via save")
	}
	tgt := &saveTarget{isCreate: req.Code == "", typ: req.Type}
	if tgt.isCreate {
		if !IsManagedType(tgt.typ) {
			return nil, ErrTypeNotRegistered
		}
	} else {
		// 修改：以库中旧行类型为准，不信请求体 type
		old, err := s.loadLiveResource(ctx, req.Code)
		if err != nil {
			return nil, err
		}
		tgt.typ = old.Type
	}
	rt, err := getRuntime(tgt.typ)
	if err != nil {
		return nil, err
	}
	tgt.rt = rt
	// 修改时请求体 type 与旧行不一致直接报错（防止伪造类型绕过权限/校验）
	if !tgt.isCreate && req.Type != 0 && req.Type != tgt.typ {
		return nil, newAttrErr(ErrInvalidAttr, imsg.ErrResTypeImmutable, "type cannot be changed")
	}
	customDefs, err := s.customDefs(ctx, tgt.typ)
	if err != nil {
		return nil, err
	}
	tgt.customDefs = customDefs
	return tgt, nil
}

// saveRun 单次保存事务内的执行上下文（按 prepare → build → normalizeAndValidate → persist 顺序流转）
type saveRun struct {
	s              *resourceAppImpl
	ctx            context.Context
	req            *dto.SaveReq
	tgt            *saveTarget
	createdCode    string
	state          *entity.ResourceTypeState
	old            *entity.Resource
	nr             *entity.Resource
	secretsPlain   map[string]string
	secretChanged  bool
	effectiveCerts []*tagentity.ResourceAuthCert
	effectiveTags  []string
	diff           []diffItem
}

// prepare 事务内准备：类型状态就绪 + schemaVersion 校验 + 修改时重读旧行并做可达校验
func (r *saveRun) prepare() error {
	s, ctx, req, tgt := r.s, r.ctx, r.req, r.tgt
	state, err := s.ensureReadyState(ctx, tgt.typ, tgt.rt, tgt.customDefs)
	if err != nil {
		return err
	}
	if req.SchemaVersion != nil && req.SchemaVersion.Int64() != state.SchemaVersion {
		return ErrSchemaOutdated
	}
	r.state = state
	if tgt.isCreate {
		return nil
	}
	old, err := s.loadLiveResource(ctx, req.Code)
	if err != nil {
		return err
	}
	if old.Type != tgt.typ {
		return ErrInvalidAttr
	}
	// 修改前校验对象可达：无该资源团队授权账号即使持有功能权限码也不能改（方案 5.4 步骤 a）
	if err := s.checkAccess(ctx, old.Type, old.Code, true); err != nil {
		return err
	}
	r.old = old
	return nil
}

// build 组装待写入实体：公共列 + extra 合并（merge-patch）+ 敏感值合并
func (r *saveRun) build() error {
	req, tgt := r.req, r.tgt
	nr := &entity.Resource{ResourcePublic: entity.ResourcePublic{Type: tgt.typ, Status: entity.StatusEnable}}
	if tgt.isCreate {
		nr.Code = r.createdCode
	} else {
		// 更新基于旧行拷贝（保留 id/审计/状态/凭证关联等）
		cp := *r.old
		cp.Extra = r.old.Extra.Clone()
		nr = &cp
	}
	// 公共列
	nr.Name = strings.TrimSpace(req.Name)
	nr.Variant = strings.TrimSpace(req.Variant)
	nr.Host = strings.TrimSpace(req.Host)
	nr.Port = req.Port
	nr.SshTunnelMachineCode = strings.ToLower(strings.TrimSpace(req.SshTunnelMachineCode))
	nr.Remark = req.Remark
	// extra 合并（merge-patch）+ 敏感值合并
	secretsPlain, secretChanged, err := applyExtraAndSecrets(r.old, nr, req.Extra, req.Secrets, req.SecretsClear, tgt.rt, tgt.customDefs)
	if err != nil {
		return err
	}
	r.nr, r.secretChanged, r.secretsPlain = nr, secretChanged, secretsPlain
	return nil
}

// applyExtraAndSecrets 合并 extra（merge-patch）与敏感值，回填 nr 并返回解码后的明文映射与密文变更标记
func applyExtraAndSecrets(old, nr *entity.Resource, extra map[string]any, secrets map[string]string, secretsClear []string,
	rt *typeRuntime, customDefs []*entity.ResourceAttrDef) (map[string]string, bool, error) {
	mergedExtra, err := mergeExtra(oldExtra(old), extra, rt, customDefs)
	if err != nil {
		return nil, false, err
	}
	cleanConditionalAttrs(mergedExtra, &rt.def, nr.Variant)
	nr.Extra = mergedExtra
	cipher, keys, secretChanged, err := MergeSecrets(old, secrets, secretsClear, secretAttrKeys(rt, customDefs))
	if err != nil {
		return nil, false, err
	}
	nr.SecretAttrs = cipher
	nr.SecretKeys = keys
	secretsPlain, err := decodeSecrets(cipher)
	if err != nil {
		return nil, false, err
	}
	return secretsPlain, secretChanged, nil
}

// normalizeAndValidate 构造保存上下文、执行类型归一化与全量校验（属性/凭证/隧道/类型自定义）
func (r *saveRun) normalizeAndValidate() error {
	s, ctx, req, tgt, old, nr := r.s, r.ctx, r.req, r.tgt, r.old, r.nr
	def := &tgt.rt.def
	// 有效凭证 / 标签集合（nil=保留现有，空数组=清空，非空=以列表为准）
	certs, err := resolveEffectiveCerts(ctx, s, def, req, old)
	if err != nil {
		return err
	}
	tags, err := resolveEffectiveTags(ctx, s, req, old)
	if err != nil {
		return err
	}
	// 资源分组必填：新增或显式下发标签时必须至少归属一个分组（Tags 为 nil 的更新沿用既有挂载）
	if (tgt.isCreate || req.Tags != nil) && len(parentTagPaths(tags)) == 0 {
		return NewAttrErr(ErrInvalidAttr, tagimsg.ErrResourceTagParentRequired, "resource must belong to at least one resource group")
	}
	r.effectiveCerts, r.effectiveTags = certs, tags
	sc := &SaveContext{AuthCerts: r.effectiveCerts}
	// 归一化（可能改写敏感属性，如关闭 TLS 清空证书材料；因此必须重算明文与变更标记）
	secretsPlain, secretChanged, err := applyNormalizer(ctx, tgt.rt, old, nr, sc, r.secretsPlain, r.secretChanged)
	if err != nil {
		return err
	}
	r.secretsPlain, r.secretChanged = secretsPlain, secretChanged
	// 变更判定必须在归一化之后：normalizer 可能拼装/清理字段（如节点列表写回 host、
	// 关闭 TLS 清证书），归一化前算的 diff 会漏掉这些真实变更
	r.diff = buildDiff(old, nr)
	// 校验
	if err := validateResource(nr, tgt.rt, tgt.customDefs, r.secretsPlain); err != nil {
		return err
	}
	if def.Capabilities.RequireAuthCert && len(r.effectiveCerts) == 0 {
		return newAttrErr(ErrInvalidAttr, imsg.ErrAuthCertRequired, "at least one auth cert is required")
	}
	if err := s.validateTunnelRef(ctx, nr); err != nil {
		return err
	}
	if v := tgt.rt.validator.get(); v != nil {
		if err := v.ValidateSave(ctx, old, nr, sc); err != nil {
			return err
		}
	}
	return nil
}

// persist 落库主表与派生数据：身份查重、主表写入、凭证关联、标签子树、检索索引、变更记录、并发状态复核
func (r *saveRun) persist() error {
	s, ctx, req, tgt, nr := r.s, r.ctx, r.req, r.tgt, r.nr
	// 身份计算与预查重（排除自身）
	identity, err := computeIdentity(&tgt.rt.def, nr)
	if err != nil {
		return err
	}
	nr.IdentityKey = identity
	dup, err := resExistsIdentity(ctx, s.resourceRepo, tgt.typ, identity, nr.Code)
	if err != nil {
		return err
	}
	if dup {
		return ErrResourceExist
	}
	// 写入主表
	if err := r.writeEntity(); err != nil {
		return err
	}
	// 凭证关联：nil=保留（跳过调用），空数组=清空，非空=以列表为准。
	// 仅同步凭证事实行，标签树由下面的统一投影一次性重建
	if tgt.rt.def.Capabilities.UsesAuthCert && req.AuthCerts != nil {
		normalized, err := s.authCertApp.SyncResourceAuthCerts(ctx, &tagdto.RelateAuthCert{
			ResourceCode: nr.Code,
			ResourceType: tagentity.TagType(tgt.typ),
			AuthCerts:    req.AuthCerts,
		})
		if err != nil {
			return err
		}
		// 归一化副本（含生成的凭证编码、公共引用小写归一）用于下方标签投影，确保投影与落库一致
		r.effectiveCerts = normalized
	}
	// 标签子树（含凭证节点 / 业务子树）：仅创建或标签相关字段变更时重建，
	// 只改 remark/TLS 等无关字段时跳过整树对账
	if r.needSyncResourceTags() {
		if err := s.syncResourceTags(ctx, tgt.rt, nr, r.effectiveCerts, r.effectiveTags, tgt.isCreate); err != nil {
			return err
		}
	}
	// 检索索引（先删后插）
	if err := rebuildIndex(ctx, s.indexRepo, nr, tgt.rt, tgt.customDefs); err != nil {
		var dup *attrIndexConflict
		if errors.As(err, &dup) {
			return newAttrErr(ErrAttrValueDuplicate, imsg.ErrAttrValueDuplicate, dup.Error(), "key", dup.key, "value", dup.val)
		}
		return err
	}
	// 变更记录（与 SaveContext.ChangedKeys 复用同一份归一化后的 diff，不重复计算）
	if err := s.recordChange(ctx, nr, r.diff, tgt.isCreate); err != nil {
		return err
	}
	// 提交前校验模型状态未变（避免重建期间按旧定义写入）
	curState, err := s.ensureReadyState(ctx, tgt.typ, tgt.rt, tgt.customDefs)
	if err != nil {
		return err
	}
	if curState.SchemaVersion != r.state.SchemaVersion {
		return ErrSchemaOutdated
	}
	return nil
}

// writeEntity 写入主表并把唯一/索引冲突映射为统一业务错误
func (r *saveRun) writeEntity() error {
	s, ctx, nr := r.s, r.ctx, r.nr
	if r.tgt.isCreate {
		if err := s.resourceRepo.Insert(ctx, nr); err != nil {
			switch uniqueConflictOf(err) {
			case conflictCode:
				return errCodeConflict
			case conflictIdentity:
				return ErrResourceExist
			}
			return err
		}
		return nil
	}
	if err := s.resourceRepo.Update(ctx, nr, r.secretChanged); err != nil {
		// 更新只写 t_resource，其上仅有 code / identity 两个唯一索引，不会出现属性索引冲突
		switch uniqueConflictOf(err) {
		case conflictIdentity:
			return ErrResourceExist
		}
		return err
	}
	return nil
}

// needSyncResourceTags 判断本次保存是否需要重建资源标签子树：
// 新增必建；修改时名称、标签集合或凭证集合（任一请求显式下发）变化必重建；
// 挂有 TagNodeProvider 的类型，其子树可依赖资源的任意字段（extra/variant/tls 等），
// 只要有实质变更（diff 非空）就重建；无 provider 的类型子树只由名称/标签/凭证决定，
// 其余字段（remark/TLS/extra 等）变化可安全跳过整树对账。
func (r *saveRun) needSyncResourceTags() bool {
	if r.tgt.isCreate {
		return true
	}
	if r.req.Tags != nil || (r.tgt.rt.def.Capabilities.UsesAuthCert && r.req.AuthCerts != nil) {
		return true
	}
	if r.old == nil || r.old.Name != r.nr.Name {
		return true
	}
	return len(r.tgt.rt.tagNodeProviders) > 0 && len(r.diff) > 0
}

// resolveEffectiveCerts 解析本次保存的有效凭证集合（nil=保留现有，空数组=清空，非空=以列表为准）
func resolveEffectiveCerts(ctx context.Context, s *resourceAppImpl, def *TypeDef, req *dto.SaveReq, old *entity.Resource) ([]*tagentity.ResourceAuthCert, error) {
	if !def.Capabilities.UsesAuthCert {
		return nil, nil
	}
	if req.AuthCerts != nil {
		return req.AuthCerts, nil
	}
	if old != nil {
		return s.listAuthCerts(ctx, old.Type, old.Code)
	}
	return nil, nil
}

// resolveEffectiveTags 解析本次保存的有效标签集合（nil=保留现有，空数组=清空，非空=以列表为准）
func resolveEffectiveTags(ctx context.Context, s *resourceAppImpl, req *dto.SaveReq, old *entity.Resource) ([]string, error) {
	if req.Tags != nil {
		return req.Tags, nil
	}
	if old != nil {
		return s.listTagPaths(ctx, old.Type, old.Code)
	}
	return nil, nil
}

// validateTunnelRef 隧道引用校验：非空必须指向存活且声明可作隧道入口的资源，且不能指向自身
func (s *resourceAppImpl) validateTunnelRef(ctx context.Context, nr *entity.Resource) error {
	if nr.SshTunnelMachineCode == "" {
		return nil
	}
	if nr.SshTunnelMachineCode == nr.Code {
		return newAttrErr(ErrInvalidAttr, imsg.ErrResTunnelSelf, "ssh tunnel cannot point to itself")
	}
	tunnel, err := resByCode(ctx, s.resourceRepo, nr.SshTunnelMachineCode)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return newAttrErr(ErrInvalidAttr, imsg.ErrTunnelNotFound, "ssh tunnel machine not found")
		}
		return err
	}
	tunnelDef, err := GetTypeDef(tunnel.Type)
	if err != nil {
		return err
	}
	if !tunnelDef.Capabilities.TunnelProvider {
		return newAttrErr(ErrInvalidAttr, imsg.ErrTunnelNotFound, "ssh tunnel machine not found")
	}
	// 类型声明了「哪些子类型可作隧道」时按声明收口（如机器只有 ssh 能建隧道）；
	// 未声明则该类型全部子类型都可作隧道
	if variants := tunnelDef.Capabilities.TunnelVariants; len(variants) > 0 && !slices.Contains(variants, tunnel.Variant) {
		return newAttrErr(ErrInvalidAttr, imsg.ErrTunnelVariantNotSupported,
			fmt.Sprintf("ssh tunnel target variant %q cannot act as a tunnel", tunnel.Variant), "variant", tunnel.Variant)
	}
	return nil
}

// savedVO 读取保存后的资源并转 VO
func (s *resourceAppImpl) savedVO(ctx context.Context, typ int8, rt *typeRuntime, code string) (*dto.ResourceVO, error) {
	res, err := resByCode(ctx, s.resourceRepo, code)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, ErrResourceNotFound
		}
		return nil, err
	}
	state, err := s.getState(ctx, typ, rt)
	if err != nil {
		return nil, err
	}
	return s.toVO(ctx, res, rt, state)
}

// applyNormalizer 执行类型归一化并重算敏感值明文与密文变更标记（保存与测试连接共用）。
//
// 归一化可能改写敏感属性（如关闭 TLS 清空证书材料），因此必须基于最终状态重算，
// 保证后续校验与写库（secret_attrs 是否落列）口径一致；dry-run 与落库走同一实现不会分叉。
// 无归一化器时原样返回（明文已由合并阶段解码）。
func applyNormalizer(ctx context.Context, rt *typeRuntime, old, nr *entity.Resource, sc *SaveContext,
	secretsPlain map[string]string, secretChanged bool) (map[string]string, bool, error) {
	n := rt.normalizer.get()
	if n == nil {
		return secretsPlain, secretChanged, nil
	}
	if err := n.NormalizeSave(ctx, old, nr, sc); err != nil {
		return nil, false, err
	}
	plain, err := decodeSecrets(nr.SecretAttrs)
	if err != nil {
		return nil, false, err
	}
	if old == nil {
		secretChanged = secretChanged || nr.SecretAttrs != ""
	} else {
		secretChanged = secretChanged || nr.SecretAttrs != old.SecretAttrs
	}
	return plain, secretChanged, nil
}

func oldExtra(old *entity.Resource) collx.M {
	if old == nil {
		return collx.M{}
	}
	return old.Extra
}
