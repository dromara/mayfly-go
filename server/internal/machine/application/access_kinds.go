package application

import (
	accessentity "mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/pkg/consts"
)

// AccessKindMachineCmd 机器命令对象种类。
//
// 对象名 = 归一化后的命令原文（续行已拼接的 shell 实际执行文本），
// 策略模式 = 管理员配置的正则表达式：一条策略即一条命令管控规则，
// 「同一条命令在不同作用域下不同结论」由作用域覆盖关系表达，不再有第二个规则表。
const AccessKindMachineCmd = "machine.command"

// RegisterAccessKinds 注册机器模块的子资源种类（启动期一次）。
//
// 默认效果 defer：没有命中策略时交回资源树可达性判定，与终端入口的既有鉴权一致，
// 「升级即断供」不会发生；命令一旦命中 deny 策略，处置基线由 CheckMachineCmd
// 兜底为直接拒绝（详见 machine_trigger.go）。
//
// 不做名字归一化：命令原文在进入判定链前已由 NormalizeLogicalCommand 归一，
// 而模式侧是正则表达式，再对模式做任何裁剪都会改变正则语义。
func RegisterAccessKinds() {
	accessentity.EnsureKind(&accessentity.ObjectKind{
		Key:           AccessKindMachineCmd,
		Parent:        []int8{consts.ResourceTypeMachine},
		Actions:       []accessentity.Action{accessentity.ActionExec},
		DefaultEffect: accessentity.DefaultDefer,
		Matcher:       accessentity.MatchRegex,
		FilterMode:    accessentity.FilterNone,
		// 命令名的输入形态：单字段 regex 表达式录入 + 常用危险命令一键填入 + 真实命令试算。
		//
		// 命令名是开放集合（没有可枚举的「候选命令」清单），所以字段不声明候选源；但绝不能
		// 因此退化成与表名同一个裸输入框：正则未锚定时是部分匹配，用户写 `rm` 以为只拦 rm，
		// 实际会拦住一切含 rm 子串的命令（format/term 同会被拦），反过来写 `^rm$` 又漏了
		// `sudo rm`。这个歧义只能靠「拿真实命令试算一下」当场消除，不能靠一段提示文案让人记住。
		Pattern: accessentity.PatternSpec{
			Fields: []accessentity.PatternField{{Key: "regex"}},
			// 只有一种成立的匹配语义（正则）：隐藏「匹配方式」，避免用户把正则模式存成 glob 后静默不拦
			MatcherLocked: true,
			QuickAdd: []string{
				"rm", "mkfs", "shutdown", "reboot", "dd", "chmod 777", "kill -9",
			},
			Samples: []string{
				"rm -rf /data", "systemctl restart nginx", "cat /etc/hosts",
			},
			Codec:    machineCommandPatternCodec{},
			CodecKey: "machine.command",
		},
	})
}
