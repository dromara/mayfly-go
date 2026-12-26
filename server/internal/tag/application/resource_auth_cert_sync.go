package application

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"mayfly-go/internal/tag/application/dto"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/internal/tag/imsg"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/taskx"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/stringx"
	"reflect"
	"sort"
	"strings"
	"time"
)

// authCertHostGuard 同一宿主资源的凭证删除串行锁：跨实例互斥（Redis 不可用时按 RunGuard 口径 fail-closed）
var authCertHostGuard = &taskx.RunGuard[string]{LockTTL: 30 * time.Second}

const (
	// authCertHostGuardWait 抢锁失败后的有界等待，超时返回并发冲突业务错误而不是无限阻塞请求
	authCertHostGuardWait = 3 * time.Second
	authCertHostGuardPoll = 50 * time.Millisecond
)

func authCertHostGuardKey(resourceType int8, resourceCode string) string {
	return fmt.Sprintf("authcert-host:%d:%s", resourceType, strings.ToLower(strings.TrimSpace(resourceCode)))
}

// acquireAuthCertHostGuard 在有限时间内轮询获取宿主凭证并发锁
func acquireAuthCertHostGuard(ctx context.Context, key string) (string, error) {
	deadline := time.Now().Add(authCertHostGuardWait)
	for {
		if runId, ok := authCertHostGuard.AcquireWithRunId(key); ok {
			return runId, nil
		}
		if time.Now().After(deadline) {
			return "", errorx.NewBizI(ctx, imsg.ErrConcurrentOperation)
		}
		timer := time.NewTimer(authCertHostGuardPoll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", ctx.Err()
		case <-timer.C:
		}
	}
}

func (r *resourceAuthCertAppImpl) RelateAuthCert(ctx context.Context, params *dto.RelateAuthCert) ([]*entity.ResourceAuthCert, error) {
	return r.relateAuthCert(ctx, params, true)
}

func (r *resourceAuthCertAppImpl) SyncResourceAuthCerts(ctx context.Context, params *dto.RelateAuthCert) ([]*entity.ResourceAuthCert, error) {
	return r.relateAuthCert(ctx, params, false)
}

func (r *resourceAuthCertAppImpl) relateAuthCert(ctx context.Context, params *dto.RelateAuthCert, reconcileHost bool) ([]*entity.ResourceAuthCert, error) {
	if params == nil {
		return nil, errorx.NewBizI(ctx, imsg.ErrAuthCertRelateParamNil)
	}
	resourceCode := strings.ToLower(strings.TrimSpace(params.ResourceCode))
	resourceType := int8(params.ResourceType)
	if resourceCode == "" {
		return nil, errorx.NewBizI(ctx, imsg.ErrAuthCertResourceCodeEmpty)
	}
	if resourceType <= 0 {
		return nil, errorx.NewBizI(ctx, imsg.ErrAuthCertResourceTypeEmpty)
	}

	// 删除授权信息
	if len(params.AuthCerts) == 0 {
		logx.DebugfContext(ctx, "RelateAuthCert[%d-%s] - Remove all associated authorization credential information", resourceType, resourceCode)
		err := r.Tx(ctx, func(txCtx context.Context) error {
			if err := r.DeleteByCond(txCtx, &entity.ResourceAuthCert{ResourceCode: resourceCode, ResourceType: resourceType}); err != nil {
				return err
			}
			if reconcileHost {
				// 凭证行已全删，宿主资源重投影将凭证节点及其子树从标签树中收敛掉
				return r.reconcileHost(txCtx, resourceType, resourceCode)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		return nil, nil
	}

	// 归一与加密都不依赖数据库事务；入参不被改写，归一化副本返回给调用方投影使用
	normalized, err := normalizeAuthCerts(ctx, resourceCode, resourceType, params.AuthCerts)
	if err != nil {
		return nil, err
	}
	persisted, err := buildPersistedAuthCerts(normalized)
	if err != nil {
		return nil, err
	}
	err = r.Tx(ctx, func(txCtx context.Context) error {
		if err := r.syncAuthCertsInTx(txCtx, resourceType, resourceCode, persisted); err != nil {
			return err
		}
		if reconcileHost {
			// 凭证集合变更后，宿主资源重投影统一收敛标签子树（凭证节点增删与显示名）
			return r.reconcileHost(txCtx, resourceType, resourceCode)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return normalized, nil
}

// normalizeAuthCerts 构造归一化的凭证副本：编码小写/生成、归属资源回填、扩展字段复制、
// 公共引用编码小写归一；不修改调用方入参，避免失败重试时二次加密或重复生成编码
func normalizeAuthCerts(ctx context.Context, resourceCode string, resourceType int8, certs []*entity.ResourceAuthCert) ([]*entity.ResourceAuthCert, error) {
	normalized := make([]*entity.ResourceAuthCert, 0, len(certs))
	seen := make(map[string]struct{}, len(certs))
	for _, cert := range certs {
		if cert == nil {
			return nil, errorx.NewBizI(ctx, imsg.ErrAuthCertNil)
		}
		cp := *cert
		// 授权凭证编码即 codePath 中的凭证标识，统一归一为小写；缺省时随机生成小写标识
		cp.Code = strings.ToLower(strings.TrimSpace(cp.Code))
		if cp.Code == "" {
			cp.Code = stringx.RandLower(10)
		}
		if err := validateAuthCertCode(ctx, cp.Code); err != nil {
			return nil, err
		}
		if _, dup := seen[cp.Code]; dup {
			return nil, errorx.NewBizI(ctx, imsg.ErrAcCodeExist, "acCode", cp.Code)
		}
		seen[cp.Code] = struct{}{}
		// 资源挂载的凭证只允许私有类：公共凭证由管理员在凭证管理入口维护，
		// 禁止经资源保存/关联路径注入公共类型或把既有私有凭证改为公共凭证
		if err := validateAuthCertType(ctx, cp.Type); err != nil {
			return nil, err
		}
		if cp.Type == entity.AuthCertTypePublic {
			return nil, errorx.NewBizI(ctx, imsg.ErrPrivateAcToPublic)
		}
		if err := validateAuthCertCiphertextType(ctx, cp.CiphertextType); err != nil {
			return nil, err
		}
		cp.ResourceCode = resourceCode
		cp.ResourceType = resourceType
		cp.Extra = maps.Clone(cert.Extra)
		// 引用公共凭证时密文列存公共凭证编码（不加密）：此处仅小写归一，留空是否可沿用旧值由对账阶段按旧行判定
		if cp.CiphertextType == entity.AuthCertCiphertextTypePublic {
			cp.Ciphertext = strings.ToLower(strings.TrimSpace(cp.Ciphertext))
		}
		normalized = append(normalized, &cp)
	}
	return normalized, nil
}

// buildPersistedAuthCerts 构造落库副本并完成密文加密/敏感键清理：
// 公共引用行运行期 Extra 由被引用公共凭证整份覆盖，自身不保留敏感键
func buildPersistedAuthCerts(normalized []*entity.ResourceAuthCert) ([]*entity.ResourceAuthCert, error) {
	persisted := make([]*entity.ResourceAuthCert, 0, len(normalized))
	for _, ac := range normalized {
		cp := *ac
		cp.Extra = maps.Clone(ac.Extra)
		if cp.CiphertextType == entity.AuthCertCiphertextTypePublic {
			cp.Extra = mergeAuthCertExtra(nil, cp.Extra, 0, cp.CiphertextType)
		} else if err := cp.CiphertextEncrypt(); err != nil {
			return nil, err
		}
		persisted = append(persisted, &cp)
	}
	return persisted, nil
}

// syncAuthCertsInTx 按凭证编码对账资源名下的授权凭证行：补新增、删多余、更新既有（保留前端未回显的密文等字段）
func (r *resourceAuthCertAppImpl) syncAuthCertsInTx(ctx context.Context, resourceType int8, resourceCode string, authCerts []*entity.ResourceAuthCert) error {
	code2AuthCert := make(map[string]*entity.ResourceAuthCert, len(authCerts))
	for _, ac := range authCerts {
		code2AuthCert[ac.Code] = ac
	}
	oldAuthCert, err := r.GetRepo().SelectByCond(ctx, &entity.ResourceAuthCert{ResourceCode: resourceCode, ResourceType: resourceType})
	if err != nil {
		return err
	}

	addAcCodes, delAcCodes, unmodifyAcCodes := diffAuthCertCodes(ctx, resourceType, resourceCode, oldAuthCert, code2AuthCert)

	addAuthCerts, err := r.buildAddedAuthCerts(ctx, resourceType, resourceCode, addAcCodes, code2AuthCert)
	if err != nil {
		return err
	}
	if len(addAuthCerts) > 0 {
		logx.DebugfContext(ctx, "RelateAuthCert[%d-%s] - Add authorization credentials - [%v]", resourceType, resourceCode, addAcCodes)
		if err := r.BatchInsert(ctx, addAuthCerts); err != nil {
			return err
		}
	}

	if len(delAcCodes) > 0 {
		logx.DebugfContext(ctx, "RelateAuthCert[%d-%s] - Delete authorization credentials - [%v]", resourceType, resourceCode, delAcCodes)
		if err := r.DeleteByCond(ctx, model.NewCond().
			Eq("resource_code", resourceCode).
			Eq("resource_type", resourceType).
			In("code", delAcCodes)); err != nil {
			return err
		}
	}

	return r.updateExistingAuthCerts(ctx, resourceType, resourceCode, unmodifyAcCodes, oldAuthCert, code2AuthCert)
}

// diffAuthCertCodes 按编码集合差集区分新增、删除与不变凭证，固定排序避免 map 遍历序导致写入顺序不稳定
func diffAuthCertCodes(ctx context.Context, resourceType int8, resourceCode string, oldAuthCert []*entity.ResourceAuthCert, code2AuthCert map[string]*entity.ResourceAuthCert) (addAcCodes, delAcCodes, unmodifyAcCodes []string) {
	if len(oldAuthCert) == 0 {
		logx.DebugfContext(ctx, "RelateAuthCert[%d-%s] - There is no existing authorization credential information, the current operation is the authorization credential of the new resource", resourceType, resourceCode)
		addAcCodes = collx.MapKeys(code2AuthCert)
	} else {
		oldCodes := collx.ArrayMap(oldAuthCert, func(ac *entity.ResourceAuthCert) string {
			return ac.Code
		})
		addAcCodes, delAcCodes, unmodifyAcCodes = collx.ArrayCompare[string](collx.MapKeys(code2AuthCert), oldCodes)
	}
	sort.Strings(addAcCodes)
	sort.Strings(delAcCodes)
	sort.Strings(unmodifyAcCodes)
	return addAcCodes, delAcCodes, unmodifyAcCodes
}

// buildAddedAuthCerts 构建新增凭证行：一次 IN 查重跨资源重码并补齐缺省枚举、校验公共引用密文
func (r *resourceAuthCertAppImpl) buildAddedAuthCerts(ctx context.Context, resourceType int8, resourceCode string, addAcCodes []string, code2AuthCert map[string]*entity.ResourceAuthCert) ([]*entity.ResourceAuthCert, error) {
	if len(addAcCodes) == 0 {
		return nil, nil
	}
	// 新增凭证编码一次 IN 查重，避免逐条按编码查库；须检查全部命中行，不能因同码多行只留首行而漏掉跨资源冲突
	existingCerts, err := r.GetRepo().SelectByCond(ctx, model.NewCond().In("code", addAcCodes).OrderByAsc(model.IdColumn))
	if err != nil {
		return nil, err
	}
	crossResourceDup := make(map[string]bool)
	for _, existing := range existingCerts {
		if existing == nil {
			continue
		}
		if existing.ResourceType != resourceType || strings.ToLower(existing.ResourceCode) != resourceCode {
			crossResourceDup[strings.ToLower(existing.Code)] = true
		}
	}
	addAuthCerts := make([]*entity.ResourceAuthCert, 0, len(addAcCodes))
	for _, addAcCode := range addAcCodes {
		addAc := code2AuthCert[addAcCode]
		addAc.Id = 0
		// 新增凭证统一补齐缺省类型/密文类型，避免调用方漏传时落库非法枚举 0
		addAc.ApplyCreateDefaults()
		if crossResourceDup[addAcCode] {
			return nil, errorx.NewBizI(ctx, imsg.ErrAcCodeExist, "acCode", addAcCode)
		}
		if err := r.validatePublicRefCiphertext(ctx, addAc); err != nil {
			return nil, err
		}
		addAuthCerts = append(addAuthCerts, addAc)
	}
	return addAuthCerts, nil
}

// updateExistingAuthCerts 合并既有凭证未回显字段并显式补丁更新有变化的行
func (r *resourceAuthCertAppImpl) updateExistingAuthCerts(ctx context.Context, resourceType int8, resourceCode string, unmodifyAcCodes []string, oldAuthCert []*entity.ResourceAuthCert, code2AuthCert map[string]*entity.ResourceAuthCert) error {
	if len(unmodifyAcCodes) == 0 {
		return nil
	}
	// 旧凭证编码 -> 旧凭证
	oldCode2AuthCert := collx.ArrayToMap(oldAuthCert, func(ac *entity.ResourceAuthCert) string {
		return ac.Code
	})
	for _, unmodifyAcCode := range unmodifyAcCodes {
		unmodifyAc := code2AuthCert[unmodifyAcCode]
		oldAc := oldCode2AuthCert[unmodifyAcCode]
		next := mergedAuthCert(oldAc, unmodifyAc)
		// 密文类型切换后旧密文不再适用：本次未提供新密文时必须报错，不能沿用旧密文
		// （切换到公共引用时由 validatePublicRefCiphertext 报引用编码缺失）
		if oldAc.CiphertextType != 0 && next.CiphertextType != oldAc.CiphertextType &&
			next.CiphertextType != entity.AuthCertCiphertextTypePublic && unmodifyAc.Ciphertext == "" {
			return errorx.NewBizI(ctx, imsg.ErrAuthCertCiphertextRequired)
		}
		if err := r.validatePublicRefCiphertext(ctx, next); err != nil {
			return err
		}
		if authCertUnchanged(oldAc, next) {
			continue
		}

		logx.DebugfContext(ctx, "RelateAuthCert[%d-%s] - Update Authorization credential - [%v]", resourceType, resourceCode, unmodifyAcCode)
		patch := base.NewPatch().
			Set("username", next.Username).
			Set("ciphertext", next.Ciphertext).
			Set("remark", next.Remark).
			Set("extra", next.Extra)
		if next.Type != 0 {
			patch = patch.Set("type", next.Type)
		}
		if next.CiphertextType != 0 {
			patch = patch.Set("ciphertext_type", next.CiphertextType)
		}
		if err := r.UpdateColsByCond(ctx, patch, model.NewCond().Eq(model.IdColumn, oldAc.Id)); err != nil {
			return err
		}
	}
	return nil
}

// mergedAuthCert 生成既有凭证的待写快照：未回显的密文与敏感扩展键沿用旧值，其余字段以本次提交为准。
// 密文类型缺省（0）沿用旧值。
func mergedAuthCert(old, next *entity.ResourceAuthCert) *entity.ResourceAuthCert {
	merged := *next
	if merged.Type == 0 {
		merged.Type = old.Type
	}
	if merged.CiphertextType == 0 {
		merged.CiphertextType = old.CiphertextType
	}
	// 密文留空沿用旧值：仅密文类型未切换（或旧行未记录类型）时有效；
	// 切换密文类型后旧密文语义不匹配，不得继承（由调用方要求重新提供密文）
	if merged.Ciphertext == "" && (merged.CiphertextType == old.CiphertextType || old.CiphertextType == 0) {
		merged.Ciphertext = old.Ciphertext
	}
	merged.Extra = mergeAuthCertExtra(old.Extra, next.Extra, old.CiphertextType, merged.CiphertextType)
	return &merged
}

// mergeAuthCertExtra 合并凭证扩展字段：以旧值为底，本次提交的非零值覆盖、零值删除提交侧键；
// 空值敏感键按类型沿用旧值（私钥口令仅私钥类型沿用，redis 哨兵口令与密文类型无关）；
// 公共引用行清空全部敏感键：运行期 Extra 由被引用公共凭证整份覆盖，自身不存敏感值
func mergeAuthCertExtra(oldExtra, nextExtra collx.M, oldType, newType entity.AuthCertCiphertextType) collx.M {
	oldData := model.ExtraData{Extra: oldExtra}
	merged := oldData.Clone()
	for k, v := range nextExtra {
		merged.SetExtraValue(k, v)
	}
	if newType == entity.AuthCertCiphertextTypePublic {
		merged.SetExtraValue(entity.ExtraKeyPassphrase, "")
		merged.SetExtraValue(entity.ExtraKeyRedisNodePassword, "")
		return merged.Extra
	}
	if newType == entity.AuthCertCiphertextTypePrivateKey {
		if merged.GetExtraString(entity.ExtraKeyPassphrase) == "" && oldType == newType {
			merged.SetExtraValue(entity.ExtraKeyPassphrase, oldData.GetExtraString(entity.ExtraKeyPassphrase))
		}
	} else {
		merged.SetExtraValue(entity.ExtraKeyPassphrase, "")
	}
	if merged.GetExtraString(entity.ExtraKeyRedisNodePassword) == "" {
		merged.SetExtraValue(entity.ExtraKeyRedisNodePassword, oldData.GetExtraString(entity.ExtraKeyRedisNodePassword))
	}
	return merged.Extra
}

// authCertUnchanged 判断更新后的凭证与库中旧行是否完全一致（避免无变化时逐条写库）
func authCertUnchanged(old, next *entity.ResourceAuthCert) bool {
	if old == nil || next == nil {
		return false
	}
	if old.Type != next.Type || old.CiphertextType != next.CiphertextType ||
		old.Username != next.Username || old.Ciphertext != next.Ciphertext || old.Remark != next.Remark {
		return false
	}
	if len(old.Extra) == 0 && len(next.Extra) == 0 {
		return true
	}
	return reflect.DeepEqual(old.Extra, next.Extra)
}

// reconcilePublicRefHosts 重投影引用了指定公共凭证的全部宿主资源（同一事务内调用），
// 使公共凭证可读名变更同步到引用方资源的凭证节点显示名。
func (r *resourceAuthCertAppImpl) reconcilePublicRefHosts(ctx context.Context, publicCode string) error {
	refCode := strings.ToLower(strings.TrimSpace(publicCode))
	if refCode == "" {
		return nil
	}
	refs, err := r.GetRepo().SelectByCond(ctx, &entity.ResourceAuthCert{
		Ciphertext:     refCode,
		CiphertextType: entity.AuthCertCiphertextTypePublic,
	})
	if err != nil {
		return err
	}
	type hostKey struct {
		resourceType int8
		resourceCode string
	}
	seen := make(map[hostKey]struct{}, len(refs))
	for _, ref := range refs {
		if ref == nil || ref.ResourceCode == "" {
			continue
		}
		key := hostKey{resourceType: ref.ResourceType, resourceCode: ref.ResourceCode}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		if err := r.reconcileHost(ctx, ref.ResourceType, ref.ResourceCode); err != nil {
			return err
		}
	}
	return nil
}

// reconcileHost 让资源侧投影写者按宿主资源重算标签子树（同一事务内调用）；公共凭证等无宿主绑定不重算
func (r *resourceAuthCertAppImpl) reconcileHost(ctx context.Context, resourceType int8, resourceCode string) error {
	if r.tagProjector == nil || resourceType <= 0 || resourceCode == "" {
		return nil
	}
	return r.tagProjector.ReconcileResource(ctx, resourceType, resourceCode)
}

// validatePublicRefCiphertext 校验并归一公共凭证引用编码：引用行密文列必须是非空、且库中存在唯一公共凭证的编码
func (r *resourceAuthCertAppImpl) validatePublicRefCiphertext(ctx context.Context, rac *entity.ResourceAuthCert) error {
	if rac.CiphertextType != entity.AuthCertCiphertextTypePublic {
		return nil
	}
	rac.Ciphertext = strings.ToLower(strings.TrimSpace(rac.Ciphertext))
	if rac.Ciphertext == "" {
		return errorx.NewBizI(ctx, imsg.ErrPublicAcRefCodeEmpty)
	}
	pubCerts, err := r.GetRepo().SelectByCond(ctx, &entity.ResourceAuthCert{Code: rac.Ciphertext, Type: entity.AuthCertTypePublic})
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return errorx.NewBizI(ctx, imsg.ErrPublicAcNotExist, "acCode", rac.Ciphertext)
		}
		return err
	}
	if len(pubCerts) != 1 {
		return errorx.NewBizI(ctx, imsg.ErrPublicAcNotExist, "acCode", rac.Ciphertext)
	}
	return nil
}

// normalizePublicRefOrEncrypt 归一公共凭证引用编码，或对非公共凭证密文加密。
func (r *resourceAuthCertAppImpl) normalizePublicRefOrEncrypt(ctx context.Context, rac *entity.ResourceAuthCert) error {
	if rac.CiphertextType == entity.AuthCertCiphertextTypePublic {
		return r.validatePublicRefCiphertext(ctx, rac)
	}
	return rac.CiphertextEncrypt()
}
