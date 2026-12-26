package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/imsg"
	"mayfly-go/internal/machine/mcm"
	"mayfly-go/internal/pkg/consts"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/taskx"
	"mayfly-go/pkg/utils/netx"
)

// Machine 机器应用服务：资源的增删改查/启停/列表/连接测试由资源模块统一提供，
// 本模块保留运行期能力（按资源快照构造连接信息、连接池与隧道池、状态采集）。
type Machine interface {
	// GetByCode 按资源 code 获取机器领域投影（运行态消费：停用资源拒绝）
	GetByCode(ctx context.Context, code string) (*entity.Machine, error)

	// GetLiveByCode 按资源 code 获取存活机器领域投影（管理面入口：只校验存在与类型，不判停用）
	GetLiveByCode(ctx context.Context, code string) (*entity.Machine, error)

	// ListByCode 批量按资源 code 获取机器领域投影（不存在、非机器类型或停用的忽略）
	ListByCode(ctx context.Context, codes []string) ([]*entity.Machine, error)

	// ListAll 列出全部启用机器（停用资源不参与运行态消费）
	ListAll(ctx context.Context) ([]*entity.Machine, error)

	// 新建机器客户端连接（需手动调用Close）
	NewCli(ctx context.Context, authCertCode string) (*mcm.Cli, error)

	// 获取已缓存的机器连接，若不存在则新建客户端连接并缓存，主要用于定时获取状态等（避免频繁创建连接）
	GetCliByCode(ctx context.Context, machineCode string) (*mcm.Cli, error)

	// 根据授权凭证获取客户端连接
	GetCliByAc(ctx context.Context, authCertCode string) (*mcm.Cli, error)

	// 按机器 code 获取ssh隧道机器连接（统一资源模型口径）
	GetSshTunnelMachineByCode(ctx context.Context, machineCode string) (*mcm.SshTunnelMachine, error)

	// 定时更新机器状态信息
	TimerUpdateStats()

	// 获取机器运行时状态信息
	GetMachineStats(machineCode string) (*mcm.Stats, error)

	// ToMachineInfoByAc 根据授权凭证编码生成机器连接信息
	ToMachineInfoByAc(ctx context.Context, authCertCode string) (*mcm.MachineInfo, error)

	// ToMachineInfoByCode 按机器资源 code 生成机器连接信息
	ToMachineInfoByCode(ctx context.Context, machineCode string) (*mcm.MachineInfo, error)
}

type machineAppImpl struct {
	resourceApp         resourceapp.Resource    `inject:"T"`
	tagApp              tagapp.TagTreeReader    `inject:"T"`
	resourceAuthCertApp tagapp.ResourceAuthCert `inject:"T"`
	hostKeyApp          MachineHostKey          `inject:"T"`
}

var _ Machine = (*machineAppImpl)(nil)

// GetByCode 按资源 code 读取机器投影（停用资源被快照入口拒绝）
func (m *machineAppImpl) GetByCode(ctx context.Context, code string) (*entity.Machine, error) {
	snap, err := m.resourceApp.GetSnapshotByCode(ctx, consts.ResourceTypeMachine, code)
	if err != nil {
		return nil, machineLookupErr(ctx, code, err)
	}
	return entity.NewMachine(snap)
}

// GetLiveByCode 按资源 code 读取存活机器投影（管理面入口：停用资源仍可被编辑/删除）
func (m *machineAppImpl) GetLiveByCode(ctx context.Context, code string) (*entity.Machine, error) {
	snap, err := m.resourceApp.GetLiveSnapshotByCode(ctx, consts.ResourceTypeMachine, code)
	if err != nil {
		if errors.Is(err, resourceapp.ErrResourceNotFound) {
			return nil, errorx.NewBizI(ctx, imsg.ErrMachineNotFoundById, "machineCode", code)
		}
		return nil, err
	}
	return entity.NewMachine(snap)
}

// machineLookupErr 机器快照查询失败的错误映射：停用与不存在分流，其余底层错误原样透传
func machineLookupErr(ctx context.Context, machineCode string, err error) error {
	switch {
	case errors.Is(err, resourceapp.ErrResourceDisabled):
		return errorx.NewBizI(ctx, imsg.ErrMachineDisabled, "machineCode", machineCode)
	case errors.Is(err, resourceapp.ErrResourceNotFound):
		return errorx.NewBizI(ctx, imsg.ErrMachineNotFoundById, "machineCode", machineCode)
	default:
		return err
	}
}

// ListByCode 批量读取机器投影；不存在的 code 直接忽略
func (m *machineAppImpl) ListByCode(ctx context.Context, codes []string) ([]*entity.Machine, error) {
	snaps, err := m.resourceApp.ListSnapshotsByCodes(ctx, consts.ResourceTypeMachine, codes)
	if err != nil {
		return nil, err
	}
	out := make([]*entity.Machine, 0, len(snaps))
	for _, snap := range snaps {
		me, err := entity.NewMachine(snap)
		if err != nil {
			return nil, err
		}
		if me != nil {
			out = append(out, me)
		}
	}
	return out, nil
}

// ListAll 列出全部启用机器
func (m *machineAppImpl) ListAll(ctx context.Context) ([]*entity.Machine, error) {
	snaps, err := m.resourceApp.ListSnapshotsByType(ctx, consts.ResourceTypeMachine)
	if err != nil {
		return nil, err
	}
	out := make([]*entity.Machine, 0, len(snaps))
	for _, snap := range snaps {
		me, err := entity.NewMachine(snap)
		if err != nil {
			return nil, err
		}
		if me != nil {
			out = append(out, me)
		}
	}
	return out, nil
}

func (m *machineAppImpl) NewCli(ctx context.Context, authCertCode string) (*mcm.Cli, error) {
	mi, err := m.ToMachineInfoByAc(ctx, authCertCode)
	if err != nil {
		return nil, err
	}
	return mi.Conn(ctx)
}

func (m *machineAppImpl) GetCliByAc(ctx context.Context, authCertCode string) (*mcm.Cli, error) {
	authCert, err := m.machineAuthCert(authCertCode)
	if err != nil {
		return nil, err
	}
	snap, err := m.resourceApp.GetSnapshotByCode(ctx, consts.ResourceTypeMachine, authCert.ResourceCode)
	if err != nil {
		return nil, machineLookupErr(ctx, authCert.ResourceCode, err)
	}
	return m.getCachedCli(ctx, snap, authCert)
}

func (m *machineAppImpl) GetCliByCode(ctx context.Context, machineCode string) (*mcm.Cli, error) {
	if strings.TrimSpace(machineCode) == "" {
		return nil, errorx.NewBiz("machine code is empty")
	}
	snap, authCert, err := m.machineCliSource(ctx, machineCode)
	if err != nil {
		return nil, err
	}
	return m.getCachedCli(ctx, snap, authCert)
}

// GetSshTunnelMachineByCode 按机器 code 获取 ssh 隧道机器（池键含机器连接配置指纹）。
func (m *machineAppImpl) GetSshTunnelMachineByCode(ctx context.Context, machineCode string) (*mcm.SshTunnelMachine, error) {
	if strings.TrimSpace(machineCode) == "" {
		return nil, errorx.NewBiz("ssh tunnel machine code is empty")
	}
	snap, authCert, err := m.machineCliSource(ctx, machineCode)
	if err != nil {
		return nil, err
	}
	return mcm.GetSshTunnelMachineByCode(ctx, snap.Code, resourceapp.Fingerprint(snap, authCert), func(opCtx context.Context) (*mcm.MachineInfo, error) {
		return m.buildMachineInfoBySnapshot(opCtx, snap, authCert)
	})
}

// machineAuthCert 按授权凭证编码读取凭证并校验其归属机器资源
func (m *machineAppImpl) machineAuthCert(authCertCode string) (*tagentity.ResourceAuthCert, error) {
	authCert, err := m.resourceAuthCertApp.GetAuthCert(authCertCode)
	if err != nil {
		return nil, err
	}
	if authCert.ResourceType != int8(tagentity.TagTypeMachine) {
		return nil, errorx.NewBiz("the authorization credential does not belong to a machine")
	}
	return authCert, nil
}

// machineCliSource 读取连接池键计算与连接装配共用的最小数据源（机器快照 + 默认授权凭证）。
// 指纹仅依赖这两项，装配（解密 secret、递归隧道链）延迟到池未命中时由 buildMachineInfoBySnapshot 执行。
func (m *machineAppImpl) machineCliSource(ctx context.Context, machineCode string) (*resentity.ResourceSnapshot, *tagentity.ResourceAuthCert, error) {
	snap, err := m.resourceApp.GetSnapshotByCode(ctx, consts.ResourceTypeMachine, machineCode)
	if err != nil {
		return nil, nil, machineLookupErr(ctx, machineCode, err)
	}
	authCert, err := m.resourceAuthCertApp.GetResourceAuthCert(ctx, tagentity.TagTypeMachine, machineCode)
	if err != nil {
		return nil, nil, err
	}
	return snap, authCert, nil
}

// getCachedCli 以（资源快照 + 凭证）指纹为池键取缓存连接；缓存命中不触发完整装配
func (m *machineAppImpl) getCachedCli(ctx context.Context, snap *resentity.ResourceSnapshot, authCert *tagentity.ResourceAuthCert) (*mcm.Cli, error) {
	return mcm.GetMachineCli(ctx, snap.Code, resourceapp.Fingerprint(snap, authCert), func(opCtx context.Context) (*mcm.MachineInfo, error) {
		return m.buildMachineInfoBySnapshot(opCtx, snap, authCert)
	})
}

// buildMachineInfoBySnapshot 由快照装配完整连接信息（解密 secret 属性、递归隧道链、代理拨号器）
func (m *machineAppImpl) buildMachineInfoBySnapshot(ctx context.Context, snap *resentity.ResourceSnapshot, authCert *tagentity.ResourceAuthCert) (*mcm.MachineInfo, error) {
	me, err := entity.NewMachine(snap)
	if err != nil {
		return nil, err
	}
	secrets, err := m.resourceApp.GetSecrets(ctx, consts.ResourceTypeMachine, me.Code)
	if err != nil {
		return nil, err
	}
	return buildMachineInfo(ctx, me, authCert, secrets, m.infoDeps())
}

// infoDeps 运行期连接装配依赖
func (m *machineAppImpl) infoDeps() machineInfoDeps {
	return machineInfoDeps{
		hostKey: m.hostKeyApp,
		tagApp:  m.tagApp,
		tunnel: func(ctx context.Context, code string) (*mcm.MachineInfo, error) {
			return m.ToMachineInfoByCode(ctx, code)
		},
	}
}

func (m *machineAppImpl) TimerUpdateStats() {
	logx.Debug("start collecting and caching machine state information periodically...")
	_ = taskx.BindCronTaskWithLock("machine-stats", "@every 2m", 90*time.Second, true, func() {
		defer gox.Recover()
		machines, err := m.ListAll(context.Background())
		if err != nil {
			logx.Errorf("[machine] TimerUpdateStats: list machines failed: %s", err.Error())
			return
		}
		targets := make([]*entity.Machine, 0, len(machines))
		for _, me := range machines {
			if me.IsEnabled() && me.IsSsh() {
				targets = append(targets, me)
			}
		}
		logx.Debugf("[machine] TimerUpdateStats: found %d enabled SSH machines", len(targets))
		for _, ma := range targets {
			gox.Go(func() {
				machineCode := ma.Code
				logx.Debugf("time to get machine [code=%s] status information start", machineCode)
				ctx, cancelFunc := context.WithCancel(context.Background())
				defer cancelFunc()
				cli, err := m.GetCliByCode(ctx, machineCode)
				if err != nil {
					logx.Errorf("failed to get machine [code=%s] status information periodically, failed to get machine cli: %s", machineCode, err.Error())
					// 连不上也要落离线点，保证监控趋势不断线（对齐告警「取不到 stats=离线」口径）
					GetMachineMetricApp().SaveOfflineSnapshot(ctx, machineCode)
					return
				}
				if _, cmdErr := CheckMachineCmd(ctx, cli.Info.CodePath, mcm.StatsShell); cmdErr != nil {
					logx.Errorf("failed to get machine [code=%s] status information periodically: command blocked: %s", machineCode, cmdErr.Error())
					GetMachineMetricApp().SaveOfflineSnapshot(ctx, machineCode)
					return
				}
				stats, statsErr := cli.GetAllStats()
				if statsErr != nil {
					// 采不到就是采不到：不能写缓存、不能当成功打日志，也不能落一个全 0 的历史点
					// （指标历史一旦出现人造 0 谷，趋势图与阈值回溯都会被它带偏）
					logx.Errorf("failed to get machine [code=%s] status information periodically: %s", machineCode, statsErr.Error())
					// 与连不上同一口径：落离线点保证监控趋势不断线
					GetMachineMetricApp().SaveOfflineSnapshot(ctx, machineCode)
					return
				}
				// 写缓存的失败必须留痕而不是丢弃（告警评估与监控面板都只读这份缓存），但不能因此
				// 连带跳过历史点：两条通路各自独立，下面的既有注释就写着历史是 best-effort
				if saveErr := saveMachineStats(machineCode, stats); saveErr != nil {
					logx.Errorf("failed to save machine [code=%s] stats cache: %s", machineCode, saveErr.Error())
				}
				// 落历史指标点（best-effort，失败仅日志绝不影响采集主流程）
				GetMachineMetricApp().SaveSnapshot(ctx, machineCode, stats)
				logx.Debugf("time to get the machine [code=%s] status information end, saved to cache", machineCode)
			}, func(err error) {
				logx.ErrorTrace(fmt.Sprintf("failed to get machine [code=%s] status information on time", ma.Code), err)
			})
		}
	})
}

func (m *machineAppImpl) GetMachineStats(machineCode string) (*mcm.Stats, error) {
	return getMachineStats(machineCode)
}

// ToMachineInfoByAc 根据授权凭证生成机器连接信息
func (m *machineAppImpl) ToMachineInfoByAc(ctx context.Context, authCertCode string) (*mcm.MachineInfo, error) {
	authCert, err := m.machineAuthCert(authCertCode)
	if err != nil {
		return nil, err
	}
	return m.toMachineInfoByCode(ctx, authCert.ResourceCode, authCert)
}

// ToMachineInfoByCode 按机器资源 code 生成连接信息（默认凭证：该机器名下第一张授权凭证）
func (m *machineAppImpl) ToMachineInfoByCode(ctx context.Context, machineCode string) (*mcm.MachineInfo, error) {
	if strings.TrimSpace(machineCode) == "" {
		return nil, errorx.NewBiz("machine code is empty")
	}
	authCert, err := m.resourceAuthCertApp.GetResourceAuthCert(ctx, tagentity.TagTypeMachine, machineCode)
	if err != nil {
		return nil, err
	}
	return m.toMachineInfoByCode(ctx, machineCode, authCert)
}

func (m *machineAppImpl) toMachineInfoByCode(ctx context.Context, machineCode string, authCert *tagentity.ResourceAuthCert) (*mcm.MachineInfo, error) {
	snap, err := m.resourceApp.GetSnapshotByCode(ctx, consts.ResourceTypeMachine, machineCode)
	if err != nil {
		return nil, machineLookupErr(ctx, machineCode, err)
	}
	return m.buildMachineInfoBySnapshot(ctx, snap, authCert)
}

// machineInfoDeps 组装连接信息所需的外部依赖（测试连接与运行期共用，便于单测注入）
type machineInfoDeps struct {
	hostKey MachineHostKey
	tagApp  tagapp.TagTreeReader
	tunnel  func(ctx context.Context, machineCode string) (*mcm.MachineInfo, error)
}

// buildMachineInfo 由机器领域投影、授权凭证与解密后的密钥组装连接信息；代理拨号器在此装配。
func buildMachineInfo(ctx context.Context, me *entity.Machine, authCert *tagentity.ResourceAuthCert, secrets map[string]string, deps machineInfoDeps) (*mcm.MachineInfo, error) {
	if me == nil {
		return nil, errorx.NewBiz("machine is nil")
	}
	if authCert == nil {
		return nil, errorx.NewBiz("auth cert is required")
	}
	mi := new(mcm.MachineInfo)
	// 凭据只进拨号器：MachineInfo 会随终端/命令审计日志序列化，extra 里不能带代理密码
	mi.ExtraData = model.ExtraData{Extra: sanitizeMachineExtra(me.Extra)}
	mi.Code = me.Code
	mi.Name = me.Name
	mi.Variant = me.Variant
	mi.Ip = me.Host
	mi.Port = me.Port
	mi.Fingerprint = resourceapp.Fingerprint(&me.ResourceSnapshot, authCert)
	mi.EnableRecorder = me.Spec.EnableRecorder
	if deps.tagApp != nil {
		codePaths, err := deps.tagApp.ListTagPathByTypeAndCode(ctx, int8(tagentity.TagTypeAuthCert), authCert.Code)
		if err != nil {
			return nil, err
		}
		mi.CodePath = codePaths
	}

	mi.AuthCertCode = authCert.Code
	mi.Username = authCert.Username
	mi.Password = authCert.Ciphertext
	mi.Passphrase = authCert.GetExtraString(tagentity.ExtraKeyPassphrase)
	mi.AuthMethod = int8(authCert.CiphertextType)

	// 装配主机公钥信任策略（首次信任/指纹比对/失配拒绝），未装配的连接会被连接层拒绝
	if deps.hostKey != nil {
		mi.HostKeyCallback = deps.hostKey.VerifyCallback(ctx, mi)
	}

	proxyDialer, err := resolveMachineProxy(me, secrets)
	if err != nil {
		return nil, err
	}
	mi.Proxy = proxyDialer

	// 使用了ssh隧道，则将隧道机器信息也附上
	if me.SshTunnelMachineCode != "" {
		if deps.tunnel == nil {
			return nil, errorx.NewBiz("ssh tunnel machine resolver is not configured")
		}
		sshTunnelMi, err := deps.tunnel(ctx, me.SshTunnelMachineCode)
		if err != nil {
			return nil, err
		}
		mi.SshTunnelMachine = sshTunnelMi
	}
	return mi, nil
}

// sanitizeMachineExtra 返回不含凭据的 extra 副本（代理密码与一次性清空旗标都不进 MachineInfo）
func sanitizeMachineExtra(extra map[string]any) map[string]any {
	out := make(map[string]any, len(extra))
	for k, v := range extra {
		switch k {
		case entity.ExtraKeyProxyPassword, entity.ExtraKeyProxyPasswordClear:
			continue
		}
		out[k] = v
	}
	return out
}

// machineProxyBuilders 代理类型 → 拨号器构造器注册表：
// 新增代理协议（如 HTTP CONNECT）只需实现 netx.OutboundDialer 并在此注册，装配与建链代码不动。
var machineProxyBuilders = map[string]func(me *entity.Machine, secrets map[string]string) (netx.OutboundDialer, error){
	entity.MachineProxyTypeSocks5: buildSocks5Dialer,
}

// resolveMachineProxy 生产装配：代理配置来自机器内置属性，密码来自解密后的 secret_attrs。
// 未知 proxyType 直接报错，避免「拼错类型 → 静默直连出网」。
func resolveMachineProxy(me *entity.Machine, secrets map[string]string) (netx.OutboundDialer, error) {
	proxyType := me.Spec.ProxyType
	switch proxyType {
	case "", entity.MachineProxyTypeNone:
		return nil, nil
	}

	builder, ok := machineProxyBuilders[proxyType]
	if !ok {
		return nil, errorx.NewBizf("[%s] unsupported machine proxy type: %q", me.Name, proxyType)
	}
	return builder(me, secrets)
}

// buildSocks5Dialer 校验地址并构造拨号器（密码取 secret_attrs 解密后的明文）
func buildSocks5Dialer(me *entity.Machine, secrets map[string]string) (netx.OutboundDialer, error) {
	addr := strings.TrimSpace(me.Spec.ProxyAddr)
	if addr == "" {
		return nil, errorx.NewBizf("[%s] socks5 proxy address is empty", me.Name)
	}
	return netx.Socks5Config{
		Addr:     addr,
		Username: strings.TrimSpace(me.Spec.ProxyUsername),
		Password: secrets[entity.SecretKeyProxyPassword],
	}, nil
}
