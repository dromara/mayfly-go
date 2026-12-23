package application

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/domain/repository"
	"mayfly-go/internal/machine/imsg"
	"mayfly-go/internal/machine/mcm"
	"mayfly-go/internal/pkg/consts"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagapp "mayfly-go/internal/tag/application"
	tagdto "mayfly-go/internal/tag/application/dto"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/ioc"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"

	"github.com/spf13/cast"
)

// sshPresetOptions 把算法名列表转成候选项：Label 即算法名原文（rawLabel 链路下发，不走 i18n）
func sshPresetOptions(names ...string) []resourceapp.AttrOption {
	out := make([]resourceapp.AttrOption, 0, len(names))
	for _, n := range names {
		out = append(out, resourceapp.AttrOption{Value: n, Label: n, Raw: true})
	}
	return out
}

// 资源注册：机器类型（type=1）。
//
// variant 即连接协议（ssh/rdp/vnc）；ciphers/keyExchanges 为多值标签，预设常用算法仅作候选
// （tags 校验不白名单化，自定义算法仍可输入），避免手拼算法名易错且不可发现；
// proxyPassword 入 secret_attrs；enableRecorder 为布尔内置属性。
func init() {
	resourceapp.RegisterType(resourceapp.TypeDef{
		Type:          consts.ResourceTypeMachine,
		ModelVersion:  1,
		AttrSets:      []string{resourceapp.AttrSetHostPort, resourceapp.AttrSetVariant, resourceapp.AttrSetTunnel},
		IdentityAttrs: []string{resourceapp.AttrHost, resourceapp.AttrPort, resourceapp.AttrSshTunnelMachineCode},
		Variants: []resourceapp.VariantDef{
			{Value: entity.MachineVariantSsh, Label: "machine.protocolSsh", Default: true},
			{Value: entity.MachineVariantRdp, Label: "machine.protocolRdp"},
			{Value: entity.MachineVariantVnc, Label: "machine.protocolVnc"},
		},
		Attrs: []resourceapp.AttrDef{
			{
				Key: entity.ExtraKeyCiphers, Label: "machine.ciphers", DataType: resentity.AttrTypeTags, Group: "ssh", Variants: []string{entity.MachineVariantSsh},
				Options: sshPresetOptions(
					"chacha20-poly1305@openssh.com",
					"aes256-gcm@openssh.com", "aes128-gcm@openssh.com",
					"aes256-ctr", "aes192-ctr", "aes128-ctr",
				),
			},
			{
				Key: entity.ExtraKeyKeyExchanges, Label: "machine.keyExchanges", DataType: resentity.AttrTypeTags, Group: "ssh", Variants: []string{entity.MachineVariantSsh},
				Options: sshPresetOptions(
					"curve25519-sha256", "curve25519-sha256@libssh.org",
					"diffie-hellman-group16-sha512", "diffie-hellman-group18-sha512",
					"diffie-hellman-group-exchange-sha256",
					"diffie-hellman-group14-sha256",
				),
			},
			{
				Key: entity.ExtraKeyProxyType, Label: "machine.proxyType", DataType: resentity.AttrTypeEnum, Group: "proxy",
				Options: []resourceapp.AttrOption{
					{Value: entity.MachineProxyTypeNone, Label: "machine.proxyTypeNone"},
					{Value: entity.MachineProxyTypeSocks5, Label: "machine.proxyTypeSocks5"},
				},
			},
			{Key: entity.ExtraKeyProxyAddr, Label: "machine.proxyAddr", DataType: resentity.AttrTypeString, Group: "proxy", MaxLen: 255},
			{Key: entity.ExtraKeyProxyUsername, Label: "machine.proxyUsername", DataType: resentity.AttrTypeString, Group: "proxy", MaxLen: 128},
			{
				Key: entity.SecretKeyProxyPassword, Label: "machine.proxyPassword", DataType: resentity.AttrTypeSecret,
				Group: "proxy", Control: "password",
			},
			{Key: extraKeyEnableRecorder, Label: "machine.enableRecorder", DataType: resentity.AttrTypeBool, Group: "terminal", Span: 12},
		},
		// 只有 ssh 子类型能建 SSH 隧道（rdp/vnc 不能）：由类型声明，核心校验与前端候选过滤都读它
		Capabilities: resourceapp.Capabilities{
			UsesAuthCert: true, RequireAuthCert: true, TunnelProvider: true,
			TunnelVariants: []string{entity.MachineVariantSsh},
		},
	},
		resourceapp.WithNormalizer(func() resourceapp.SaveNormalizer { return machineSaveNormalizer{} }),
		resourceapp.WithValidator(func() resourceapp.SaveValidator { return machineSaveValidator{} }),
		resourceapp.WithDeleteGuard(func() resourceapp.DeleteGuard { return machineDeleteGuard{} }),
		resourceapp.WithDeleteCleaner(func() resourceapp.DeleteCleaner { return machineDeleteCleaner{} }),
		resourceapp.WithConnTester(func() resourceapp.ConnTester { return machineConnTester{} }),
		resourceapp.WithPoolEvictListener(mcm.DeleteCli),
		resourceapp.WithTagSubtreeBuilder(func() resourceapp.TagSubtreeBuilder { return machineTagSubtreeBuilder{} }),
		resourceapp.WithResourceDescriber(func() resourceapp.ResourceDescriber { return machineDescriber{} }),
		resourceapp.WithOperationTargetProvider(func() resourceapp.OperationTargetProvider { return machineTargetProvider{} }),
		resourceapp.WithMetricProvider(func() resourceapp.MetricProvider { return machineMetricProvider{} }),
	)
}

// extraKeyEnableRecorder 终端回放开关在 extra 中的键名
const extraKeyEnableRecorder = "enableRecorder"

// ---------- SaveNormalizer ----------

type machineSaveNormalizer struct{}

// NormalizeSave 归一化机器内置属性：
//   - ciphers/keyExchanges 去空白与空项，空列表删键；
//   - 丢弃 extra.proxyPassword / proxyPasswordClear（代理密文只落 secret_attrs）；
//   - proxyType 白名单校验：空/none 直连并清掉代理密码；socks5 校验地址并保留密码
func (machineSaveNormalizer) NormalizeSave(_ context.Context, old, nr *resentity.Resource, _ *resourceapp.SaveContext) error {
	normalizeMachineTags(nr.Extra, entity.ExtraKeyCiphers)
	normalizeMachineTags(nr.Extra, entity.ExtraKeyKeyExchanges)
	delete(nr.Extra, entity.ExtraKeyProxyPassword)
	delete(nr.Extra, entity.ExtraKeyProxyPasswordClear)

	proxyType := strings.TrimSpace(cast.ToString(nr.Extra[entity.ExtraKeyProxyType]))
	switch proxyType {
	case "", entity.MachineProxyTypeNone:
		delete(nr.Extra, entity.ExtraKeyProxyType)
		delete(nr.Extra, entity.ExtraKeyProxyAddr)
		delete(nr.Extra, entity.ExtraKeyProxyUsername)
		return clearMachineProxySecret(nr)
	case entity.MachineProxyTypeSocks5:
	default:
		return resourceapp.NewAttrErr(resourceapp.ErrInvalidAttr, imsg.ErrMachineProxyTypeUnsupported,
			fmt.Sprintf("unsupported machine proxy type: %q", proxyType), "proxyType", proxyType)
	}
	nr.Extra[entity.ExtraKeyProxyType] = proxyType

	addr := strings.TrimSpace(cast.ToString(nr.Extra[entity.ExtraKeyProxyAddr]))
	if addr == "" {
		return resourceapp.NewAttrErr(resourceapp.ErrInvalidAttr, imsg.ErrMachineProxyAddrRequired,
			"socks5 proxy address cannot be empty")
	}
	nr.Extra[entity.ExtraKeyProxyAddr] = addr
	if username := strings.TrimSpace(cast.ToString(nr.Extra[entity.ExtraKeyProxyUsername])); username == "" {
		delete(nr.Extra, entity.ExtraKeyProxyUsername)
	} else {
		nr.Extra[entity.ExtraKeyProxyUsername] = username
	}
	// 密码留空 = 沿用旧密文（MergeSecrets 已按此语义合并）；显式清空走 SecretsClear
	return nil
}

func normalizeMachineTags(extra map[string]any, key string) {
	v, ok := extra[key]
	if !ok || v == nil {
		return
	}
	items := make([]string, 0)
	for _, item := range toStrings(v) {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	items = collx.ArrayDeduplicate(items)
	if len(items) == 0 {
		delete(extra, key)
		return
	}
	extra[key] = items
}

func toStrings(v any) []string {
	switch val := v.(type) {
	case []string:
		return val
	case []any:
		out := make([]string, 0, len(val))
		for _, item := range val {
			out = append(out, cast.ToString(item))
		}
		return out
	case string:
		return strings.Split(val, ",")
	default:
		return nil
	}
}

// clearMachineProxySecret 未启用代理时清掉代理密码，避免残留凭据随 secret_attrs 泄漏
func clearMachineProxySecret(nr *resentity.Resource) error {
	secrets, err := resourceapp.SecretsOf(nr)
	if err != nil {
		return err
	}
	if _, ok := secrets[entity.SecretKeyProxyPassword]; !ok {
		return nil
	}
	delete(secrets, entity.SecretKeyProxyPassword)
	return resourceapp.WriteSecrets(nr, secrets)
}

// ---------- SaveValidator ----------

type machineSaveValidator struct{}

// ValidateSave 校验 SSH 隧道不成环：沿隧道链逐跳回溯，命中已访问地址即判环。
// 自引用已由资源模块通用校验拦截；此处覆盖 A→B→A 等多跳成环。
func (machineSaveValidator) ValidateSave(ctx context.Context, _ *resentity.Resource, nr *resentity.Resource, _ *resourceapp.SaveContext) error {
	if nr.SshTunnelMachineCode == "" {
		return nil
	}
	visited := map[string]bool{
		machineAddrKey(nr.Host, nr.Port): true,
	}
	code := nr.SshTunnelMachineCode
	for code != "" {
		snap, err := resourceapp.GetSnapshotByCode(ctx, consts.ResourceTypeMachine, code)
		if err != nil {
			return resourceapp.NewAttrErr(resourceapp.ErrInvalidAttr, imsg.ErrSshTunnelMachineNotFound,
				fmt.Sprintf("ssh tunnel machine [%s] not found", code), "code", code)
		}
		addr := machineAddrKey(snap.Host, snap.Port)
		if visited[addr] {
			return errorx.NewBizI(ctx, imsg.ErrSshTunnelCircular)
		}
		visited[addr] = true
		code = snap.SshTunnelMachineCode
	}
	return nil
}

func machineAddrKey(host string, port int) string {
	return host + ":" + strconv.Itoa(port)
}

// ---------- DeleteGuard / DeleteCleaner ----------

type machineDeleteGuard struct{}

// GuardDelete 无持有版删除校验（未实现释放闭包语义的通用调用方使用，校验后立即释放锁）
func (g machineDeleteGuard) GuardDelete(ctx context.Context, r *resentity.Resource) error {
	release, err := g.GuardDeleteWithRelease(ctx, r)
	if err != nil {
		return err
	}
	if release != nil {
		release()
	}
	return nil
}

// GuardDeleteWithRelease 删除前校验并持有机器生命周期锁与各探测运行锁：
//   - 与探测保存/执行、执行任务创建共享 machineLifecycleKey / machineProbeRunKey，
//     删除期间拒绝并发写入，探测或任务执行中拒绝删除；
//   - 机器被其他存活资源用作 SSH 隧道时拒绝删除（否则引用方连接配置失真）；
//   - 存在等待/运行中的执行任务时拒绝删除。
//
// 任一校验失败都会释放已持有的锁；成功返回的 release 由资源核心在删除事务结束后调用。
func (machineDeleteGuard) GuardDeleteWithRelease(ctx context.Context, r *resentity.Resource) (func(), error) {
	opsGuard := ioc.Get[MachineOpsGuard]()
	lifecycleKey := machineLifecycleKey(r.Code)
	lifecycleRunID, ok := opsGuard.Acquire(lifecycleKey)
	if !ok {
		return nil, resourceapp.NewAttrErr(resourceapp.ErrInvalidAttr, imsg.ErrMachineBusy,
			"machine is busy with another operation")
	}
	held := []struct{ key, runID string }{{lifecycleKey, lifecycleRunID}}
	releaseAll := func() {
		for i := len(held) - 1; i >= 0; i-- {
			opsGuard.Release(held[i].key, held[i].runID)
		}
	}

	refs, err := resourceapp.GetResourceApp().CountTunnelReferences(ctx, r.Code)
	if err != nil {
		releaseAll()
		return nil, err
	}
	if refs > 0 {
		releaseAll()
		return nil, resourceapp.NewAttrErr(resourceapp.ErrInvalidAttr, imsg.ErrMachineUsedAsTunnel,
			"the machine is used as an ssh tunnel by other resources")
	}
	tasks, err := ioc.Get[repository.MachineExecTask]().SelectByCond(
		model.NewCond().Eq("machine_code", r.Code).In("status", []int8{entity.MachineExecTaskPending, entity.MachineExecTaskRunning}),
	)
	if err != nil {
		releaseAll()
		return nil, err
	}
	if len(tasks) > 0 {
		releaseAll()
		return nil, resourceapp.NewAttrErr(resourceapp.ErrInvalidAttr, imsg.ErrMachineHasExecTasks,
			"machine has pending or running execution tasks")
	}
	probes, err := ioc.Get[repository.MachineProbe]().SelectByCond(&entity.MachineProbe{MachineCode: r.Code})
	if err != nil {
		releaseAll()
		return nil, err
	}
	for _, probe := range probes {
		probeKey := machineProbeRunKey(probe.Id)
		probeRunID, ok := opsGuard.Acquire(probeKey)
		if !ok {
			releaseAll()
			return nil, resourceapp.NewAttrErr(resourceapp.ErrInvalidAttr, imsg.ErrMachineProbeRunning,
				"a machine probe is running")
		}
		held = append(held, struct{ key, runID string }{probeKey, probeRunID})
	}
	return releaseAll, nil
}

type machineDeleteCleaner struct{}

// CleanupDelete 在资源删除事务内清理机器名下的文件配置、脚本、探测配置与探测历史；
// 返回错误整体回滚，保证机器与从属数据原子一致。
func (machineDeleteCleaner) CleanupDelete(ctx context.Context, r *resentity.Resource) error {
	machineCode := r.Code
	if machineCode == "" {
		return nil
	}
	if err := ioc.Get[repository.MachineFile]().DeleteByCond(ctx, &entity.MachineFile{MachineCode: machineCode}); err != nil {
		return err
	}
	if err := ioc.Get[repository.MachineScript]().DeleteByCond(ctx, &entity.MachineScript{MachineCode: machineCode}); err != nil {
		return err
	}
	probeRepo := ioc.Get[repository.MachineProbe]()
	probes, err := probeRepo.SelectByCond(&entity.MachineProbe{MachineCode: machineCode})
	if err != nil {
		return err
	}
	if len(probes) > 0 {
		probeIds := collx.ArrayMap(probes, func(probe *entity.MachineProbe) uint64 { return probe.Id })
		if err := ioc.Get[repository.MachineProbeCheck]().DeleteByCond(ctx, model.NewCond().In("probe_id", probeIds)); err != nil {
			return err
		}
	}
	return probeRepo.DeleteByCond(ctx, &entity.MachineProbe{MachineCode: machineCode})
}

// ---------- ConnTester ----------

type machineConnTester struct{}

// TestConn 用 dry-run 合并后的机器配置与凭证建立临时连接（不入池），连上后立即关闭。
func (machineConnTester) TestConn(ctx context.Context, r *resentity.Resource, ac *tagentity.ResourceAuthCert) (*resourceapp.ConnTestResult, error) {
	start := time.Now()
	snap := r.ToSnapshot()
	me, err := entity.NewMachine(snap)
	if err != nil {
		return machineConnFail(start, r, err), nil
	}
	secrets, err := resourceapp.SecretsOf(r)
	if err != nil {
		return machineConnFail(start, r, err), nil
	}
	mi, err := buildMachineInfo(ctx, me, ac, secrets, machineInfoDeps{
		hostKey: ioc.Get[MachineHostKey](),
		tagApp:  ioc.Get[tagapp.TagTreeService](),
		tunnel: func(ctx context.Context, code string) (*mcm.MachineInfo, error) {
			return GetMachineApp().ToMachineInfoByCode(ctx, code)
		},
	})
	if err != nil {
		return machineConnFail(start, r, err), nil
	}
	cli, err := mi.Conn(ctx)
	if err != nil {
		return machineConnFail(start, r, err), nil
	}
	// 连接已建立即视为通过，关闭临时连接失败不影响连通性结论（与 dbConnTester 一致）
	defer func() { _ = cli.Close() }()
	return resourceapp.ConnTestOK(start,
		resourceapp.DiagnosticItem{Key: "endpoint", Label: "endpoint", Value: resourceapp.EndpointText(r.Host, r.Port), Status: "ok"},
		resourceapp.DiagnosticItem{Key: "protocol", Label: "protocol", Value: r.Variant, Status: "ok"},
	), nil
}

func machineConnFail(start time.Time, r *resentity.Resource, err error) *resourceapp.ConnTestResult {
	if r == nil {
		return resourceapp.ConnTestFail(start, err)
	}
	return resourceapp.ConnTestFail(start, err,
		resourceapp.DiagnosticItem{Key: "endpoint", Label: "endpoint", Value: resourceapp.EndpointText(r.Host, r.Port), Status: "error"},
		resourceapp.DiagnosticItem{Key: "protocol", Label: "protocol", Value: r.Variant, Status: "error"},
	)
}

// ---------- TagSubtreeBuilder ----------

type machineTagSubtreeBuilder struct{}

// BuildChildren 构建机器标签子树：机器 → 授权凭证
func (machineTagSubtreeBuilder) BuildChildren(_ context.Context, _ *resentity.Resource, certs []*tagentity.ResourceAuthCert) ([]*tagdto.ResourceTag, error) {
	return resourceapp.BuildCertTags(certs), nil
}

// ---------- ResourceDescriber ----------

type machineDescriber struct{}

// Describe 资源描述（不含敏感值）
func (machineDescriber) Describe(r *resentity.Resource) (string, map[string]any) {
	return r.Name, map[string]any{
		"type":    "machine",
		"code":    r.Code,
		"ip":      r.Host,
		"port":    r.Port,
		"variant": r.Variant,
		"remark":  r.Remark,
	}
}

// ---------- OperationTargetProvider ----------

// catalogTagTreeApp 目录展开依赖的标签树服务（测试可替换注入）
var catalogTagTreeApp = tagapp.GetTagTreeApp

type machineTargetProvider struct{}

// ListTargets 按授权凭证把一条机器资源展开为多个可操作目标（机器 × 凭证）。
//
// 权限与可用口径与旧 machine_provider / ops 机器列表一致：
//   - 只输出启用状态的 SSH 机器（rdp/vnc 不可命令执行，停用不可操作）；
//   - 凭证集合必须来自账号在「机器 → 授权凭证」标签树上的可达路径，
//     不能直接罗列机器绑定的全部凭证（否则只被授权某凭证的账号会看到未授权凭证）。
func (machineTargetProvider) ListTargets(_ context.Context, r *resentity.Resource, accountId uint64) ([]*resourceapp.OperationTarget, error) {
	if r == nil || r.Code == "" {
		return nil, nil
	}
	if r.Status != resentity.StatusEnable || r.Variant != entity.MachineVariantSsh {
		return nil, nil
	}
	tagTreeApp := catalogTagTreeApp()
	if tagTreeApp == nil {
		return nil, nil
	}
	tags := tagTreeApp.GetAccountTags(accountId, &tagentity.TagTreeQuery{
		TypePaths: collx.AsArray(tagentity.NewTypePaths(tagentity.TagTypeMachine, tagentity.TagTypeAuthCert)),
	})
	if len(tags) == 0 {
		return nil, nil
	}
	certNames := visibleMachineAuthCerts(tags.GetCodePaths(), r.Code)
	if len(certNames) == 0 {
		return nil, nil
	}
	out := make([]*resourceapp.OperationTarget, 0, len(certNames))
	for _, certName := range certNames {
		out = append(out, &resourceapp.OperationTarget{
			Id:          r.Code + ":" + certName,
			Code:        r.Code,
			Name:        r.Name,
			Description: resourceapp.EndpointText(r.Host, r.Port),
			Extra:       map[string]string{"authCertName": certName},
			Detail: map[string]string{
				"ip":           r.Host,
				"port":         strconv.Itoa(r.Port),
				"authCertName": certName,
			},
		})
	}
	return out, nil
}

// visibleMachineAuthCerts 从「机器 → 授权凭证」标签路径中提取指定机器可用的凭证名（去重、升序）。
// 路径缺少机器段/凭证段或机器不匹配的一律丢弃，避免把不完整路径误当成可操作凭证。
// 升序输出：上游 SimpleTagTrees.GetCodePaths 由 map 键产出（顺序随机），排序保证目标列表稳定。
func visibleMachineAuthCerts(codePaths []string, machineCode string) []string {
	certNames := make([]string, 0)
	for _, codePath := range codePaths {
		cp := tagentity.CodePath(codePath)
		if cp.GetCode(tagentity.TagTypeMachine) != machineCode {
			continue
		}
		certName := cp.GetCode(tagentity.TagTypeAuthCert)
		if certName == "" || slices.Contains(certNames, certName) {
			continue
		}
		certNames = append(certNames, certName)
	}
	slices.Sort(certNames)
	return certNames
}

// ---------- MetricProvider ----------

// 机器指标名（与告警模块指标定义同口径）
const (
	MetricCpuRate   = "cpu_rate"
	MetricMemRate   = "mem_rate"
	MetricDiskUsage = "disk_usage"
	MetricStatus    = "status"
)

type machineMetricProvider struct{}

// ResourceName 机器展示名
func (machineMetricProvider) ResourceName(r *resentity.Resource) string {
	if r == nil {
		return ""
	}
	return r.Name
}

// CollectMetrics 采集机器指标快照：取运行时状态缓存并换算为指标值。
// 一次采样覆盖本次请求的全部指标（同一时间快照）；取不到状态时：
//   - status 属存活类指标，给出离线结论（0）；
//   - 其余指标写入 Unavailable，由告警模块把本轮判定标为不可靠。
func (machineMetricProvider) CollectMetrics(_ context.Context, r *resentity.Resource, metrics []string) (*resourceapp.MetricSnapshot, error) {
	snap := &resourceapp.MetricSnapshot{
		Values:      map[string]float64{},
		Unavailable: map[string]string{},
		SampledAt:   time.Now(),
	}
	if r == nil {
		for _, metric := range metrics {
			snap.Unavailable[metric] = "resource is empty"
		}
		return snap, nil
	}
	stats, statsErr := getMachineStats(r.Code)
	for _, metric := range metrics {
		value, err := extractMachineMetric(stats, statsErr, metric)
		if err != nil {
			snap.Unavailable[metric] = err.Error()
			continue
		}
		snap.Values[metric] = value
	}
	return snap, nil
}

// extractMachineMetric 从运行时状态提取指定指标；未知指标返回错误（标记不可判定）
func extractMachineMetric(stats *mcm.Stats, statsErr error, metric string) (float64, error) {
	switch metric {
	case MetricCpuRate:
		return extractCpuRate(stats, statsErr)
	case MetricMemRate:
		return extractMemRate(stats, statsErr)
	case MetricDiskUsage:
		return extractDiskUsage(stats, statsErr)
	case MetricStatus:
		return extractStatus(stats, statsErr)
	default:
		return 0, fmt.Errorf("unsupported metric: %s", metric)
	}
}

// extractStatus 在线状态指标：取不到 stats 时视为离线(0)，取到时视为在线(1)。
func extractStatus(_ *mcm.Stats, statsErr error) (float64, error) {
	if statsErr != nil {
		return 0, nil // 离线
	}
	return 1, nil // 在线
}

// extractCpuRate CPU 使用率 = 100 - 空闲占比
func extractCpuRate(stats *mcm.Stats, statsErr error) (float64, error) {
	if statsErr != nil {
		return 0, fmt.Errorf("machine stats unavailable: %w", statsErr)
	}
	return 100 - float64(stats.CPU.Idle), nil
}

func extractMemRate(stats *mcm.Stats, statsErr error) (float64, error) {
	if statsErr != nil {
		return 0, fmt.Errorf("machine stats unavailable: %w", statsErr)
	}
	total := stats.MemInfo.Total
	available := stats.MemInfo.Available
	// 总内存为 0 说明数据不可信，返回错误而非伪造成 0%，避免误判为"已恢复"
	if total == 0 {
		return 0, fmt.Errorf("memory total is 0, stats data unreliable")
	}
	return float64(total-available) / float64(total) * 100, nil
}

func extractDiskUsage(stats *mcm.Stats, statsErr error) (float64, error) {
	if statsErr != nil {
		return 0, fmt.Errorf("machine stats unavailable: %w", statsErr)
	}
	if len(stats.FSInfos) == 0 {
		return 0, fmt.Errorf("no filesystem info in stats")
	}

	// 优先根分区；不存在时取所有挂载点中最高使用率（告警场景关注最满的盘）
	var maxUsage float64
	var maxFound bool
	for _, fs := range stats.FSInfos {
		total := fs.Used + fs.Free
		if total == 0 {
			continue
		}
		usage := float64(fs.Used) / float64(total) * 100
		if fs.MountPoint == "/" {
			return usage, nil
		}
		if !maxFound || usage > maxUsage {
			maxUsage, maxFound = usage, true
		}
	}
	if !maxFound {
		return 0, fmt.Errorf("no usable filesystem partition found")
	}
	return maxUsage, nil
}
