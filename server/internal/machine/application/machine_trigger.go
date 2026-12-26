package application

import (
	"context"
	"errors"
	accessapp "mayfly-go/internal/access/application"
	accessentity "mayfly-go/internal/access/domain/entity"
	flowapp "mayfly-go/internal/flow/application"
	flowdto "mayfly-go/internal/flow/application/dto"
	flowentity "mayfly-go/internal/flow/domain/entity"
	"mayfly-go/internal/flow/domain/trigger"
	"mayfly-go/internal/machine/imsg"
	"mayfly-go/internal/machine/mcm"
	"mayfly-go/internal/pkg/consts"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/ioc"
	"mayfly-go/pkg/utils/collx"
	"strings"
)

const (
	// MachineRunCmdFlowBizType 机器命令执行场景。
	//
	// 该场景没有审批通过后的执行回调（命令不像 SQL 那样有工单落库与批后重放），
	// 因此可配置级别由触发引擎推导为「仅提醒 / 禁止执行」两态
	MachineRunCmdFlowBizType = "machine_run_cmd_flow"
)

// 触发策略字段 key
const (
	machineFieldCmdText     = "cmdText"
	machineFieldCmd         = "cmd"
	machineFieldCmdNames    = "cmdNames"
	machineFieldBlacklisted = "blacklisted"
	machineFieldUnsafe      = "unsafePattern"
)

// 内置检查项 key
const (
	machineCheckBlacklisted = "machine.cmd-blacklisted"
	machineCheckUnsafe      = "machine.cmd-unsafe-pattern"
)

// init 注册机器命令执行场景的触发策略能力。
//
// 命令管控规则的唯一真源是对象级授权策略（machine.command 种类，作用域 = 资源树节点、
// 模式 = 正则）；这里把「策略是否命中 deny」接成触发策略可引用的事实，
// 处置级别（提醒/禁止）仍由流程定义的触发策略决定，不再散落在各执行入口
func init() {
	flowapp.RegisterTriggerBiz(trigger.BizMeta{
		BizType: MachineRunCmdFlowBizType,
		// 治理的资源类型：保存校验据此判断兜底级别在这些资源上落不落得了地（机器命令无审批通道）
		GovernPaths:    [][]int8{{consts.ResourceTypeMachine}},
		Fields:         machineTriggerFields(),
		Checks:         machineTriggerChecks(),
		Presets:        machineTriggerPresets(),
		SimulateFields: machineSimulateInputs(),
		Simulate:       simulateMachineTriggerInput,
	})
}

func machineTriggerFields() []trigger.TriggerField {
	return []trigger.TriggerField{
		{Key: machineFieldCmdText, TitleKey: "flow.field.cmdText", Group: "command", Type: trigger.TypeString},
		{
			Key: machineFieldCmd, TitleKey: "flow.field.cmd", Group: "command", Type: trigger.TypeString,
			Resolve: func(tc *trigger.Context) (any, error) {
				return firstMachineCmd(machineRawText(tc)), nil
			},
		},
		{
			Key: machineFieldCmdNames, TitleKey: "flow.field.cmdNames", Group: "command", Type: trigger.TypeStringList,
			Resolve: func(tc *trigger.Context) (any, error) {
				return mcm.ExtractCommandNames(machineRawText(tc)), nil
			},
		},
		{
			Key: machineFieldUnsafe, TitleKey: "flow.field.unsafePattern", Group: "risk", Type: trigger.TypeBool,
			Resolve: func(tc *trigger.Context) (any, error) {
				return mcm.HasUnsafePattern(machineRawText(tc)), nil
			},
		},
		{
			Key: machineFieldBlacklisted, TitleKey: "flow.field.blacklisted", Group: "risk", Type: trigger.TypeBool,
			Resolve: func(tc *trigger.Context) (any, error) {
				return machineCmdDenied(tc.GoContext(), tc.CodePaths, machineRawText(tc))
			},
		},
	}
}

func machineTriggerChecks() []trigger.CheckDef {
	return []trigger.CheckDef{
		{
			Key: machineCheckBlacklisted, TitleKey: "flow.check.cmdBlacklisted", Summary: imsg.TriggerReasonCmdBlacklisted,
			DescriptionKey: "flow.checkDesc.cmdBlacklisted",
			BizTypes:       []string{MachineRunCmdFlowBizType}, Default: flowentity.SeverityForbidden,
			Evaluate: func(ctx context.Context, tc *trigger.Context, params map[string]any) (bool, error) {
				return machineCmdDenied(ctx, tc.CodePaths, machineRawText(tc))
			},
		},
		{
			Key: machineCheckUnsafe, TitleKey: "flow.check.cmdUnsafePattern", Summary: imsg.TriggerReasonCmdUnsafe,
			DescriptionKey: "flow.checkDesc.cmdUnsafePattern",
			BizTypes:       []string{MachineRunCmdFlowBizType}, Default: flowentity.SeverityForbidden,
			Evaluate: func(ctx context.Context, tc *trigger.Context, params map[string]any) (bool, error) {
				return mcm.HasUnsafePattern(machineRawText(tc)), nil
			},
		},
	}
}

func machineTriggerPresets() []trigger.PolicyPreset {
	return []trigger.PolicyPreset{
		{Key: "strict", TitleKey: "flow.policy.presetStrict", CheckKeys: []string{machineCheckBlacklisted, machineCheckUnsafe}},
		{Key: "loose", TitleKey: "flow.policy.presetLoose", CheckKeys: []string{machineCheckBlacklisted}},
	}
}

func machineSimulateInputs() []trigger.SimulateInput {
	return []trigger.SimulateInput{
		// 目标机器用资源树选择：统一资源以 code 为对外标识，命令黑名单按所选机器的标签取配置
		{Key: "machineCode", TitleKey: "flow.simulate.machineCode", Type: trigger.TypeString, EditorKey: "machine-select", Required: true},
		{Key: machineFieldCmdText, TitleKey: "flow.simulate.cmdText", Type: trigger.TypeString, PlaceholderKey: "flow.simulate.machineCmdPlaceholder", Required: true, Multiline: true},
	}
}

// CheckMachineCmd 机器命令执行的统一前置校验，Web 终端、非交互命令执行与 AI Agent 三个入口共用。
//
// 收敛前三个入口各自实现：终端路径命中正则一律拒绝、API 与 AI 路径才看策略且策略从未参与判定，
// 同一台机器上同一条命令会得到不同结论。
//
// 两段式：授权策略（machine.command）回答「这条命令是否被管控命中」，触发策略回答「命中后怎么处置」。
// 命中而处置面未显式纳管时，按原黑名单语义直接拒绝——管理员在策略页配的 deny 不允许静默失效。
func CheckMachineCmd(ctx context.Context, codePaths []string, cmd string) (notice string, err error) {
	if strings.TrimSpace(cmd) == "" {
		return "", nil
	}

	// 判定文本必须是 shell 实际执行的那条命令：反斜杠续行会被 shell 拼成一条命令，
	// 不归一的话，拆行就能绕过按整串匹配的黑名单
	cmd = mcm.NormalizeLogicalCommand(cmd)

	procdefApp := flowapp.GetProcdefApp()
	// 先定位流程定义再针对它求值：需要知道「这台机器被哪个策略管着」来判断
	// 管控命中的处置是否已被管理员显式配置，而 CheckTrigger 定位后不回传流程定义
	procdef, err := procdefApp.GetProcdefByCodePath(ctx, codePaths...)
	if err != nil {
		// 定位失败即拒绝执行：不能把「查不到策略」当成「没有策略」放行
		return "", err
	}
	decision, err := procdefApp.CheckProcdefTrigger(ctx, procdef, &flowdto.TriggerRequest{
		BizType:   MachineRunCmdFlowBizType,
		CodePaths: codePaths,
		Raw:       map[string]string{machineFieldCmdText: cmd},
	})
	if err != nil {
		return "", err
	}
	// 机器命令没有审批通道：Approval 传 0，出现「需审批」结论按禁止执行拒绝，绝不静默放行
	if err := flowapp.NewBlockError(ctx, decision, flowapp.BlockSpeech{Forbidden: imsg.TerminalCmdDisable}, true); err != nil {
		return "", err
	}
	if err := rejectUngovernedCmdPolicy(ctx, procdef, codePaths, cmd); err != nil {
		return "", err
	}
	// 提醒不要求确认（确认了也无处可转），但命中文案要交回调用方写进终端，
	// 否则管理员配的「仅提醒」在机器侧只剩服务端日志一处出口
	return flowapp.WarnNotice(ctx, decision), nil
}

// withMachineCmdNotice 把「仅提醒」提示合并到非交互执行结果，终端、计划任务与执行任务共用同一语义。
func withMachineCmdNotice(notice, output string) string {
	if notice == "" {
		return output
	}
	if output == "" {
		return notice
	}
	return notice + "\n" + output
}

// rejectUngovernedCmdPolicy 兜住「策略命中但处置面未纳管」的场景。
//
// 触发策略负责的是命中之后按什么级别处置，不该决定要不要查管控规则：该检查项没被策略显式纳管时
// （未绑定流程定义，或绑了但没勾这条），仍按原黑名单语义直接拒绝。否则管理员在授权策略里
// 配的 machine.command deny 会在接入触发策略后静默失效 —— 这正是收敛前的老行为
// （终端命中正则即拒绝，与策略处置无关）。
//
// 反过来，一旦触发策略里配了这条（哪怕是「仅提醒」或「不处置」），就以管理员的显式选择为准，
// 基线不再越权，降级路径也因此在策略编辑器里可见可改
func rejectUngovernedCmdPolicy(ctx context.Context, procdef *flowentity.Procdef, codePaths []string, cmd string) error {
	var policy *flowentity.TriggerPolicy
	if procdef != nil {
		policy = procdef.TriggerPolicy
	}
	if policy.CheckConfigured(MachineRunCmdFlowBizType, machineCheckBlacklisted) {
		return nil
	}

	denied, err := machineCmdDenied(ctx, codePaths, cmd)
	if err != nil {
		// 判定失败不允许当成「未命中」放行
		return err
	}
	if denied {
		return errorx.NewBizI(ctx, imsg.TerminalCmdDisable)
	}
	return nil
}

// machineCmdDenied 命令是否被授权策略管控命中（machine.command 种类的 deny 裁决）。
//
// 判定对象：作用域 = 目标机器（编码取资源标签路径里的机器段，路径集为凭证挂载路径，
// 与作用域覆盖关系对齐：勾机器节点覆盖其下全部凭证，勾凭证覆盖单个账号），
// 对象名 = 归一化后的命令原文，动作 = exec。
//
// 资源树拒绝（scope-deny）不算「管控命中」：入口已经做过资源鉴权，这里只关心策略层的结论；
// 策略读不到/主体解析失败（indeterminate）算命中 —— 证明不了不管控，就不能放行。
//
// 无人值守上下文（计划任务、执行任务等，无登录账号）以全员主体参与策略裁决（无账号/团队/角色身份）：
// SubjectAll 的 deny 规则在后台任务里同样命中，账号/团队/角色规则不命中；
// 未命中策略时回落资源树（无账号时按系统任务语义放行，不视为管控命中）。
func machineCmdDenied(ctx context.Context, codePaths []string, cmd string) (bool, error) {
	if strings.TrimSpace(cmd) == "" {
		return false, nil
	}
	accessApp, err := machineAccessApp()
	if err != nil {
		// 引擎不可用时冒错而不是返回未命中：交给触发引擎按「无法判定」做 fail-closed 处置
		return false, err
	}
	verdict := accessApp.Decide(ctx, accessentity.Object{
		Scope:  machineCmdScope(codePaths),
		Kind:   AccessKindMachineCmd,
		Name:   cmd,
		Action: accessentity.ActionExec,
	})
	switch verdict.Reason {
	case accessentity.ReasonPolicyDeny, accessentity.ReasonDefaultDeny, accessentity.ReasonIndeterminate:
		return true, nil
	default:
		return false, nil
	}
}

// machineAccessApp 取授权引擎。
//
// 用 GetBeansByType 而不是 GetAccess：后者在未注册时会直接 panic，那会让整条命令请求 500；
// 这里返回错误，交给触发引擎按「无法判定」做 fail-closed 处置
func machineAccessApp() (accessapp.Access, error) {
	apps := ioc.GetBeansByType[accessapp.Access]()
	if len(apps) == 0 {
		return nil, errors.New("the access engine is unavailable")
	}
	return apps[0], nil
}

// machineCmdScope 构造命令判定的资源作用域。
//
// Ref 取机器编码（编码型策略精确命中单台机器），Paths 取资源标签路径
// （路径型策略按子树覆盖：机器节点覆盖其下全部凭证，凭证节点覆盖单个账号）；
// 试算入口传入的就是机器节点路径，两种形态都能对上。
func machineCmdScope(codePaths []string) accessentity.Scope {
	scope := accessentity.Scope{Type: consts.ResourceTypeMachine, Paths: codePaths}
	for _, path := range codePaths {
		if code := tagentity.CodePath(path).GetCode(tagentity.TagTypeMachine); code != "" {
			scope.Ref = code
			break
		}
	}
	return scope
}

// machineRawText 取本次求值的命令原文。
// 试算路径与真实执行路径都只保证 cmdText 存在，命令名等派生值一律由字段字典再算，避免两处口径分叉
func machineRawText(tc *trigger.Context) string {
	if text, ok := tc.RawValue(machineFieldCmdText); ok {
		return text
	}
	return ""
}

// firstMachineCmd 取命令串的首个命令名，多条命令以管道/分号等分隔时以首段为准
func firstMachineCmd(cmd string) string {
	names := mcm.ExtractCommandNames(cmd)
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

// machineCodePaths 按机器 code 取其标签路径，用于试算时按资源定位命令策略与流程定义。
//
// 试算按「整台机器」的口径：机器节点路径之外，把该节点下的后代路径（各凭证）一并纳入。
// 真实执行按具体凭证判定（命令策略可以只挂某个账号），只拿机器节点路径会让
// 「挂在凭证上的规则」在试算里恒不命中——试算说放行、执行被拦，比不给试算更糟。
func machineCodePaths(ctx context.Context, machineCode string) ([]string, error) {
	machine, err := GetMachineApp().GetLiveByCode(ctx, machineCode)
	if err != nil {
		return nil, err
	}

	tagTreeApp := ioc.Get[tagapp.TagTreeReader]()
	codePaths, err := tagTreeApp.ListTagPathByTypeAndCode(ctx, consts.ResourceTypeMachine, machine.Code)
	if err != nil {
		return nil, err
	}
	machinePaths := append([]string(nil), codePaths...)
	for _, machinePath := range machinePaths {
		if machinePath == "" {
			continue
		}
		var children []*tagentity.TagTree
		if err := tagTreeApp.ListByQuery(ctx, &tagentity.TagTreeQuery{CodePathPrefixes: collx.AsArray(machinePath)}, &children); err != nil {
			// 后代路径只是补充口径：查不到不阻断试算，机器节点路径本身仍然可用
			continue
		}
		for _, child := range children {
			if child.CodePath != "" && child.CodePath != machinePath {
				codePaths = append(codePaths, child.CodePath)
			}
		}
	}
	codePaths = collx.ArrayDeduplicate(codePaths)

	// 试算必须与真实执行、Web 终端、AI Agent 用同一道资源鉴权：
	// 试算会把这台机器的黑名单命中结果回显给调用方，漏掉这一步等于让无权限的人
	// 拿着一台别人的机器 code 去试探它被治理成什么样
	if loginAccount := contextx.GetLoginAccount(ctx); loginAccount != nil {
		if err := accessapp.GetAccess().CheckByPaths(ctx, loginAccount.Id, codePaths...); err != nil {
			return nil, err
		}
	} else if len(codePaths) == 0 {
		return nil, errorx.NewBizf("the target machine %s is not bound to any tag", machineCode)
	}

	return codePaths, nil
}

// simulateMachineTriggerInput 解析管理员粘贴的命令用于策略试算。
//
// 黑名单命中依赖具体机器的命令配置，因此试算必须指定机器 code：
// 不指定就猜一份规则集，会让「试算说会拦、实际没拦」的判定漂移重新出现
func simulateMachineTriggerInput(ctx context.Context, raw map[string]string) (*trigger.SimulatedFacts, error) {
	cmdText := strings.TrimSpace(raw[machineFieldCmdText])
	if cmdText == "" {
		return nil, errorx.NewBizf("a machine command is required to simulate the trigger policy")
	}
	// 与真实执行路径用同一套归一：试算与执行对同一条命令必须给出同一结论
	cmdText = mcm.NormalizeLogicalCommand(cmdText)
	machineCode := strings.TrimSpace(raw["machineCode"])
	if machineCode == "" {
		return nil, errorx.NewBizf("a target machine is required to simulate the machine command trigger policy")
	}

	codePaths, err := machineCodePaths(ctx, machineCode)
	if err != nil {
		return nil, err
	}

	// 这里只交回资源路径，不自己算黑名单：黑名单是带 Resolve 的派生字段，
	// 它只认上下文里的资源路径。在此再算一份写进 Raw 会变成第二个真源，
	// 而且派生字段优先于 Raw，写进去的值根本不会被读到（此前正是这样恒判「不命中」）
	return &trigger.SimulatedFacts{
		Raw:       map[string]string{machineFieldCmdText: cmdText},
		CodePaths: codePaths,
	}, nil
}
