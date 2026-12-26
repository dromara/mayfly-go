package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mayfly-go/internal/resource/application/dto"
	"mayfly-go/internal/resource/domain/entity"
	"mayfly-go/internal/resource/domain/repository"
	"mayfly-go/internal/resource/imsg"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/ioc"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/validatorx"
	"regexp"
	"strings"
)

// ResourceAttrDefService 自定义属性定义管理（含定义变更触发的索引重建与值清理）
type ResourceAttrDefService interface {
	List(ctx context.Context, resourceType int8) ([]*entity.ResourceAttrDef, error)
	Save(ctx context.Context, req *dto.AttrDefSaveReq) (*entity.ResourceAttrDef, error)
	Delete(ctx context.Context, id uint64) error
	GetState(ctx context.Context, typ int8) (*entity.ResourceTypeState, error)
	// DataTypeCaps 数据类型能力声明（前端属性录入界面的唯一判据来源）
	DataTypeCaps() []entity.AttrDataTypeCaps
	// RecoverInterruptedRebuild 启动期调用：把上次进程中断残留的 rebuilding 状态重置为 failed
	RecoverInterruptedRebuild(ctx context.Context) error
}

type attrDefAppImpl struct {
	attrDefRepo  repository.AttrDef   `inject:"T"`
	resourceRepo repository.Resource  `inject:"T"`
	indexRepo    repository.AttrIndex `inject:"T"`
	stateRepo    repository.TypeState `inject:"T"`
}

var _ ResourceAttrDefService = (*attrDefAppImpl)(nil)

func InitAttrDefIoc() {
	ioc.Register(new(attrDefAppImpl))
}

func GetResourceAttrDefApp() ResourceAttrDefService {
	return ioc.Get[ResourceAttrDefService]()
}

// maxLastErrorLen 类型状态 LastError 落库截断长度（避免异常堆栈撑爆列宽）
const maxLastErrorLen = 500

func (s *attrDefAppImpl) List(ctx context.Context, resourceType int8) ([]*entity.ResourceAttrDef, error) {
	if resourceType == 0 {
		return attrDefsAll(ctx, s.attrDefRepo)
	}
	return attrDefsByType(ctx, s.attrDefRepo, resourceType)
}

func (s *attrDefAppImpl) GetState(ctx context.Context, typ int8) (*entity.ResourceTypeState, error) {
	st, err := s.stateRepo.Get(ctx, typ)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			// 与资源应用层 getState 口径一致：无状态行时按当前定义现算 schemaVersion
			rt, rerr := getRuntime(typ)
			if rerr != nil {
				return nil, rerr
			}
			return defaultTypeState(ctx, s.attrDefRepo, typ, rt)
		}
		return nil, err
	}
	return st, nil
}

// attrKeyRegex 属性标识格式取自 entity.AttrKeyPattern（前端录入校验同源读同一份声明）
var attrKeyRegex = regexp.MustCompile(entity.AttrKeyPattern)

func (s *attrDefAppImpl) DataTypeCaps() []entity.AttrDataTypeCaps {
	return entity.AttrDataTypeCapsList()
}

// validateAttrPayload 校验 options / rules 两段声明本身是否合法、且与数据类型匹配。
//
// 为什么必须在定义期拦住（而不是留到写值时）：读取链 customAttrDefToAttr 对解析失败是
// 静默跳过的（options 解析失败 → 下拉无候选；rules 解析失败 → 规则完全不生效）。于是
// 「保存成功、界面看得到这条属性、但它的能力一点作用都没有」成为一条无报错的失效路径，
// 用户与运维都无从发现。同理，给数值类型声明 pattern、给文本类型声明 min/max 也是
// 永不生效的配置，一并拒绝。
func validateAttrPayload(caps entity.AttrDataTypeCaps, options, rules string) error {
	if opts := strings.TrimSpace(options); opts != "" {
		if !caps.RequiresOptions {
			return newAttrErr(ErrInvalidAttr, imsg.ErrAttrOptionsOnlyEnum, "options is only meaningful for enum/multiEnum")
		}
		var parsed []AttrOption
		if err := json.Unmarshal([]byte(opts), &parsed); err != nil {
			return newAttrErr(ErrInvalidAttr, imsg.ErrAttrOptionsInvalidJson, fmt.Sprintf("options must be a JSON array: %v", err), "dataType", caps.Value)
		}
		if len(parsed) == 0 {
			return newAttrErr(ErrInvalidAttr, imsg.ErrAttrOptionsEmpty, "options cannot be an empty array")
		}
		seen := make(map[string]bool, len(parsed))
		for _, o := range parsed {
			value := strings.TrimSpace(fmt.Sprint(o.Value))
			if o.Value == nil || value == "" {
				return newAttrErr(ErrInvalidAttr, imsg.ErrAttrOptionValueEmpty, "option value cannot be empty")
			}
			if strings.TrimSpace(o.Label) == "" {
				return newAttrErr(ErrInvalidAttr, imsg.ErrAttrOptionLabelEmpty, "option label cannot be empty")
			}
			if seen[value] {
				return newAttrErr(ErrInvalidAttr, imsg.ErrAttrOptionValueDuplicate, fmt.Sprintf("duplicate option value %q", value), "value", value)
			}
			seen[value] = true
		}
	}

	rs := strings.TrimSpace(rules)
	if rs == "" {
		return nil
	}
	var parsed AttrRules
	if err := json.Unmarshal([]byte(rs), &parsed); err != nil {
		return newAttrErr(ErrInvalidAttr, imsg.ErrAttrRulesInvalidJson, fmt.Sprintf("rules must be a JSON object: %v", err))
	}
	if parsed.HasStringRules() && !caps.RulesString {
		return newAttrErr(ErrInvalidAttr, imsg.ErrAttrRulesNoStringRule, fmt.Sprintf("data type %s does not support pattern/length rules", caps.Value), "dataType", caps.Value)
	}
	if parsed.HasNumericRules() && !caps.RulesNumeric {
		return newAttrErr(ErrInvalidAttr, imsg.ErrAttrRulesNoNumericRule, fmt.Sprintf("data type %s does not support min/max rules", caps.Value), "dataType", caps.Value)
	}
	// 规则定义合法性（正则可编译、长度区间、数值区间）统一由 validatorx.Rules 校验
	if err := parsed.ValidateDefinition(); err != nil {
		switch {
		case errors.Is(err, validatorx.ErrRulePatternInvalid):
			return newAttrErr(ErrInvalidAttr, imsg.ErrAttrRulesPatternInvalid, fmt.Sprintf("invalid pattern: %v", err))
		case errors.Is(err, validatorx.ErrRuleLengthRange):
			return newAttrErr(ErrInvalidAttr, imsg.ErrAttrRulesMinLenGtMaxLen, "invalid length range")
		case errors.Is(err, validatorx.ErrRuleRange):
			return newAttrErr(ErrInvalidAttr, imsg.ErrAttrRulesMinGtMax, "invalid numeric range")
		default:
			return newAttrErr(ErrInvalidAttr, imsg.ErrInvalidAttrGeneric, fmt.Sprintf("invalid rules: %v", err))
		}
	}
	// 枚举的值域由 options 决定，再叠 pattern 会让「合法选项」被规则判非法，属自相矛盾
	if parsed.Pattern != "" && caps.RequiresOptions {
		return newAttrErr(ErrInvalidAttr, imsg.ErrAttrRulesPatternOnEnum, fmt.Sprintf("%s value range is defined by options, pattern is not allowed", caps.Value), "dataType", caps.Value)
	}
	return nil
}

func (s *attrDefAppImpl) Save(ctx context.Context, req *dto.AttrDefSaveReq) (*entity.ResourceAttrDef, error) {
	if req == nil {
		return nil, ErrInvalidAttr
	}
	if req.Label == "" {
		return nil, newAttrErr(ErrInvalidAttr, imsg.ErrAttrLabelEmpty, "label cannot be empty")
	}
	if req.ResourceType != 0 && !IsManagedType(req.ResourceType) {
		return nil, ErrTypeNotRegistered
	}
	// 能力约束（3.3）：全部判据取自 entity.AttrDataTypeCaps 声明表，此处不再按类型写分支
	// （新增数据类型只需在表里加一行，本函数与前端界面都不用改）
	caps, ok := entity.CapsOf(req.DataType)
	if !ok {
		return nil, newAttrErr(ErrInvalidAttr, imsg.ErrAttrDataTypeUnknown, "unknown data type")
	}
	if err := validateAttrCaps(req, caps); err != nil {
		return nil, err
	}
	existing, err := s.resolveExistingAttrDef(ctx, req)
	if err != nil {
		return nil, err
	}
	// 命名空间冲突：与内置属性 key、跨作用域自定义 key
	if err := s.checkKeyConflict(ctx, req.ResourceType, req.AttrKey, req.Id.Uint64()); err != nil {
		return nil, err
	}
	// 受影响类型处于索引重建中时拒绝并发修改定义（fail-closed，待重建完成后再保存）。
	// failed 状态允许保存：重新保存可检索/唯一定义会触发重建重试（恢复入口）。
	affected := s.affectedTypes(req.ResourceType)
	def := attrDefFromReq(req, existing)
	var needRebuild bool
	if err := base.Tx(ctx, func(txCtx context.Context) error {
		hasFailed, err := s.checkAffectedStates(txCtx, affected)
		if err != nil {
			return err
		}
		var perr error
		needRebuild, perr = s.persistAttrDef(txCtx, req, existing, def, hasFailed)
		if perr != nil {
			return perr
		}
		if needRebuild {
			// 定义写入与重建状态抢占同事务：并发保存/删除以 rebuilding 状态为互斥闸门
			return s.claimRebuildStates(txCtx, affected, def)
		}
		// 定义内容变化（新增/改标签、必填、规则等）必须刷新类型状态里的 schemaVersion，
		// 否则前端缓存失效与「保存请求携带旧 schemaVersion 拒绝」都感知不到这次变更
		return s.refreshSchemaVersion(txCtx, affected)
	}); err != nil {
		return nil, err
	}
	if needRebuild {
		// 索引能力变化：触发重建（状态落库：rebuilding → ready/failed），重建完成时一并刷新版本
		if err := s.rebuildAffectedTypes(ctx, affected, def); err != nil {
			return nil, err
		}
	}
	return def, nil
}

// validateAttrCaps 校验数据类型能力约束、options/rules 声明与跨字段不变量
func validateAttrCaps(req *dto.AttrDefSaveReq, caps entity.AttrDataTypeCaps) error {
	if !caps.Creatable {
		return newAttrErr(ErrInvalidAttr, imsg.ErrAttrDataTypeNotCreatable, fmt.Sprintf("data type %s is not supported for custom attrs", req.DataType), "dataType", req.DataType)
	}
	if !caps.Searchable && req.Searchable {
		return newAttrErr(ErrInvalidAttr, imsg.ErrAttrNotSearchable, fmt.Sprintf("%s attr cannot be searchable", req.DataType), "dataType", req.DataType)
	}
	if !caps.Unique && req.UniqueAttr {
		return newAttrErr(ErrInvalidAttr, imsg.ErrAttrNotUnique, fmt.Sprintf("%s attr cannot be unique", req.DataType), "dataType", req.DataType)
	}
	if !caps.ListVisible && req.ListVisible {
		return newAttrErr(ErrInvalidAttr, imsg.ErrAttrNotListVisible, fmt.Sprintf("%s attr cannot be list visible", req.DataType), "dataType", req.DataType)
	}
	if !caps.DefaultValue && req.DefaultValue != "" {
		return newAttrErr(ErrInvalidAttr, imsg.ErrAttrNoDefaultValue, fmt.Sprintf("%s attr cannot define default value", req.DataType), "dataType", req.DataType)
	}
	if caps.RequiresOptions && strings.TrimSpace(req.Options) == "" {
		return newAttrErr(ErrInvalidAttr, imsg.ErrAttrRequiresOptions, fmt.Sprintf("%s attr requires options", req.DataType), "dataType", req.DataType)
	}
	if err := validateAttrPayload(caps, req.Options, req.Rules); err != nil {
		return err
	}
	// 跨字段不变量（与类型无关）：唯一约束依赖检索通道，必须同时可检索
	if req.UniqueAttr && !req.Searchable {
		return newAttrErr(ErrInvalidAttr, imsg.ErrAttrUniqueNeedsSearchable, "unique attr must be searchable")
	}
	return nil
}

// resolveExistingAttrDef 加载待修改定义并校验不可变字段（attr_key/data_type），
// 新建时校验 attr_key 格式与保留命名空间；返回 nil 表示新增。
func (s *attrDefAppImpl) resolveExistingAttrDef(ctx context.Context, req *dto.AttrDefSaveReq) (*entity.ResourceAttrDef, error) {
	if req.Id.Uint64() != 0 {
		existing, err := attrDefById(ctx, s.attrDefRepo, req.Id.Uint64())
		if err != nil {
			if errors.Is(err, model.ErrNotFound) {
				return nil, ErrResourceNotFound
			}
			return nil, err
		}
		// attr_key / data_type 创建后不可改
		if req.AttrKey != "" && req.AttrKey != existing.AttrKey {
			return nil, newAttrErr(ErrInvalidAttr, imsg.ErrAttrKeyImmutable, "attr_key cannot be changed")
		}
		if req.DataType != existing.DataType {
			return nil, newAttrErr(ErrInvalidAttr, imsg.ErrAttrTypeImmutable, "data_type cannot be changed")
		}
		req.AttrKey = existing.AttrKey
		req.ResourceType = existing.ResourceType
		return existing, nil
	}
	if !attrKeyRegex.MatchString(req.AttrKey) {
		return nil, newAttrErr(ErrInvalidAttr, imsg.ErrAttrKeyInvalid, fmt.Sprintf("invalid attr_key %q", req.AttrKey))
	}
	if req.AttrKey == entity.ExtraCustomKey {
		return nil, newAttrErr(ErrInvalidAttr, imsg.ErrAttrKeyReserved, "attr_key cannot be reserved namespace "+entity.ExtraCustomKey, "key", entity.ExtraCustomKey)
	}
	return nil, nil
}

// checkAffectedStates 校验受影响类型不处于索引重建中，并返回是否存在 failed 类型（恢复入口判据）
func (s *attrDefAppImpl) checkAffectedStates(ctx context.Context, affected []int8) (bool, error) {
	hasFailed := false
	for _, typ := range affected {
		st, err := s.GetState(ctx, typ)
		if err != nil {
			return false, err
		}
		if st.State == entity.TypeStateRebuilding {
			return false, newAttrErr(ErrTypeStateNotReady, imsg.ErrTypeStateNotReady, "resource type is under maintenance, please retry later")
		}
		if st.State == entity.TypeStateFailed {
			hasFailed = true
		}
	}
	return hasFailed, nil
}

// attrDefFromReq 由请求组装属性定义实体（修改时保留原 id/创建信息）
func attrDefFromReq(req *dto.AttrDefSaveReq, existing *entity.ResourceAttrDef) *entity.ResourceAttrDef {
	def := &entity.ResourceAttrDef{
		ResourceType: req.ResourceType,
		AttrKey:      req.AttrKey,
		Label:        req.Label,
		DataType:     req.DataType,
		Required:     req.Required,
		UniqueAttr:   req.UniqueAttr,
		Searchable:   req.Searchable,
		ListVisible:  req.ListVisible,
		GroupKey:     req.GroupKey,
		Sort:         req.Sort,
		Options:      req.Options,
		Rules:        req.Rules,
		DefaultValue: req.DefaultValue,
		Description:  req.Description,
	}
	if existing != nil {
		def.Id = existing.Id
		def.CreateTime = existing.CreateTime
		def.CreatorId = existing.CreatorId
		def.Creator = existing.Creator
	}
	return def
}

// persistAttrDef 落库属性定义并返回是否需要触发索引重建
func (s *attrDefAppImpl) persistAttrDef(ctx context.Context, req *dto.AttrDefSaveReq, existing, def *entity.ResourceAttrDef, hasFailed bool) (bool, error) {
	if existing == nil {
		if err := s.attrDefRepo.Insert(ctx, def); err != nil {
			return false, err
		}
		return false, nil
	}
	needRebuild := existing.Searchable != req.Searchable || existing.UniqueAttr != req.UniqueAttr
	// 类型处于 failed（如唯一冲突导致重建失败）时，重新保存可检索/唯一定义触发重建重试
	if !needRebuild && hasFailed && (req.Searchable || req.UniqueAttr) {
		needRebuild = true
	}
	if err := attrDefUpdate(ctx, s.attrDefRepo, def); err != nil {
		return false, err
	}
	return needRebuild, nil
}

// rebuildAffectedTypes 对受影响类型逐个触发索引重建并返回首个错误。
//
// 通用属性会波及全部已注册类型，这里必须逐个跑完而不是遇错即返：中断会让排在后面的
// 类型既没建索引、状态又仍是 ready —— 按该属性筛选将静默返回空集，而 failed 才是
// 重新保存触发重建的入口，ready 意味着永远不会被重试。每个类型的状态都要与它自己的
// 索引实际内容一致；首个错误仍原样上抛，让调用方知道这次定义没有全部生效。
func (s *attrDefAppImpl) rebuildAffectedTypes(ctx context.Context, affected []int8, def *entity.ResourceAttrDef) error {
	var firstErr error
	for _, typ := range affected {
		if err := s.runTypeRebuild(ctx, typ, def); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// refreshSchemaVersion 定义变更后按当前定义重算并刷新受影响类型的 schemaVersion。
// 仅更新已存在的状态行：无状态行时运行时 getState 会按当前定义现算默认版本，无需补行。
func (s *attrDefAppImpl) refreshSchemaVersion(ctx context.Context, types []int8) error {
	for _, typ := range types {
		rt, err := getRuntime(typ)
		if err != nil {
			continue
		}
		st, err := s.stateRepo.Get(ctx, typ)
		if err != nil {
			if errors.Is(err, model.ErrNotFound) {
				continue
			}
			return err
		}
		defs, err := attrDefsByType(ctx, s.attrDefRepo, typ)
		if err != nil {
			return err
		}
		ver := ComputeSchemaVersion(&rt.def, filterCustomDefs(defs, typ))
		if st.SchemaVersion == ver {
			continue
		}
		st.SchemaVersion = ver
		if err := s.stateRepo.Save(ctx, st); err != nil {
			return err
		}
	}
	return nil
}

func (s *attrDefAppImpl) checkKeyConflict(ctx context.Context, resourceType int8, key string, excludeId uint64) error {
	// 与内置属性 key 冲突
	types := s.affectedTypes(resourceType)
	for _, typ := range types {
		rt, err := getRuntime(typ)
		if err != nil {
			continue
		}
		if rt.builtinExtra[key] || rt.builtinSecrets[key] {
			return newAttrErr(ErrInvalidAttr, imsg.ErrAttrKeyConflictBuiltin, fmt.Sprintf("attr_key conflicts with builtin attr %q", key), "key", key)
		}
		if key == AttrHost || key == AttrPort || key == AttrVariant || key == AttrSshTunnelMachineCode {
			return newAttrErr(ErrInvalidAttr, imsg.ErrAttrKeyConflictColumn, fmt.Sprintf("attr_key conflicts with column attr %q", key), "key", key)
		}
	}
	// 同作用域 / 跨作用域同名互斥
	all, err := attrDefsAll(ctx, s.attrDefRepo)
	if err != nil {
		return err
	}
	for _, d := range all {
		if d.Id == excludeId || d.AttrKey != key {
			continue
		}
		if d.ResourceType == resourceType || d.ResourceType == 0 || resourceType == 0 {
			return newAttrErr(ErrInvalidAttr, imsg.ErrAttrKeyExists, fmt.Sprintf("attr_key %q already exists in scope %d", key, d.ResourceType), "key", key)
		}
	}
	return nil
}

// affectedTypes 该定义影响的资源类型集合（全局定义覆盖全部已注册类型）
func (s *attrDefAppImpl) affectedTypes(resourceType int8) []int8 {
	if resourceType != 0 {
		return []int8{resourceType}
	}
	return RegisteredTypes()
}

func (s *attrDefAppImpl) Delete(ctx context.Context, id uint64) error {
	def, err := attrDefById(ctx, s.attrDefRepo, id)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return ErrResourceNotFound
		}
		return err
	}
	affected := s.affectedTypes(def.ResourceType)
	return base.Tx(ctx, func(txCtx context.Context) error {
		// 类型处于索引重建中时拒绝删除定义：重建任务按旧定义写索引，并发删除会留下孤儿索引
		if _, err := s.checkAffectedStates(txCtx, affected); err != nil {
			return err
		}
		if err := attrDefDelete(txCtx, s.attrDefRepo, id); err != nil {
			return err
		}
		for _, typ := range affected {
			if err := attrIndexDeleteByTypeAttr(txCtx, s.indexRepo, typ, def.AttrKey); err != nil {
				return err
			}
			if err := forEachResourceOfType(txCtx, s.resourceRepo, typ, func(r *entity.Resource) error {
				changed := false
				extra := r.Extra.Clone()
				if custom := entity.CustomExtra(extra); custom != nil {
					if _, ok := custom[def.AttrKey]; ok {
						delete(custom, def.AttrKey)
						if len(custom) == 0 {
							delete(extra, entity.ExtraCustomKey)
						} else {
							extra[entity.ExtraCustomKey] = custom
						}
						changed = true
					}
				}
				if def.DataType == entity.AttrTypeSecret {
					oldSecrets, err := decodeSecrets(r.SecretAttrs)
					if err != nil {
						return err
					}
					if _, ok := oldSecrets[def.AttrKey]; ok {
						clear := []string{def.AttrKey}
						allowed := map[string]bool{def.AttrKey: true}
						cipher, keys, _, err := MergeSecrets(r, nil, clear, allowed)
						if err != nil {
							return err
						}
						r.SecretAttrs = cipher
						r.SecretKeys = keys
						changed = true
					}
				}
				if !changed {
					return nil
				}
				r.Extra = extra
				return s.resourceRepo.Update(txCtx, r, def.DataType == entity.AttrTypeSecret)
			}); err != nil {
				return err
			}
		}
		// 定义删除后刷新受影响类型的 schemaVersion（与新增/修改定义保持同一口径）
		return s.refreshSchemaVersion(txCtx, affected)
	})
}
