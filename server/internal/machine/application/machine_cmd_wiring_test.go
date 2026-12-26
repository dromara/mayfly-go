package application

import (
	"regexp"
	"strings"
	"testing"
)

// goFunc 一个顶层函数（签名 + 正文）
type goFunc struct {
	name string
	body string
}

// funcNameRe 提取顶层函数的标识符（方法名或函数名）
var funcNameRe = regexp.MustCompile(`^func (?:\([^)]*\)\s*)?([A-Za-z0-9_]+)`)

// topLevelFuncs 把源码按顶层函数切开
func topLevelFuncs(source string) []goFunc {
	var funcs []goFunc
	var cur *goFunc
	var buf []string
	for _, line := range strings.Split(source, "\n") {
		if strings.HasPrefix(line, "func ") {
			if cur != nil {
				cur.body = strings.Join(buf, "\n")
				funcs = append(funcs, *cur)
			}
			name := ""
			if m := funcNameRe.FindStringSubmatch(line); m != nil {
				name = m[1]
			}
			cur = &goFunc{name: name}
			buf = []string{line}
			continue
		}
		if cur == nil {
			continue
		}
		buf = append(buf, line)
		if line == "}" {
			cur.body = strings.Join(buf, "\n")
			funcs = append(funcs, *cur)
			cur = nil
			buf = nil
		}
	}
	if cur != nil {
		cur.body = strings.Join(buf, "\n")
		funcs = append(funcs, *cur)
	}
	return funcs
}

// TestBuiltinCommandConstantsStayShared 内建命令文本必须单一真源：
// 前置 CheckMachineCmd 传入的文本与 Cli 实际执行文本不一致时，策略判定会按另一串内容漂移。
func TestBuiltinCommandConstantsStayShared(t *testing.T) {
	client := readSource(t, "../mcm/client.go")
	for _, want := range []string{"c.Run(UsersShell)", "c.Run(GroupsShell)"} {
		if !strings.Contains(client, want) {
			t.Fatalf("mcm/client.go 必须直接使用共享命令常量，缺少 %q", want)
		}
	}
	if strings.Contains(client, `c.Run("cat /etc/passwd")`) || strings.Contains(client, `c.Run("cat /etc/group")`) {
		t.Fatal("mcm/client.go 不得再用字面量执行内建只读命令（会与前置判定的常量漂移）")
	}

	api := readSource(t, "../api/machine.go")
	for _, want := range []string{"mcm.StatsShell", "mcm.UsersShell", "mcm.GroupsShell"} {
		if !strings.Contains(api, want) {
			t.Fatalf("../api/machine.go 前置判定必须传共享命令常量 %s", want)
		}
	}
	if !strings.Contains(readSource(t, "machine.go"), "mcm.StatsShell") {
		t.Fatal("后台状态采集前置判定必须传 mcm.StatsShell")
	}
}

// callsCheckedHelper 函数是否把命令执行委托给同文件内的判定助手：
// 助手自身含 CheckMachineCmd 前置校验（如 api 层 queryByShell 先判策略再执行回调）
func callsCheckedHelper(fn goFunc, funcs []goFunc) bool {
	for _, other := range funcs {
		if other.name == "" || other.name == fn.name {
			continue
		}
		if strings.Contains(fn.body, other.name+"(") && strings.Contains(other.body, "CheckMachineCmd(") {
			return true
		}
	}
	return false
}

// TestEveryRemoteCommandGoesThroughCheck 机器上的每一条远端命令都必须先过 CheckMachineCmd。
//
// 命令黑名单与触发策略都挂在 CheckMachineCmd 这一个入口上：
// 少挂一个调用点，那条通路就完全绕过治理，而编译与单测都不会红（只有真机才看得出来）。
// 新增任何命令执行入口（终端/API/批量/脚本/计划任务/执行任务/AI 工具/内建固定命令）都必须同样挂上，
// 故在此按源码守一次，避免接线在后续重构里被挪掉。
func TestEveryRemoteCommandGoesThroughCheck(t *testing.T) {
	files := []string{
		"machine.go",
		"machine_service.go",
		"machine_disk.go",
		"machine_file.go",
		"machine_exec_task.go",
		"machine_cronjob.go",
		"machine_batch_exec.go",
		"../api/machine.go",
		"../api/machine_script.go",
		"../../ai/tools/machinetool/command_exec.go",
	}
	// 远端命令执行调用（含内建固定命令：ps/du/stat/rm/cp/mv 与 mcm 封装的 cat/StatsShell）
	runCalls := []string{".RunWithTimeout(", ".RunWithContext(", ".Run(", ".GetAllStats(", ".GetUsers(", ".GetGroups("}
	// 豁免：执行函数本身不判定，但只能由同文件内已判定的调用方调用。
	// 豁免必须写明调用方，且下方会校验该调用方确实存在且带判定
	exemptions := map[string]map[string]string{
		"machine_exec_task.go": {
			// 判定在 executeTask 的重试循环内，每次执行前都判一次
			"runTaskCommand": "executeTask",
		},
	}

	for _, file := range files {
		source := readSource(t, file)
		funcs := topLevelFuncs(source)
		for _, fn := range funcs {
			hasRun := false
			for _, call := range runCalls {
				if strings.Contains(fn.body, call) {
					hasRun = true
					break
				}
			}
			if !hasRun {
				continue
			}
			if strings.Contains(fn.body, "CheckMachineCmd(") {
				continue
			}
			// 委托形态：命令交给同文件内「先 CheckMachineCmd 再执行」的助手（如 queryByShell）
			if callsCheckedHelper(fn, funcs) {
				continue
			}
			caller, ok := exemptions[file][fn.name]
			if !ok {
				t.Errorf("%s 的函数 %s 执行了远端命令却没有走 CheckMachineCmd 前置校验，命令黑名单与触发策略会被绕过:\n%s",
					file, fn.name, fn.body)
				continue
			}
			// 豁免必须可验证：被豁免的函数只能由同文件内已判定的调用方调用
			verified := false
			for _, other := range funcs {
				if other.name == fn.name || !strings.Contains(other.body, "CheckMachineCmd(") {
					continue
				}
				if strings.Contains(other.body, caller+"(") {
					verified = true
					break
				}
			}
			if !verified {
				t.Errorf("%s 的函数 %s 依赖调用方 %s 的判定，但没找到既带判定又调用它的函数:\n%s",
					file, fn.name, caller, fn.body)
			}
		}
	}
}
