package application

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"

	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/pkg/resmodel"
	"mayfly-go/internal/resource/domain/entity"
)

// ---------- 注册选项与懒解析 ----------

type lazy[T any] struct {
	once    sync.Once
	factory func() T
	value   T
}

func (l *lazy[T]) get() T {
	if l.factory == nil {
		var zero T
		return zero
	}
	l.once.Do(func() { l.value = l.factory() })
	return l.value
}

type typeRuntime struct {
	def              TypeDef
	normalizer       lazy[SaveNormalizer]
	validator        lazy[SaveValidator]
	guard            lazy[DeleteGuard]
	cleaner          lazy[DeleteCleaner]
	tester           lazy[ConnTester]
	listener         lazy[ChangeListener]
	tagNodeProviders []*tagNodeProviderReg // 按 (order, key) 升序，注册完成后只读
	describer        lazy[ResourceDescriber]
	hydrator         lazy[FormHydrator]
	targets          lazy[OperationTargetProvider]
	metrics          lazy[MetricProvider]
	attrIndex        map[string]AttrDef // 内置 extra/secret 属性（不含列属性）
	builtinExtra     map[string]bool
	builtinSecrets   map[string]bool
	hasHost          bool
	hasPort          bool
	hasVariant       bool
	hasTunnel        bool
}

type TypeOption func(*typeRuntime)

func WithNormalizer(f func() SaveNormalizer) TypeOption {
	return func(rt *typeRuntime) { rt.normalizer.factory = f }
}
func WithValidator(f func() SaveValidator) TypeOption {
	return func(rt *typeRuntime) { rt.validator.factory = f }
}
func WithDeleteGuard(f func() DeleteGuard) TypeOption {
	return func(rt *typeRuntime) { rt.guard.factory = f }
}
func WithDeleteCleaner(f func() DeleteCleaner) TypeOption {
	return func(rt *typeRuntime) { rt.cleaner.factory = f }
}
func WithConnTester(f func() ConnTester) TypeOption {
	return func(rt *typeRuntime) { rt.tester.factory = f }
}
func WithChangeListener(f func() ChangeListener) TypeOption {
	return func(rt *typeRuntime) { rt.listener.factory = f }
}

// poolEvictListener 保存/删除提交后按资源 code 回收连接池的通用变更监听器
type poolEvictListener struct {
	evict func(code string)
}

func (l poolEvictListener) AfterSave(_ context.Context, r *entity.Resource)   { l.evict(r.Code) }
func (l poolEvictListener) AfterDelete(_ context.Context, r *entity.Resource) { l.evict(r.Code) }

// NewPoolEvictListener 构造连接池回收监听器（各模块单测可直接断言回调行为）
func NewPoolEvictListener(evict func(code string)) ChangeListener {
	return poolEvictListener{evict: evict}
}

// WithPoolEvictListener 声明「保存/删除提交后按资源 code 回收连接池」的变更监听器：
// 各资源类型只需提供本类型的回收函数，不必在每个模块重复声明一对只做转调的
// AfterSave/AfterDelete 空壳方法（连接池回收时机与语义统一由资源核心保证）。
func WithPoolEvictListener(evict func(code string)) TypeOption {
	return WithChangeListener(func() ChangeListener { return NewPoolEvictListener(evict) })
}

func WithResourceDescriber(f func() ResourceDescriber) TypeOption {
	return func(rt *typeRuntime) { rt.describer.factory = f }
}
func WithFormHydrator(f func() FormHydrator) TypeOption {
	return func(rt *typeRuntime) { rt.hydrator.factory = f }
}
func WithOperationTargetProvider(f func() OperationTargetProvider) TypeOption {
	return func(rt *typeRuntime) { rt.targets.factory = f }
}
func WithMetricProvider(f func() MetricProvider) TypeOption {
	return func(rt *typeRuntime) { rt.metrics.factory = f }
}

// ---------- 注册表 ----------

var (
	registryMu sync.RWMutex
	registry   = map[int8]*typeRuntime{}
)

// managedTypes 可统一管理的资源类型集合：由 consts 的稳定类型元数据派生。
// 仅作标签关联节点的类型（凭证、库名）未标 Subject，天然不在其中。
func managedTypes() []int8 {
	types := consts.ResourceTypeWithKey()
	sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })
	return types
}

// isBuiltinManagedType 是否为可统一管理的内置资源类型。
// 仅作关联节点的类型未登记键名，ResourceTypeKey 返回 false 即排除。
func isBuiltinManagedType(typ int8) bool {
	_, ok := consts.ResourceTypeKey(typ)
	return ok
}

// IsManagedType 是否为可统一管理的资源类型（仅作关联节点的凭证与库名不算资源主体）。
func IsManagedType(typ int8) bool {
	return isBuiltinManagedType(typ)
}

var codePrefixPattern = regexp.MustCompile(`^[a-z][a-z0-9]*_$`)

// 平台级共享特殊控件白名单（前后端一致）。
//
// 只放「跨资源类型复用、由资源核心统一实现」的控件；属性声明引用的控件名必须在白名单内，
// 否则注册期 panic（避免后端下了个前端没实现的控件名、只在界面上才暴露）。
// 新控件直接在白名单加一行（前端 simpleControlRegistry 同名登记），不另开模块级注册通道：
// 两向按字符串对齐的注册面在没有第二个消费者前只会腐成死代码。
var sharedControls = map[string]bool{
	"tlsMaterial":     true,
	"machineSelector": true,
	"password":        true,
}

// applyManifestDefaults 用 consts 中心元数据补齐 TypeDef 未显式声明的静态字段。
//
// 资源类型的类型码/键名/显示名/图标/前缀/权限码以 consts.ResourceTypeMetas 为单一真源，
// 模块注册时不必再抄一份（抄了就会漂移：改权限码/图标要改两处）。显式声明的值原样保留，
// 供模块测试用自定义夹具注册；真实模块声明与 manifest 的一致性由 onboarding 守卫校验。
func applyManifestDefaults(def *TypeDef) {
	meta, ok := consts.ResourceTypeMetaOf(def.Type)
	if !ok {
		return
	}
	if def.Label == "" {
		def.Label = meta.LabelKey
	}
	if def.Icon == "" {
		def.Icon = meta.Icon
	}
	if def.Category == "" {
		def.Category = meta.Category
	}
	if def.CodePrefix == "" {
		def.CodePrefix = meta.CodePrefix
	}
	if def.Perm.Save == "" {
		def.Perm.Save = meta.PermSave
	}
	if def.Perm.Delete == "" {
		def.Perm.Delete = meta.PermDelete
	}
}

// RegisterType 注册一类内置资源的管理模型。违反自检项属于启动期编程错误，直接 panic（fail-fast）。
func RegisterType(def TypeDef, opts ...TypeOption) {
	if err := registerType(def, opts); err != nil {
		panic(fmt.Sprintf("resource RegisterType failed: %v", err))
	}
}

func registerType(def TypeDef, opts []TypeOption) error {
	applyManifestDefaults(&def)
	rt := &typeRuntime{
		def:            def,
		attrIndex:      map[string]AttrDef{},
		builtinExtra:   map[string]bool{},
		builtinSecrets: map[string]bool{},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(rt)
		}
	}
	if err := validateTypeDef(rt); err != nil {
		return err
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	if _, exists := registry[def.Type]; exists {
		return fmt.Errorf("type %d already registered", def.Type)
	}
	for _, other := range registry {
		if other.def.CodePrefix == def.CodePrefix {
			return fmt.Errorf("duplicate CodePrefix %q", def.CodePrefix)
		}
	}
	sortTagNodeProviders(rt.tagNodeProviders)
	registry[def.Type] = rt
	return nil
}

// validateTypeDef 注册期自检
func validateTypeDef(rt *typeRuntime) error {
	def := &rt.def
	if err := validateTypeBasic(def); err != nil {
		return err
	}
	if err := applyAttrSets(rt, def); err != nil {
		return err
	}
	seenVariant, err := validateVariants(def)
	if err != nil {
		return err
	}
	if err := validateTunnelVariants(def, seenVariant); err != nil {
		return err
	}
	if err := validateColumnFieldWhen(def, seenVariant); err != nil {
		return err
	}
	if err := validateTypeAttrs(rt, def, seenVariant); err != nil {
		return err
	}
	return validateTagNodeProviders(rt)
}

// validateTunnelVariants 校验隧道目标子类型声明（Capabilities.TunnelVariants）：
// 只有隧道提供方才能声明，且每项必须是本类型已声明的 variant——
// 写错子类型不会报运行时错，而是让所有隧道目标被静默拒绝（前端候选也被过滤空），必须在注册期拦下
func validateTunnelVariants(def *TypeDef, seenVariant map[string]bool) error {
	if len(def.Capabilities.TunnelVariants) == 0 {
		return nil
	}
	if !def.Capabilities.TunnelProvider {
		return fmt.Errorf("type %d TunnelVariants requires TunnelProvider=true", def.Type)
	}
	seen := map[string]bool{}
	for _, v := range def.Capabilities.TunnelVariants {
		if seen[v] {
			return fmt.Errorf("type %d duplicate TunnelVariant %q", def.Type, v)
		}
		seen[v] = true
		if !seenVariant[v] {
			return fmt.Errorf("type %d TunnelVariant %q is not a declared variant", def.Type, v)
		}
	}
	return nil
}

// validateTypeBasic 类型基础字段自检（类型元数据、版本、前缀、权限、能力位组合）
func validateTypeBasic(def *TypeDef) error {
	if !isBuiltinManagedType(def.Type) {
		return fmt.Errorf("type %d is not a managed resource type", def.Type)
	}
	if def.ModelVersion == 0 {
		return fmt.Errorf("type %d ModelVersion must be >= 1", def.Type)
	}
	if def.Label == "" {
		return fmt.Errorf("type %d Label cannot be empty", def.Type)
	}
	if def.CodePrefix == "" || !codePrefixPattern.MatchString(def.CodePrefix) || len(def.CodePrefix)+codeSuffixLen > maxResourceCodeLen {
		return fmt.Errorf("type %d CodePrefix %q invalid (must match ^[a-z][a-z0-9]*_$ and prefix+%d <= %d)", def.Type, def.CodePrefix, codeSuffixLen, maxResourceCodeLen)
	}
	if def.Perm.Save == "" || def.Perm.Delete == "" {
		return fmt.Errorf("type %d Perm.Save and Perm.Delete are required", def.Type)
	}
	// 身份属性不能为空：identity_key 由这些属性算出，空身份会让同类型多条资源在
	// (type, identity_key, alive_token) 唯一索引上互撞，第二条起保存即被判重复
	if len(def.IdentityAttrs) == 0 {
		return fmt.Errorf("type %d IdentityAttrs cannot be empty", def.Type)
	}
	if def.Capabilities.RequireAuthCert && !def.Capabilities.UsesAuthCert {
		return fmt.Errorf("type %d RequireAuthCert requires UsesAuthCert=true", def.Type)
	}
	return nil
}

// applyAttrSets 校验属性集声明并把列属性（host/port/variant/tunnel）落到运行时标记
func applyAttrSets(rt *typeRuntime, def *TypeDef) error {
	for _, set := range def.AttrSets {
		keys, ok := attrSetKeys[set]
		if !ok {
			return fmt.Errorf("type %d unknown AttrSet %q", def.Type, set)
		}
		for _, k := range keys {
			switch k {
			case AttrHost:
				rt.hasHost = true
			case AttrPort:
				rt.hasPort = true
			case AttrVariant:
				rt.hasVariant = true
			case AttrSshTunnelMachineCode:
				rt.hasTunnel = true
			}
		}
	}
	return nil
}

// validateVariants 校验子类型声明并返回已声明 variant 集合
func validateVariants(def *TypeDef) (map[string]bool, error) {
	seenVariant := map[string]bool{}
	defaultCount := 0
	for _, v := range def.Variants {
		if strings.TrimSpace(v.Value) == "" {
			return nil, fmt.Errorf("type %d variant value cannot be empty", def.Type)
		}
		if seenVariant[v.Value] {
			return nil, fmt.Errorf("type %d duplicate variant %q", def.Type, v.Value)
		}
		seenVariant[v.Value] = true
		if v.Default {
			defaultCount++
		}
	}
	if defaultCount > 1 {
		return nil, fmt.Errorf("type %d has more than one default variant", def.Type)
	}
	return seenVariant, nil
}

// validateColumnFieldWhen 校验列属性条件显隐引用的列与 variant 均已声明
func validateColumnFieldWhen(def *TypeDef, seenVariant map[string]bool) error {
	for key, variants := range def.ColumnFieldWhen {
		switch key {
		case AttrHost, AttrPort, AttrVariant, AttrSshTunnelMachineCode:
		default:
			return fmt.Errorf("type %d ColumnFieldWhen references unknown column attr %q", def.Type, key)
		}
		if len(variants) == 0 {
			return fmt.Errorf("type %d ColumnFieldWhen %q variants cannot be empty", def.Type, key)
		}
		for _, v := range variants {
			if !seenVariant[v] {
				return fmt.Errorf("type %d ColumnFieldWhen %q references unknown variant %q", def.Type, key, v)
			}
		}
	}
	return nil
}

// validateTypeAttrs 校验内置属性声明、建立属性索引，并校验身份属性与命名归一化器引用
func validateTypeAttrs(rt *typeRuntime, def *TypeDef, seenVariant map[string]bool) error {
	mergedKeys := map[string]bool{}
	controls := sharedControls
	columnAttrs := map[string]bool{
		AttrHost: rt.hasHost, AttrPort: rt.hasPort, AttrVariant: rt.hasVariant, AttrSshTunnelMachineCode: rt.hasTunnel,
	}
	for key, present := range columnAttrs {
		if present {
			mergedKeys[key] = true
		}
	}
	// 列属性元信息只能挂在类型确实声明了的列上：给不存在的列写占位不会报错，只会静默失效
	for key := range def.ColumnFields {
		if !columnAttrs[key] {
			return fmt.Errorf("type %d ColumnFields references undeclared column attr %q", def.Type, key)
		}
	}
	for _, attr := range def.Attrs {
		if !attrKeyRegex.MatchString(attr.Key) {
			return fmt.Errorf("type %d attr key %q invalid", def.Type, attr.Key)
		}
		if attr.Key == entity.ExtraCustomKey {
			return fmt.Errorf("type %d attr key cannot be reserved namespace %q", def.Type, entity.ExtraCustomKey)
		}
		if mergedKeys[attr.Key] {
			return fmt.Errorf("type %d duplicate attr key %q", def.Type, attr.Key)
		}
		if !entity.IsValidAttrDataType(attr.DataType) {
			return fmt.Errorf("type %d attr %q unknown data type %q", def.Type, attr.Key, attr.DataType)
		}
		if err := validateAttrDefConstraints(def.Type, attr, seenVariant, controls); err != nil {
			return err
		}
		mergedKeys[attr.Key] = true
		rt.attrIndex[attr.Key] = attr
		if attr.IsSecret() {
			rt.builtinSecrets[attr.Key] = true
		} else {
			rt.builtinExtra[attr.Key] = true
		}
	}
	// 身份属性
	for _, key := range def.IdentityAttrs {
		if !mergedKeys[key] {
			return fmt.Errorf("type %d IdentityAttrs references unknown attr %q", def.Type, key)
		}
		if rt.builtinSecrets[key] {
			return fmt.Errorf("type %d IdentityAttrs cannot reference secret attr %q", def.Type, key)
		}
		if a, ok := rt.attrIndex[key]; ok && entity.IsCompositeAttrDataType(a.DataType) {
			return fmt.Errorf("type %d IdentityAttrs cannot reference composite attr %q", def.Type, key)
		}
	}
	if def.IdentityNormalizer != "" && !resmodel.KnownNormalizer(resmodel.CurrentIdentityVersion, def.IdentityNormalizer) {
		return fmt.Errorf("type %d unknown IdentityNormalizer %q", def.Type, def.IdentityNormalizer)
	}
	return nil
}

func validateAttrDefConstraints(typ int8, attr AttrDef, variants, controls map[string]bool) error {
	if attr.Control != "" && !controls[attr.Control] {
		return fmt.Errorf("type %d attr %q control %q is not a platform shared control", typ, attr.Key, attr.Control)
	}
	if attr.Rules != nil {
		if err := attr.Rules.ValidateDefinition(); err != nil {
			return fmt.Errorf("type %d attr %q invalid rules: %w", typ, attr.Key, err)
		}
	}
	for _, v := range attr.Variants {
		if !variants[v] {
			return fmt.Errorf("type %d attr %q references unknown variant %q", typ, attr.Key, v)
		}
	}
	if attr.IsSecret() {
		if attr.Searchable || attr.Unique || attr.ListVisible {
			return fmt.Errorf("type %d secret attr %q cannot be searchable/unique/listVisible", typ, attr.Key)
		}
		if attr.Default != nil {
			return fmt.Errorf("type %d secret attr %q cannot define default value", typ, attr.Key)
		}
	}
	if attr.DataType == entity.AttrTypeText && attr.Searchable {
		return fmt.Errorf("type %d text attr %q cannot be searchable", typ, attr.Key)
	}
	if (attr.DataType == entity.AttrTypeMultiEnum || attr.DataType == entity.AttrTypeTags) && attr.Unique {
		return fmt.Errorf("type %d multi-value attr %q cannot be unique", typ, attr.Key)
	}
	if attr.Unique && !attr.Searchable {
		return fmt.Errorf("type %d unique attr %q must be searchable", typ, attr.Key)
	}
	if (attr.DataType == entity.AttrTypeEnum || attr.DataType == entity.AttrTypeMultiEnum) && len(attr.Options) == 0 {
		return fmt.Errorf("type %d enum attr %q requires options", typ, attr.Key)
	}
	// 复合类型（object / array）：不可检索/唯一/成列（索引为扁平字符串模型），值整体替换
	if entity.IsCompositeAttrDataType(attr.DataType) {
		if attr.Searchable || attr.Unique || attr.ListVisible {
			return fmt.Errorf("type %d composite attr %q cannot be searchable/unique/listVisible", typ, attr.Key)
		}
	}
	switch attr.DataType {
	case entity.AttrTypeObject:
		if len(attr.Fields) == 0 {
			return fmt.Errorf("type %d object attr %q requires Fields", typ, attr.Key)
		}
		if attr.Item != nil || attr.MinItems != 0 || attr.MaxItems != 0 {
			return fmt.Errorf("type %d object attr %q cannot define array constraints", typ, attr.Key)
		}
		seen := map[string]bool{}
		for _, f := range attr.Fields {
			if f.Key == "" || f.Key == entity.ExtraCustomKey {
				return fmt.Errorf("type %d object attr %q has invalid child key %q", typ, attr.Key, f.Key)
			}
			if seen[f.Key] {
				return fmt.Errorf("type %d object attr %q has duplicate child key %q", typ, attr.Key, f.Key)
			}
			seen[f.Key] = true
			if f.IsSecret() {
				return fmt.Errorf("type %d object attr %q child %q cannot be secret", typ, attr.Key, f.Key)
			}
			if err := validateAttrDefConstraints(typ, f, variants, controls); err != nil {
				return err
			}
		}
	case entity.AttrTypeArray:
		if attr.MinItems < 0 || attr.MaxItems < 0 || (attr.MaxItems > 0 && attr.MinItems > attr.MaxItems) {
			return fmt.Errorf("type %d array attr %q invalid items range", typ, attr.Key)
		}
		if attr.Item != nil {
			if attr.Item.Key != "" {
				return fmt.Errorf("type %d array attr %q item must not define key", typ, attr.Key)
			}
			if err := validateAttrDefConstraints(typ, *attr.Item, variants, controls); err != nil {
				return err
			}
		}
	default:
		if len(attr.Fields) > 0 || attr.Item != nil || attr.MinItems != 0 || attr.MaxItems != 0 {
			return fmt.Errorf("type %d attr %q nested definition only allowed for object/array", typ, attr.Key)
		}
	}
	return nil
}

// GetTypeDef 获取类型定义（外层结构副本，未注册返回 ErrTypeNotRegistered）。
//
// 副本只挡直接改字段：Attrs/Variants/ColumnFields 等切片与映射仍与注册表共享，
// 能力接口需要的是只读声明，任何情况下都不得改写它们（改写会污染进程级注册表且无告警）。
func GetTypeDef(typ int8) (*TypeDef, error) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	rt, ok := registry[typ]
	if !ok {
		return nil, ErrTypeNotRegistered
	}
	def := rt.def
	return &def, nil
}

func getRuntime(typ int8) (*typeRuntime, error) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	rt, ok := registry[typ]
	if !ok {
		return nil, ErrTypeNotRegistered
	}
	return rt, nil
}

// RegisteredTypes 返回已注册类型（按数值升序）
func RegisteredTypes() []int8 {
	registryMu.RLock()
	defer registryMu.RUnlock()
	out := make([]int8, 0, len(registry))
	for t := range registry {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// lazyOf 获取类型注册的懒加载能力（未注册或未挂载返回零值, false）。
// lazy.get 内部自带 sync.Once，必须放到锁外执行，避免 factory 内再访问注册表时死锁。
func lazyOf[T any](typ int8, pick func(*typeRuntime) *lazy[T]) (T, bool) {
	var zero T
	registryMu.RLock()
	rt, ok := registry[typ]
	registryMu.RUnlock()
	if !ok {
		return zero, false
	}
	v := pick(rt).get()
	if any(v) == nil {
		return zero, false
	}
	return v, true
}

// GetMetricProvider 获取类型注册的指标提供者（未注册返回 nil, false）。
// 告警评估器等消费方通过它批量采样指标，不直接注入各业务模块应用服务。
func GetMetricProvider(typ int8) (MetricProvider, bool) {
	return lazyOf(typ, func(rt *typeRuntime) *lazy[MetricProvider] { return &rt.metrics })
}

// GetResourceDescriber 获取类型注册的资源描述器（未注册返回 nil, false）
func GetResourceDescriber(typ int8) (ResourceDescriber, bool) {
	return lazyOf(typ, func(rt *typeRuntime) *lazy[ResourceDescriber] { return &rt.describer })
}

// GetOperationTargetProvider 获取类型注册的操作目标提供者（未注册返回 nil, false）
func GetOperationTargetProvider(typ int8) (OperationTargetProvider, bool) {
	return lazyOf(typ, func(rt *typeRuntime) *lazy[OperationTargetProvider] { return &rt.targets })
}

// ValidateStartup 启动期元数据自检：所有可统一管理的类型必须已注册
func ValidateStartup() error {
	registryMu.RLock()
	defer registryMu.RUnlock()
	missing := make([]string, 0)
	for _, t := range managedTypes() {
		if _, ok := registry[t]; !ok {
			missing = append(missing, fmt.Sprintf("%d", t))
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("resource types not registered: %s", strings.Join(missing, ","))
	}
	// 内置类型的身份声明（属性列 + 归一化器）必须与 resmodel 冻结表逐项一致（fail-closed 阻断启动）
	if err := validateBuiltinIdentityDeclarations(); err != nil {
		return err
	}
	// 数据类型声明的索引归一策略必须有对应算法（内置或已注册），否则索引值与筛选值会对不上
	if err := validateIndexKinds(); err != nil {
		return err
	}
	return nil
}

// resetRegistryForTest 仅测试使用：清空注册表
func resetRegistryForTest() {
	registryMu.Lock()
	defer registryMu.Unlock()
	registry = map[int8]*typeRuntime{}
}
