package application

import (
	"context"
	"fmt"
	accessapp "mayfly-go/internal/access/application"
	"mayfly-go/internal/machine/application/dto"
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/domain/repository"
	"mayfly-go/internal/machine/imsg"
	"mayfly-go/internal/machine/infra/cache"
	"mayfly-go/internal/machine/mcm"
	"mayfly-go/internal/pkg/utils"
	tagapp "mayfly-go/internal/tag/application"
	tagdto "mayfly-go/internal/tag/application/dto"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/taskx"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/netx"
	"mayfly-go/pkg/utils/stringx"
	"strings"
	"time"
)

type Machine interface {
	base.App[*entity.Machine]

	SaveMachine(ctx context.Context, param *dto.SaveMachine) error

	// 测试机器连接
	TestConn(ctx context.Context, me *entity.Machine, authCert *tagentity.ResourceAuthCert) error

	// 调整机器状态
	ChangeStatus(ctx context.Context, id uint64, status int8) error

	Delete(ctx context.Context, id uint64) error

	// 分页获取机器信息列表
	GetMachineList(condition *entity.MachineQuery, orderBy ...string) (*model.PageResult[*entity.Machine], error)

	// 新建机器客户端连接（需手动调用Close）
	NewCli(ctx context.Context, authCertName string) (*mcm.Cli, error)

	// 获取已缓存的机器连接，若不存在则新建客户端连接并缓存，主要用于定时获取状态等（避免频繁创建连接）
	GetCli(ctx context.Context, id uint64) (*mcm.Cli, error)

	// 根据授权凭证获取客户端连接
	GetCliByAc(ctx context.Context, authCertName string) (*mcm.Cli, error)

	// 获取ssh隧道机器连接
	GetSshTunnelMachine(ctx context.Context, id int) (*mcm.SshTunnelMachine, error)

	// 定时更新机器状态信息
	TimerUpdateStats()

	// 获取机器运行时状态信息
	GetMachineStats(machineId uint64) (*mcm.Stats, error)

	ToMachineInfoByAc(ac string) (*mcm.MachineInfo, error)
	ToMachineInfoById(machineId uint64) (*mcm.MachineInfo, error)
}

type machineAppImpl struct {
	base.AppImpl[*entity.Machine, repository.Machine]

	tagApp              tagapp.TagTreeService   `inject:"T"`
	accessApp           accessapp.Access        `inject:"T"`
	resourceAuthCertApp tagapp.ResourceAuthCert `inject:"T"`

	machineScriptApp      MachineScript                `inject:"T"`
	machineFileApp        MachineFile                  `inject:"T"`
	hostKeyApp            MachineHostKey               `inject:"T"`
	machineProbeRepo      repository.MachineProbe      `inject:"T"`
	machineProbeCheckRepo repository.MachineProbeCheck `inject:"T"`
	machineExecTaskRepo   repository.MachineExecTask   `inject:"T"`
	opsGuard              MachineOpsGuard              `inject:"T"`
}

var _ Machine = (*machineAppImpl)(nil)

var _ (Machine) = (*machineAppImpl)(nil)

// 分页获取机器信息列表
func (m *machineAppImpl) GetMachineList(condition *entity.MachineQuery, orderBy ...string) (*model.PageResult[*entity.Machine], error) {
	return m.GetRepo().GetMachineList(condition, orderBy...)
}

func (m *machineAppImpl) SaveMachine(ctx context.Context, param *dto.SaveMachine) error {
	me := param.Machine
	tagCodePaths := param.TagCodePaths
	authCerts := param.AuthCerts
	resourceType := tagentity.TagTypeMachine

	if len(authCerts) == 0 {
		return errorx.NewBiz("ac cannot be empty")
	}

	oldMachine := &entity.Machine{
		Ip:                 me.Ip,
		Port:               me.Port,
		SshTunnelMachineId: me.SshTunnelMachineId,
	}

	if me.SshTunnelMachineId > 0 {
		if err := m.checkSshTunnelMachine(ctx, me.Ip, me.Port, me.SshTunnelMachineId, nil); err != nil {
			return err
		}
	}

	err := m.GetByCond(oldMachine)
	if me.Id == 0 {
		if err == nil {
			return errorx.NewBizI(ctx, imsg.ErrMachineExist)
		}

		// 新增机器，默认启用状态
		me.Status = entity.MachineStatusEnable
		// 生成随机编号
		me.Code = stringx.Rand(12)
		if err := normalizeMachineProxy(me, nil); err != nil {
			return err
		}

		return m.Tx(ctx, func(ctx context.Context) error {
			return m.Insert(ctx, me)
		}, func(ctx context.Context) error {
			return m.resourceAuthCertApp.RelateAuthCert(ctx, &tagdto.RelateAuthCert{
				ResourceCode: me.Code,
				ResourceType: resourceType,
				AuthCerts:    authCerts,
			})
		}, func(ctx context.Context) error {
			return m.tagApp.SaveResourceTag(ctx, &tagdto.SaveResourceTag{
				ResourceTag:        m.genMachineResourceTag(me, authCerts),
				ParentTagCodePaths: tagCodePaths,
			})
		})
	}

	// 如果存在该库，则校验修改的库是否为该库
	if err == nil && oldMachine.Id != me.Id {
		return errorx.NewBizI(ctx, imsg.ErrMachineExist)
	}
	// 如果调整了SshTunnelMachineId Ip port等会查不到旧数据，故需要根据id获取旧信息将code赋值给标签进行关联
	if oldMachine.Code == "" {
		loaded, loadErr := m.GetById(me.Id)
		if loadErr != nil {
			return errorx.NewBiz("machine not found")
		}
		oldMachine = loaded
	}

	// 代理密码留空代表不修改，需基于旧值合并后再落库
	if err := normalizeMachineProxy(me, oldMachine); err != nil {
		return err
	}

	// 校验当前操作者是否有权操作该资源，防止越权修改他人资源信息
	if err := m.accessApp.CheckByCode(ctx, int8(tagentity.TagTypeMachine), oldMachine.Code); err != nil {
		return err
	}

	// 变更前该机器的凭证名清单（本次编辑可能移除某些凭证，必须在更新关系前取）；
	// 查不到清单就无法在提交后回收旧池，宁可本次失败也不留陈旧连接
	oldAuthCertNames, err := m.machineAuthCertNames(oldMachine.Code)
	if err != nil {
		return err
	}

	// 防止误传修改
	me.Code = ""
	if err := m.Tx(ctx, func(ctx context.Context) error {
		return m.UpdateById(ctx, me)
	}, func(ctx context.Context) error {
		return m.resourceAuthCertApp.RelateAuthCert(ctx, &tagdto.RelateAuthCert{
			ResourceCode: oldMachine.Code,
			ResourceType: resourceType,
			AuthCerts:    authCerts,
		})
	}, func(ctx context.Context) error {
		if oldMachine.Name != me.Name {
			if err := m.tagApp.UpdateTagName(ctx, tagentity.TagTypeMachine, oldMachine.Code, me.Name); err != nil {
				return err
			}
		}
		return m.tagApp.SaveResourceTag(ctx, &tagdto.SaveResourceTag{
			ResourceTag:        m.genMachineResourceTag(oldMachine, authCerts),
			ParentTagCodePaths: tagCodePaths,
		})
	}); err != nil {
		return err
	}

	// 提交成功后关闭该机器名下所有凭证的连接池（连接参数/凭证可能已变，旧连接必须失效）；
	// 新旧凭证名都关：被本次编辑移除的凭证也要把它们的池回收掉
	closeNames := oldAuthCertNames
	for _, ac := range authCerts {
		if ac != nil {
			closeNames = append(closeNames, ac.Name)
		}
	}
	mcm.DeleteCli(me.Id, closeNames...)
	return nil
}

func (m *machineAppImpl) TestConn(ctx context.Context, me *entity.Machine, authCert *tagentity.ResourceAuthCert) error {
	// 保留编辑态 id：测试连接用表单明文密码，密码留空时要回查该机器已保存的密文
	machineId := me.Id
	me.Id = 0

	authCert, err := m.resourceAuthCertApp.GetRealAuthCert(authCert)
	if err != nil {
		return err
	}

	// 测试连接的表单密码是明文（或留空复用库中密文），与生产装配的密文语义不同
	proxyDialer, err := m.resolveTestProxy(me, machineId)
	if err != nil {
		return err
	}
	mi, err := m.buildMi(me, authCert, proxyDialer)
	if err != nil {
		return err
	}
	cli, err := mi.Conn(ctx)
	if err != nil {
		return err
	}
	if cerr := cli.Close(); cerr != nil {
		logx.Warnf("[machine] close test connection failed: %v", cerr)
	}
	return nil
}

func (m *machineAppImpl) ChangeStatus(ctx context.Context, id uint64, status int8) error {
	if status != entity.MachineStatusDisable {
		machine := new(entity.Machine)
		machine.Id = id
		machine.Status = status
		return m.UpdateById(ctx, machine)
	}

	// 停用要断开已有连接：先取该机器的凭证名清单（Cli 池键），更新成功后关闭它名下全部池
	old, err := m.GetById(id)
	if err != nil {
		return err
	}
	authCertNames, err := m.machineAuthCertNames(old.Code)
	if err != nil {
		return err
	}
	machine := new(entity.Machine)
	machine.Id = id
	machine.Status = status
	if err := m.UpdateById(ctx, machine); err != nil {
		return err
	}
	mcm.DeleteCli(id, authCertNames...)
	return nil
}

// machineAuthCertNames 取某机器名下全部授权凭证名：Cli 池键就是凭证名，
// 关池只能按这份事实清单，不能靠取连接反查归属（池为空时会漏）。
// 查询失败必须上抛：调用方要在提交后关旧池，拿不到清单就会静默漏关
func (m *machineAppImpl) machineAuthCertNames(machineCode string) ([]string, error) {
	if machineCode == "" {
		return nil, nil
	}
	certs, err := m.resourceAuthCertApp.ListResourceAuthCerts(tagentity.TagTypeMachine, machineCode)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(certs))
	for _, ac := range certs {
		names = append(names, ac.Name)
	}
	return names, nil
}

// 根据条件获取机器信息
func (m *machineAppImpl) Delete(ctx context.Context, id uint64) error {
	machine, err := m.GetById(id)
	if err != nil {
		return errorx.NewBiz("machine not found")
	}
	// 删除前显式校验资源访问权，不能依赖后续标签清理时的隐式鉴权
	if err := m.accessApp.CheckByCode(ctx, int8(tagentity.TagTypeMachine), machine.Code); err != nil {
		return err
	}
	// 与探测配置创建、执行任务创建共享机器生命周期互斥，避免删除期间产生新孤儿。
	lifecycleKey := machineLifecycleKey(id)
	lifecycleRunID, ok := m.opsGuard.Acquire(lifecycleKey)
	if !ok {
		return errorx.NewBiz("machine is busy")
	}
	probeRuns := make([]string, 0)
	var machineProbes []*entity.MachineProbe
	releaseLocks := func() {
		for index, runID := range probeRuns {
			m.opsGuard.Release(machineProbeRunKey(machineProbes[index].Id), runID)
		}
		m.opsGuard.Release(lifecycleKey, lifecycleRunID)
	}

	machineProbes, err = m.machineProbeRepo.SelectByCond(&entity.MachineProbe{MachineId: id})
	if err != nil {
		m.opsGuard.Release(lifecycleKey, lifecycleRunID)
		return err
	}
	for _, probe := range machineProbes {
		runID, acquired := m.opsGuard.Acquire(machineProbeRunKey(probe.Id))
		if !acquired {
			releaseLocks()
			return errorx.NewBiz("a machine probe is running")
		}
		probeRuns = append(probeRuns, runID)
	}
	defer releaseLocks()

	runningTasks, err := m.machineExecTaskRepo.SelectByCond(model.NewCond().Eq("machine_id", id).In("status", []int8{entity.MachineExecTaskPending, entity.MachineExecTaskRunning}))
	if err != nil {
		return err
	}
	if len(runningTasks) > 0 {
		return errorx.NewBiz("machine has pending or running execution tasks")
	}

	// 删除前先取该机器的凭证名清单（事务会清掉凭证关系，事后再查就查不到了）
	authCertNames, err := m.machineAuthCertNames(machine.Code)
	if err != nil {
		return err
	}

	resourceType := tagentity.TagTypeMachine
	if err := m.Tx(ctx,
		func(ctx context.Context) error {
			if err := m.machineFileApp.DeleteByCond(ctx, &entity.MachineFile{MachineId: id}); err != nil {
				return err
			}
			if err := m.machineScriptApp.DeleteByCond(ctx, &entity.MachineScript{MachineId: id}); err != nil {
				return err
			}
			if len(machineProbes) > 0 {
				probeIds := collx.ArrayMap(machineProbes, func(probe *entity.MachineProbe) uint64 { return probe.Id })
				if err := m.machineProbeCheckRepo.DeleteByCond(ctx, model.NewCond().In("probe_id", probeIds)); err != nil {
					return err
				}
			}
			if err := m.machineProbeRepo.DeleteByCond(ctx, &entity.MachineProbe{MachineId: id}); err != nil {
				return err
			}
			return m.DeleteById(ctx, id)
		}, func(ctx context.Context) error {
			return m.tagApp.SaveResourceTag(ctx, &tagdto.SaveResourceTag{
				ResourceTag: &tagdto.ResourceTag{
					Code: machine.Code,
					Type: tagentity.TagTypeMachine,
				},
			})
		}, func(ctx context.Context) error {
			return m.resourceAuthCertApp.RelateAuthCert(ctx, &tagdto.RelateAuthCert{
				ResourceCode: machine.Code,
				ResourceType: resourceType,
			})
		}); err != nil {
		return err
	}

	// 提交成功后再关闭该机器名下所有凭证的缓存客户端与隧道：事务失败时配置未变，不得拆活跃会话的池
	mcm.DeleteCli(id, authCertNames...)
	return nil
}

func (m *machineAppImpl) NewCli(ctx context.Context, authCertName string) (*mcm.Cli, error) {
	if mi, err := m.ToMachineInfoByAc(authCertName); err != nil {
		return nil, err
	} else {
		return mi.Conn(ctx)
	}
}

func (m *machineAppImpl) GetCliByAc(ctx context.Context, authCertName string) (*mcm.Cli, error) {
	return mcm.GetMachineCli(ctx, authCertName, func(ac string) (*mcm.MachineInfo, error) {
		return m.ToMachineInfoByAc(ac)
	})
}

func (m *machineAppImpl) GetCli(ctx context.Context, machineId uint64) (*mcm.Cli, error) {
	_, authCert, err := m.getMachineAndAuthCert(machineId)
	if err != nil {
		return nil, err
	}
	return m.GetCliByAc(ctx, authCert.Name)
}

func (m *machineAppImpl) GetSshTunnelMachine(ctx context.Context, machineId int) (*mcm.SshTunnelMachine, error) {
	return mcm.GetSshTunnelMachine(ctx, machineId, func(mid uint64) (*mcm.MachineInfo, error) {
		return m.ToMachineInfoById(mid)
	})
}

func (m *machineAppImpl) TimerUpdateStats() {
	logx.Debug("start collecting and caching machine state information periodically...")
	_ = taskx.BindCronTaskWithLock("machine-stats", "@every 2m", 90*time.Second, true, func() {
		defer gox.Recover()
		machineIds, _ := m.ListByCond(model.NewModelCond(&entity.Machine{Status: entity.MachineStatusEnable, Protocol: entity.MachineProtocolSsh}).Columns("id"))
		logx.Debugf("[machine] TimerUpdateStats: found %d enabled SSH machines", len(machineIds))
		for _, ma := range machineIds {
			gox.Go(func() {
				mid := ma.Id
				logx.Debugf("time to get machine [id=%d] status information start", mid)
				ctx, cancelFunc := context.WithCancel(context.Background())
				defer cancelFunc()
				cli, err := m.GetCli(ctx, mid)
				if err != nil {
					logx.Errorf("failed to get machine [id=%d] status information periodically, failed to get machine cli: %s", mid, err.Error())
					// 连不上也要落离线点，保证监控趋势不断线（对齐告警「取不到 stats=离线」口径）
					GetMachineMetricApp().SaveOfflineSnapshot(ctx, mid)
					return
				}
				if _, cmdErr := CheckMachineCmd(ctx, cli.Info.CodePath, mcm.StatsShell); cmdErr != nil {
					logx.Errorf("failed to get machine [id=%d] status information periodically: command blocked: %s", mid, cmdErr.Error())
					GetMachineMetricApp().SaveOfflineSnapshot(ctx, mid)
					return
				}
				stats, statsErr := cli.GetAllStats()
				if statsErr != nil {
					// 采不到就是采不到：不能写缓存、不能当成功打日志，也不能落一个全 0 的历史点
					// （指标历史一旦出现人造 0 谷，趋势图与阈值回溯都会被它带偏）
					logx.Errorf("failed to get machine [id=%d] status information periodically: %s", mid, statsErr.Error())
					// 与连不上同一口径：落离线点保证监控趋势不断线
					GetMachineMetricApp().SaveOfflineSnapshot(ctx, mid)
					return
				}
				// 写缓存的失败必须留痕而不是丢弃（告警评估与监控面板都只读这份缓存），但不能因此
				// 连带跳过历史点：两条通路各自独立，下面的既有注释就写着历史是 best-effort
				if saveErr := cache.SaveMachineStats(mid, stats); saveErr != nil {
					logx.Errorf("failed to save machine [id=%d] stats cache: %s", mid, saveErr.Error())
				}
				// 落历史指标点（best-effort，失败仅日志绝不影响采集主流程）
				GetMachineMetricApp().SaveSnapshot(ctx, mid, stats)
				logx.Debugf("time to get the machine [id=%d] status information end, saved to cache", mid)
			}, func(err error) {
				logx.ErrorTrace(fmt.Sprintf("failed to get machine [id=%d] status information on time", ma.Id), err)
			})
		}
	})
}

func (m *machineAppImpl) GetMachineStats(machineId uint64) (*mcm.Stats, error) {
	return cache.GetMachineStats(machineId)
}

// 根据授权凭证,生成机器信息
func (m *machineAppImpl) ToMachineInfoByAc(authCertName string) (*mcm.MachineInfo, error) {
	authCert, err := m.resourceAuthCertApp.GetAuthCert(authCertName)
	if err != nil {
		return nil, err
	}
	if authCert.ResourceType != int8(tagentity.TagTypeMachine) {
		return nil, errorx.NewBiz("the authorization credential does not belong to a machine")
	}

	machine := &entity.Machine{
		Code: authCert.ResourceCode,
	}
	if err := m.GetByCond(machine); err != nil {
		return nil, errorx.NewBiz("the machine information associated with the authorization credential does not exist")
	}

	return m.toMi(machine, authCert)
}

// 生成机器信息，根据授权凭证id填充用户密码等
func (m *machineAppImpl) ToMachineInfoById(machineId uint64) (*mcm.MachineInfo, error) {
	me, authCert, err := m.getMachineAndAuthCert(machineId)
	if err != nil {
		return nil, err
	}

	return m.toMi(me, authCert)
}

func (m *machineAppImpl) getMachineAndAuthCert(machineId uint64) (*entity.Machine, *tagentity.ResourceAuthCert, error) {
	me, err := m.GetById(machineId)
	if err != nil {
		return nil, nil, errorx.NewBizf("[%d] machine not found", machineId)
	}
	if me.Status != entity.MachineStatusEnable && me.Protocol == 1 {
		return nil, nil, errorx.NewBizf("[%s] machine has been disable", me.Code)
	}

	authCert, err := m.resourceAuthCertApp.GetResourceAuthCert(tagentity.TagTypeMachine, me.Code)
	if err != nil {
		return nil, nil, err
	}

	return me, authCert, nil
}

func (m *machineAppImpl) toMi(me *entity.Machine, authCert *tagentity.ResourceAuthCert) (*mcm.MachineInfo, error) {
	// 生产路径：代理配置来自库中 extra（密码为密文）
	proxyDialer, err := resolveMachineProxy(me)
	if err != nil {
		return nil, err
	}
	return m.buildMi(me, authCert, proxyDialer)
}

// buildMi 组装连机器所需的 MachineInfo；proxyDialer 为 nil 表示直连。
// 生产路径与测试连接共用，差异只在代理配置的密码来源（密文解密 / 表单明文）。
func (m *machineAppImpl) buildMi(me *entity.Machine, authCert *tagentity.ResourceAuthCert, proxyDialer netx.OutboundDialer) (*mcm.MachineInfo, error) {
	mi := new(mcm.MachineInfo)
	// 凭据只进拨号器：MachineInfo 会随终端/命令审计日志序列化，extra 里不能带代理密码密文
	mi.ExtraData = sanitizeMachineExtra(me.ExtraData)
	mi.Id = me.Id
	mi.Code = me.Code
	mi.Name = me.Name
	mi.Ip = me.Ip
	mi.Port = me.Port
	mi.CodePath = m.tagApp.ListTagPathByTypeAndCode(int8(tagentity.TagTypeAuthCert), authCert.Name)
	mi.EnableRecorder = me.EnableRecorder
	mi.Protocol = me.Protocol

	mi.AuthCertName = authCert.Name
	mi.Username = authCert.Username
	mi.Password = authCert.Ciphertext
	mi.Passphrase = authCert.GetExtraString(tagentity.ExtraKeyPassphrase)
	mi.AuthMethod = int8(authCert.CiphertextType)

	// 装配主机公钥信任策略（首次信任/指纹比对/失配拒绝），未装配的连接会被连接层拒绝
	mi.HostKeyCallback = m.hostKeyApp.VerifyCallback(mi)

	mi.Proxy = proxyDialer

	// 使用了ssh隧道，则将隧道机器信息也附上
	if me.SshTunnelMachineId > 0 {
		sshTunnelMi, err := m.ToMachineInfoById(uint64(me.SshTunnelMachineId))
		if err != nil {
			return nil, err
		}
		mi.SshTunnelMachine = sshTunnelMi
	}
	return mi, nil
}

// sanitizeMachineExtra 返回不含凭据的 extra 副本（代理密码与一次性清空旗标都不进 MachineInfo）
func sanitizeMachineExtra(extra model.ExtraData) model.ExtraData {
	return entity.CloneExtraWithoutProxyCredential(extra)
}

func (m *machineAppImpl) genMachineResourceTag(me *entity.Machine, authCerts []*tagentity.ResourceAuthCert) *tagdto.ResourceTag {
	authCertTags := collx.ArrayMap[*tagentity.ResourceAuthCert, *tagdto.ResourceTag](authCerts, func(val *tagentity.ResourceAuthCert) *tagdto.ResourceTag {
		return &tagdto.ResourceTag{
			Code: val.Name,
			Name: val.Username,
			Type: tagentity.TagTypeAuthCert,
		}
	})

	return &tagdto.ResourceTag{
		Code:     me.Code,
		Type:     tagentity.TagTypeMachine,
		Name:     me.Name,
		Children: authCertTags,
	}
}

// checkSshTunnelMachine 校验ssh隧道机器是否存在循环隧道
func (m *machineAppImpl) checkSshTunnelMachine(ctx context.Context, ip string, port int, sshTunnelMachineId int, visited map[string]bool) error {
	if visited == nil {
		visited = make(map[string]bool)
	}
	visited[fmt.Sprintf("%s:%d", ip, port)] = true

	stm, err := m.GetById(uint64(sshTunnelMachineId))
	if err != nil {
		return err
	}

	if visited[fmt.Sprintf("%s:%d", stm.Ip, stm.Port)] {
		return errorx.NewBizI(ctx, imsg.ErrSshTunnelCircular)
	}

	if stm.SshTunnelMachineId > 0 {
		return m.checkSshTunnelMachine(ctx, stm.Ip, stm.Port, stm.SshTunnelMachineId, visited)
	}
	return nil
}

// machineProxyBuilders 代理类型 → 拨号器构造器注册表：
// 新增代理协议（如 HTTP CONNECT）只需实现 netx.OutboundDialer 并在此注册，装配与建链代码不动。
var machineProxyBuilders = map[string]func(me *entity.Machine) (netx.OutboundDialer, error){
	entity.MachineProxyTypeSocks5: buildSocks5Dialer,
}

// resolveMachineProxy 生产装配：代理配置来自机器 extra（密码为 AES 密文）。
// 未知 proxyType 直接报错，避免「拼错类型 → 静默直连出网」。
func resolveMachineProxy(me *entity.Machine) (netx.OutboundDialer, error) {
	proxyType := me.GetExtraString(entity.ExtraKeyProxyType)
	switch proxyType {
	case "", entity.MachineProxyTypeNone:
		return nil, nil
	}

	builder, ok := machineProxyBuilders[proxyType]
	if !ok {
		return nil, errorx.NewBizf("[%s] unsupported machine proxy type: %q", me.Name, proxyType)
	}
	return builder(me)
}

// resolveTestProxy 「测试连接」专用：表单里的密码是明文；留空且为编辑态时回查库中密文。
func (m *machineAppImpl) resolveTestProxy(me *entity.Machine, machineId uint64) (netx.OutboundDialer, error) {
	proxyType := me.GetExtraString(entity.ExtraKeyProxyType)
	switch proxyType {
	case "", entity.MachineProxyTypeNone:
		return nil, nil
	case entity.MachineProxyTypeSocks5:
	default:
		return nil, errorx.NewBizf("unsupported machine proxy type: %q", proxyType)
	}

	password := me.GetExtraString(entity.ExtraKeyProxyPassword)
	if password == "" && machineId > 0 {
		if old, err := m.GetById(machineId); err == nil {
			plain, derr := decryptStoredProxyPassword(old.ExtraData)
			if derr != nil {
				return nil, derr
			}
			password = plain
		}
	}
	return newSocks5Dialer(me, password)
}

// buildSocks5Dialer 生产路径：解密库中密文后构造拨号器
func buildSocks5Dialer(me *entity.Machine) (netx.OutboundDialer, error) {
	password, err := decryptStoredProxyPassword(me.ExtraData)
	if err != nil {
		return nil, errorx.NewBizf("[%s] %s", me.Name, err.Error())
	}
	return newSocks5Dialer(me, password)
}

// decryptStoredProxyPassword 解密库中代理密码密文；空密文返回空串
func decryptStoredProxyPassword(extra model.ExtraData) (string, error) {
	cipher := extra.GetExtraString(entity.ExtraKeyProxyPassword)
	if cipher == "" {
		return "", nil
	}
	plain, err := utils.PwdAesDecrypt(cipher)
	if err != nil {
		return "", errorx.NewBizf("decrypt socks5 proxy password failed: %s", err.Error())
	}
	return plain, nil
}

// newSocks5Dialer 校验地址并构造拨号器（密码由调用方按来源提供：密文解密或表单明文）
func newSocks5Dialer(me *entity.Machine, password string) (netx.OutboundDialer, error) {
	addr := strings.TrimSpace(me.GetExtraString(entity.ExtraKeyProxyAddr))
	if addr == "" {
		return nil, errorx.NewBizf("[%s] socks5 proxy address is empty", me.Name)
	}
	return netx.Socks5Config{
		Addr:     addr,
		Username: me.GetExtraString(entity.ExtraKeyProxyUsername),
		Password: password,
	}, nil
}

// normalizeMachineProxy 落库前处理机器级代理配置：
//   - proxyType 白名单校验：空/none 直连，socks5 走代理，其余报错（不允许静默直连）
//   - 启用 socks5：校验地址；proxyPasswordClear=true 时清密文，否则密码留空 = 沿用旧密文，非空则加密
//   - 未启用：清掉密码密文，避免残留凭据随 extra 泄漏
func normalizeMachineProxy(me *entity.Machine, old *entity.Machine) error {
	proxyType := me.GetExtraString(entity.ExtraKeyProxyType)
	clearPassword := me.GetExtraString(entity.ExtraKeyProxyPasswordClear) == "true"
	// 一次性旗标不落库
	me.SetExtraValue(entity.ExtraKeyProxyPasswordClear, "")

	switch proxyType {
	case "", entity.MachineProxyTypeNone:
		me.SetExtraValue(entity.ExtraKeyProxyPassword, "")
		return nil
	case entity.MachineProxyTypeSocks5:
	default:
		return errorx.NewBizf("unsupported machine proxy type: %q", proxyType)
	}

	addr := strings.TrimSpace(me.GetExtraString(entity.ExtraKeyProxyAddr))
	if addr == "" {
		return errorx.NewBiz("socks5 proxy address cannot be empty")
	}
	me.SetExtraValue(entity.ExtraKeyProxyAddr, addr)

	password := me.GetExtraString(entity.ExtraKeyProxyPassword)
	if clearPassword && password != "" {
		return errorx.NewBiz("cannot set and clear socks5 proxy password at the same time")
	}
	switch {
	case clearPassword:
		me.SetExtraValue(entity.ExtraKeyProxyPassword, "")
	case password == "":
		if old != nil {
			me.SetExtraValue(entity.ExtraKeyProxyPassword, old.GetExtraString(entity.ExtraKeyProxyPassword))
		}
	default:
		cipher, err := utils.PwdAesEncrypt(password)
		if err != nil {
			return errorx.NewBizf("encrypt socks5 proxy password failed: %s", err.Error())
		}
		me.SetExtraValue(entity.ExtraKeyProxyPassword, cipher)
	}
	return nil
}
