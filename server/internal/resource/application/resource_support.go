package application

import (
	"context"
	"encoding/json"
	"errors"
	"mayfly-go/internal/resource/application/dto"
	"mayfly-go/internal/resource/domain/entity"
	"mayfly-go/internal/resource/domain/repository"
	"mayfly-go/internal/resource/imsg"
	tagdto "mayfly-go/internal/tag/application/dto"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"
	"strings"
)

// 资源内部辅助：属性定义/类型状态、凭证与标签同步、差异计算与值归一化、VO 组装。

func filterCustomDefs(defs []*entity.ResourceAttrDef, typ int8) []*entity.ResourceAttrDef {
	out := make([]*entity.ResourceAttrDef, 0, len(defs))
	for _, d := range defs {
		if d.ResourceType == typ || d.ResourceType == 0 {
			out = append(out, d)
		}
	}
	return out
}

func (s *resourceAppImpl) customDefs(ctx context.Context, typ int8) ([]*entity.ResourceAttrDef, error) {
	defs, err := attrDefsByType(ctx, s.attrDefRepo, typ)
	if err != nil {
		return nil, err
	}
	return filterCustomDefs(defs, typ), nil
}

func (s *resourceAppImpl) getState(ctx context.Context, typ int8, rt *typeRuntime) (*entity.ResourceTypeState, error) {
	st, err := s.stateRepo.Get(ctx, typ)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return defaultTypeState(ctx, s.attrDefRepo, typ, rt)
		}
		return nil, err
	}
	return st, nil
}

// defaultTypeState 无状态行时按当前定义现算类型状态（资源读取与属性维护共用同一口径）
func defaultTypeState(ctx context.Context, attrDefRepo repository.AttrDef, typ int8, rt *typeRuntime) (*entity.ResourceTypeState, error) {
	defs, err := attrDefsByType(ctx, attrDefRepo, typ)
	if err != nil {
		return nil, err
	}
	return &entity.ResourceTypeState{
		ResourceType:  typ,
		State:         entity.TypeStateReady,
		SchemaVersion: ComputeSchemaVersion(&rt.def, filterCustomDefs(defs, typ)),
	}, nil
}

// ensureReadyState 读取/初始化类型状态；非 ready 直接拒绝写入
func (s *resourceAppImpl) ensureReadyState(ctx context.Context, typ int8, rt *typeRuntime, customDefs []*entity.ResourceAttrDef) (*entity.ResourceTypeState, error) {
	st, err := s.stateRepo.Get(ctx, typ)
	if err != nil {
		if !errors.Is(err, model.ErrNotFound) {
			return nil, err
		}
		st = &entity.ResourceTypeState{
			ResourceType:  typ,
			State:         entity.TypeStateReady,
			SchemaVersion: ComputeSchemaVersion(&rt.def, customDefs),
		}
		if err := s.stateRepo.Save(ctx, st); err != nil {
			return nil, err
		}
		return st, nil
	}
	if st.State != entity.TypeStateReady {
		return nil, newAttrErr(ErrTypeStateNotReady, imsg.ErrTypeStateNotReady, "resource type is under maintenance, please retry later")
	}
	return st, nil
}

func (s *resourceAppImpl) listAuthCerts(typ int8, code string) []*tagentity.ResourceAuthCert {
	if s.authCertApp == nil {
		return nil
	}
	certs, err := s.authCertApp.ListResourceAuthCerts(tagentity.TagType(typ), code)
	if err != nil {
		logx.Warnf("load resource auth certs failed: type=%d code=%s err=%v", typ, code, err)
		return nil
	}
	return certs
}

func (s *resourceAppImpl) listTagPaths(typ int8, code string) []string {
	if s.tagApp == nil {
		return nil
	}
	paths := s.tagApp.ListTagPathByTypeAndCode(typ, code)
	if paths == nil {
		return []string{}
	}
	return paths
}

// BuildCertTags 把有效凭证集合转成标签子树的凭证节点（显示名优先用户名，回落凭证名）。
//
// 导出供各类型的 TagSubtreeBuilder 复用：凭证节点的 code/name 口径只有一处实现，
// 模块自写一份会让「实例 → 凭证」子树的节点命名在类型之间分叉。
func BuildCertTags(certs []*tagentity.ResourceAuthCert) []*tagdto.ResourceTag {
	if len(certs) == 0 {
		return nil
	}
	out := make([]*tagdto.ResourceTag, 0, len(certs))
	for _, ac := range certs {
		if ac == nil || ac.Name == "" {
			continue
		}
		display := ac.Username
		if display == "" {
			display = ac.Name
		}
		out = append(out, &tagdto.ResourceTag{Code: ac.Name, Name: display, Type: tagentity.TagTypeAuthCert})
	}
	return out
}

// parentTagPaths 把完整 codePath 收敛为父标签路径：末段是资源自身节点（`type|code`），
// 直接作为 ParentTagCodePaths 传给 SaveResourceTag 会让资源节点被再追加一次，
// 生成 `default/1|code/1|code/` 这种重复层级。
// 标签段不含 `|`，遇到资源段即截止；已收敛的路径（如创建时传的 `default/`）保持不变。
func parentTagPaths(paths []string) []string {
	out := make([]string, 0, len(paths))
	seen := make(map[string]bool, len(paths))
	for _, p := range paths {
		keep := make([]string, 0, 4)
		for _, sg := range strings.Split(p, "/") {
			if sg == "" || strings.Contains(sg, "|") {
				break
			}
			keep = append(keep, sg)
		}
		if len(keep) == 0 {
			continue
		}
		v := strings.Join(keep, "/") + "/"
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// syncTags 构建完整标签子树并同步（nil=保留现有路径，空数组=清空，非空=以列表为准）
func (s *resourceAppImpl) syncTags(ctx context.Context, rt *typeRuntime, r *entity.Resource, certs []*tagentity.ResourceAuthCert, tagPaths []string, old *entity.Resource, isCreate bool) error {
	if s.tagApp == nil {
		return nil
	}
	if isCreate && len(tagPaths) == 0 && len(certs) == 0 {
		return nil
	}
	root := &tagdto.ResourceTag{Code: r.Code, Type: tagentity.TagType(r.Type), Name: r.Name}
	if b := rt.subtreeBuilder.get(); b != nil {
		children, err := b.BuildChildren(ctx, r, certs)
		if err != nil {
			return err
		}
		root.Children = children
	} else {
		root.Children = BuildCertTags(certs)
	}
	if !isCreate && old != nil && old.Name != r.Name {
		if err := s.tagApp.UpdateTagName(ctx, tagentity.TagType(r.Type), r.Code, r.Name); err != nil {
			return err
		}
	}
	return s.tagApp.SaveResourceTag(ctx, &tagdto.SaveResourceTag{
		// 统一收敛为父标签路径：调用方（含nil=保留回填的 listTagPaths）可能传完整路径，
		// 不收敛会让资源节点被再挂到自己下面，产生重复路径脏数据
		ParentTagCodePaths: parentTagPaths(tagPaths),
		ResourceTag:        root,
	})
}

func (s *resourceAppImpl) notifyAfterSave(ctx context.Context, rt *typeRuntime, r *entity.Resource) {
	notifyListenerAfterCommit(ctx, rt.listener.get(), r, func(c context.Context, l ChangeListener, r *entity.Resource) {
		l.AfterSave(c, r)
	})
}

// notifyListenerAfterCommit 在事务提交后回调类型监听器：
//   - 深拷贝资源实体，监听器与调用方不共享嵌套 map/切片；
//   - 回调 panic 收敛为日志，回调失败只留痕，不把已提交事务判成失败；
//   - 无监听器时为空操作。
func notifyListenerAfterCommit(ctx context.Context, listener ChangeListener, r *entity.Resource,
	call func(c context.Context, l ChangeListener, r *entity.Resource)) {
	if listener == nil || r == nil {
		return
	}
	resCopy := *r
	resCopy.Extra = r.Extra.Clone()
	err := base.AfterCommit(ctx, func(c context.Context) error {
		defer gox.Recover(func(e error) {
			logx.Errorf("resource change listener panic: %v", e)
		})
		call(c, listener, &resCopy)
		return nil
	})
	if err != nil {
		logx.Warnf("resource change listener after-commit failed: %v", err)
	}
}

func (s *resourceAppImpl) recordChange(ctx context.Context, nr *entity.Resource, diff []diffItem, isCreate bool) error {
	action := entity.ChangeActionUpdate
	if isCreate {
		action = entity.ChangeActionCreate
	}
	b, err := json.Marshal(diff)
	if err != nil {
		return err
	}
	return s.changeRepo.Insert(ctx, &entity.ResourceChange{
		ResourceCode: nr.Code,
		ResourceType: nr.Type,
		Action:       action,
		Diff:         string(b),
	})
}

type diffItem struct {
	Key     string `json:"key"`
	Old     any    `json:"old,omitempty"`
	New     any    `json:"new,omitempty"`
	Changed bool   `json:"changed,omitempty"`
	// Secret 敏感属性变更：只带 changed 不带值，前端按「已变更」文案展示（审计不泄明文）
	Secret bool `json:"secret,omitempty"`
}

func buildDiff(old, nr *entity.Resource) []diffItem {
	diff := make([]diffItem, 0)
	if old == nil {
		return diff
	}
	add := func(key string, o, n any) {
		if !normalizedEqual(o, n) {
			diff = append(diff, diffItem{Key: key, Old: o, New: n})
		}
	}
	add("name", old.Name, nr.Name)
	add("variant", old.Variant, nr.Variant)
	add("host", old.Host, nr.Host)
	add("port", old.Port, nr.Port)
	add("sshTunnelMachineCode", old.SshTunnelMachineCode, nr.SshTunnelMachineCode)
	add("remark", old.Remark, nr.Remark)
	// 内置 extra 属性
	keys := map[string]bool{}
	for k := range old.Extra {
		if k != entity.ExtraCustomKey {
			keys[k] = true
		}
	}
	for k := range nr.Extra {
		if k != entity.ExtraCustomKey {
			keys[k] = true
		}
	}
	for _, k := range collx.SortedKeys(keys) {
		add(k, old.Extra[k], nr.Extra[k])
	}
	// 自定义属性
	oldCustom := entity.CustomExtra(old.Extra)
	newCustom := entity.CustomExtra(nr.Extra)
	customKeys := map[string]bool{}
	for k := range oldCustom {
		customKeys[k] = true
	}
	for k := range newCustom {
		customKeys[k] = true
	}
	for _, k := range collx.SortedKeys(customKeys) {
		add("custom."+k, oldCustom[k], newCustom[k])
	}
	// 敏感属性：只记 changed，不记值
	oldKeys := ParseSecretKeys(old.SecretKeys)
	newKeys := ParseSecretKeys(nr.SecretKeys)
	secKeys := map[string]bool{}
	for _, k := range oldKeys {
		secKeys[k] = true
	}
	for _, k := range newKeys {
		secKeys[k] = true
	}
	// 密文不同先按 key 级对比两侧明文（均在内存），只标真正变化的键，避免一个口令变化把
	// 无关口令全标成已变更；解不开密文时退回键名清单级标记（不猜值，保证审计不漏）
	if old.SecretAttrs != nr.SecretAttrs {
		oldPlain, err1 := decodeSecrets(old.SecretAttrs)
		newPlain, err2 := decodeSecrets(nr.SecretAttrs)
		if err1 != nil || err2 != nil {
			for _, k := range collx.SortedKeys(secKeys) {
				diff = append(diff, diffItem{Key: k, Changed: true, Secret: true})
			}
			return diff
		}
		for k := range oldPlain {
			secKeys[k] = true
		}
		for k := range newPlain {
			secKeys[k] = true
		}
		for _, k := range collx.SortedKeys(secKeys) {
			if oldPlain[k] != newPlain[k] {
				diff = append(diff, diffItem{Key: k, Changed: true, Secret: true})
			}
		}
	}
	return diff
}

// normalizedEqual 变更审计的值判等：先归一再比较，不用 fmt.Sprint 字符串化判等。
//
// 两侧值均来自 extra JSON 解码（同一份落库管道），但历史行/不同服务层可能出现
// int/int64/float64 同数值、map/slice 内部同形而顶层引用不同的情况：
//   - 字符串化会把 1 与 1.0、"1" 与 1 判成不等/相等（前者假变更，后者真类型变更被掩盖），
//     也不稳定适用于嵌套结构；
//   - 归一后比较：数值统一按 float64（JSON 解码本就产出 float64），map/slice 递归，
//     nil 与键缺失同形（merge-patch 下两者都是「无值」），其余类型不同形即不等（不猜）。
func normalizedEqual(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if na, ok := normalizeValue(a); ok {
		if nb, ok := normalizeValue(b); ok {
			return equalNormalized(na, nb)
		}
	}
	return false
}

// normValue 归一形态：nil / float64 / bool / string / []normValue / map[string]normValue
type normValue any

// normalizeValue 把 JSON 可得的全部形态归一到 normValue；未知类型返回 ok=false，
// 由调用方按不等处理（fail-loud：宁可多记一条变更也不静默漏记）
func normalizeValue(v any) (normValue, bool) {
	switch x := v.(type) {
	case nil:
		return nil, true
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint8:
		return float64(x), true
	case uint16:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case bool:
		return x, true
	case string:
		return x, true
	case []any:
		out := make([]normValue, 0, len(x))
		for _, item := range x {
			n, ok := normalizeValue(item)
			if !ok {
				return nil, false
			}
			out = append(out, n)
		}
		return out, true
	case map[string]any:
		out := make(map[string]normValue, len(x))
		for k, item := range x {
			n, ok := normalizeValue(item)
			if !ok {
				return nil, false
			}
			out[k] = n
		}
		return out, true
	case collx.M:
		// 模块归一化器可能直接写入 collx.M，与 JSON 解码得到的 map[string]any 同形比较
		return normalizeValue(map[string]any(x))
	default:
		return nil, false
	}
}

func equalNormalized(a, b normValue) bool {
	switch x := a.(type) {
	case nil:
		return b == nil
	case float64:
		y, ok := b.(float64)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case []normValue:
		y, ok := b.([]normValue)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !equalNormalized(x[i], y[i]) {
				return false
			}
		}
		return true
	case map[string]normValue:
		y, ok := b.(map[string]normValue)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, xv := range x {
			yv, exists := y[k]
			if !exists || !equalNormalized(xv, yv) {
				return false
			}
		}
		return true
	default:
		return a == b
	}
}

// toVO 组装单个资源 VO：关系（标签路径/授权凭证）按需现场查询；列表页走 toVOWithRelations 用整页预加载结果
func (s *resourceAppImpl) toVO(r *entity.Resource, rt *typeRuntime, state *entity.ResourceTypeState) *dto.ResourceVO {
	var certs []*tagentity.ResourceAuthCert
	if rt.def.Capabilities.UsesAuthCert {
		certs = s.listAuthCerts(r.Type, r.Code)
	}
	return s.toVOWithRelations(r, rt, state, s.listTagPaths(r.Type, r.Code), certs)
}

// toVOWithRelations 使用调用方传入的标签路径与授权凭证组装统一资源 VO：
// extra 只回显内置键与 custom，未知键不回显；凭证脱敏
func (s *resourceAppImpl) toVOWithRelations(r *entity.Resource, rt *typeRuntime, state *entity.ResourceTypeState, tags []string, certs []*tagentity.ResourceAuthCert) *dto.ResourceVO {
	extra := make(map[string]any)
	for k, v := range r.Extra {
		if k == entity.ExtraCustomKey {
			if c := entity.CustomExtra(r.Extra); len(c) > 0 {
				extra[k] = c
			}
			continue
		}
		if rt.builtinExtra[k] {
			extra[k] = v
		}
	}
	// 类型可选能力：把持久化列还原为结构化表单字段（如 redis 把 host 拆成节点列表）
	if h := rt.hydrator.get(); h != nil {
		h.HydrateForm(r, extra)
	}
	secretsConfigured := ParseSecretKeys(r.SecretKeys)
	if secretsConfigured == nil {
		secretsConfigured = []string{}
	}
	if tags == nil {
		tags = []string{}
	}
	sanitizedCerts := make([]*tagentity.ResourceAuthCert, 0)
	if rt.def.Capabilities.UsesAuthCert {
		for _, ac := range certs {
			if ac == nil {
				continue
			}
			cp := *ac
			cp.Ciphertext = ""
			cp.ExtraData = model.ExtraData{}
			sanitizedCerts = append(sanitizedCerts, &cp)
		}
	}
	var sv int64
	if state != nil {
		sv = state.SchemaVersion
	}
	return &dto.ResourceVO{
		Type:                 r.Type,
		Code:                 r.Code,
		Name:                 r.Name,
		Variant:              r.Variant,
		Host:                 r.Host,
		Port:                 r.Port,
		SshTunnelMachineCode: r.SshTunnelMachineCode,
		Status:               r.Status,
		Remark:               r.Remark,
		Extra:                extra,
		SecretsConfigured:    secretsConfigured,
		SchemaVersion:        model.Int64(sv),
		Tags:                 tags,
		AuthCerts:            sanitizedCerts,
		CreateTime:           r.CreateTime,
		Creator:              r.Creator,
		UpdateTime:           r.UpdateTime,
		Modifier:             r.Modifier,
	}
}
