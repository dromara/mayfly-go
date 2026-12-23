package api

import (
	"fmt"
	"mayfly-go/internal/machine/api/vo"
	"mayfly-go/internal/machine/application"
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/guac"
	"mayfly-go/internal/machine/imsg"
	"mayfly-go/internal/machine/mcm"
	"mayfly-go/internal/pkg/event"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/anyx"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/ws"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/spf13/cast"
)

// safeShellArgRegexp 匹配安全的 shell 参数（仅允许字母、数字、横杠、下划线、点、斜杠、冒号、等号、星号、问号）
var safeShellArgRegexp = regexp.MustCompile(`^[a-zA-Z0-9_\-./:+*@?=]+$`)

type Machine struct {
	machineApp          application.Machine          `inject:"T"`
	machineAccess       application.MachineAccess    `inject:"T"`
	machineTermOpApp    application.MachineTermOp    `inject:"T"`
	machineBatchExecApp application.MachineBatchExec `inject:"T"`
	tagTreeApp          tagapp.TagTreeService        `inject:"T"`
}

func (m *Machine) ReqConfs() *req.Confs {
	saveMachineP := req.NewPermission("machine:update")

	reqs := [...]*req.Conf{
		req.NewGet("/simple", m.SimpleMachieInfo),

		req.NewGet(":machineCode/stats", m.MachineStats).RequiredPermissionCode("machine:terminal"),

		req.NewGet(":machineCode/process", m.GetProcess).RequiredPermissionCode("machine:terminal"),

		req.NewGet(":machineCode/users", m.GetUsers).RequiredPermissionCode("machine:terminal"),

		req.NewGet(":machineCode/groups", m.GetGroups).RequiredPermissionCode("machine:terminal"),

		req.NewDelete(":machineCode/process", m.KillProcess).Log(req.NewLogSaveI(imsg.LogMachineKillProcess)).RequiredPermissionCode("machine:killprocess"),

		// 获取机器终端回放记录列表,目前具有保存机器信息的权限标识才有权限查看终端回放
		req.NewGet(":machineCode/term-recs", m.MachineTermOpRecords).RequiredPermission(saveMachineP),

		// 终端操作
		req.NewGet("terminal/:ac", m.WsSSH).NoRes().RequiredPermissionCode("machine:terminal"),
		req.NewGet("rdp/:ac", m.WsGuacamole).NoRes().RequiredPermissionCode("machine:terminal"),

		// 非交互式命令执行（适合 agent/CLI 使用）
		req.NewPost(":machineCode/:ac/run-cmd", m.RunCmd).Log(req.NewLogSaveI(imsg.LogMachineTerminalOp)).RequiredPermissionCode("machine:terminal"),

		// 多机批量命令执行
		req.NewPost("batch-run-cmd", m.BatchRunCmd).Log(req.NewLogSaveI(imsg.LogMachineBatchRunCmd)).RequiredPermissionCode("machine:terminal"),
	}

	return req.NewConfs("machines", reqs[:]...)
}

func (m *Machine) SimpleMachieInfo(rc *req.Ctx) {
	machineCodesStr := rc.Query("codes")
	biz.NotEmpty(machineCodesStr, "codes cannot be empty")

	requestedCodes := collx.ArrayDeduplicate(strings.Split(machineCodesStr, ","))
	accessibleCodes := m.tagTreeApp.GetAccountResourceCodes(rc.GetLoginAccount().Id, "", tagentity.TagTypeMachine)
	allowed := make(map[string]struct{}, len(accessibleCodes))
	for _, code := range accessibleCodes {
		allowed[code] = struct{}{}
	}
	codes := make([]string, 0, len(requestedCodes))
	for _, code := range requestedCodes {
		if _, ok := allowed[code]; ok {
			codes = append(codes, code)
		}
	}
	if len(codes) == 0 {
		rc.ResData = []vo.SimpleMachineVO{}
		return
	}

	machines, err := m.machineApp.ListByCode(rc.MetaCtx, codes)
	biz.ErrIsNil(err)
	vos := make([]vo.SimpleMachineVO, 0, len(machines))
	for _, me := range machines {
		vos = append(vos, vo.SimpleMachineVO{
			Code:    me.Code,
			Name:    me.Name,
			Host:    me.Host,
			Port:    me.Port,
			Variant: me.Variant,
			Remark:  me.Remark,
		})
	}
	rc.ResData = vos
}

func (m *Machine) MachineStats(rc *req.Ctx) {
	machineCode := GetMachineCode(rc)
	biz.ErrIsNil(m.machineAccess.CheckDefaultByCode(rc.MetaCtx, machineCode))
	cli, err := m.machineApp.GetCliByCode(rc.MetaCtx, machineCode)
	biz.ErrIsNilAppendErr(err, "connection error: %s")

	if _, cmdErr := application.CheckMachineCmd(rc.MetaCtx, cli.Info.CodePath, mcm.StatsShell); cmdErr != nil {
		biz.ErrIsNilAppendErr(cmdErr, "%s")
		return
	}
	stats, err := cli.GetAllStats()
	// 采集失败不能回一个全 0 的空壳：前端会把「没采到」当成「指标真是 0」画出来
	biz.ErrIsNilAppendErr(err, "get machine stats error: %s")

	rc.ResData = stats
}

// 获取进程列表信息
func (m *Machine) GetProcess(rc *req.Ctx) {
	cmd := "ps -aux "
	sortType := rc.Query("sortType")
	if sortType == "2" {
		cmd += "--sort -pmem "
	} else {
		cmd += "--sort -pcpu "
	}

	pname := rc.Query("name")
	if pname != "" {
		// 校验进程名安全性，防止命令注入
		if !safeShellArgRegexp.MatchString(pname) {
			biz.IsTrue(false, "invalid process name")
			return
		}
		cmd += fmt.Sprintf("| grep %s ", pname)
	}

	count := rc.QueryIntDefault("count", 10)
	cmd += "| head -n " + fmt.Sprintf("%d", count)

	machineCode := GetMachineCode(rc)
	biz.ErrIsNil(m.machineAccess.CheckDefaultByCode(rc.MetaCtx, machineCode))
	cli, err := m.machineApp.GetCliByCode(rc.MetaCtx, machineCode)
	biz.ErrIsNilAppendErr(err, "connection error: %s")

	if _, cmdErr := application.CheckMachineCmd(rc.MetaCtx, cli.Info.CodePath, cmd); cmdErr != nil {
		biz.ErrIsNilAppendErr(cmdErr, "%s")
		return
	}
	res, err := cli.Run(cmd)
	biz.ErrIsNil(err)
	rc.ResData = res
}

// 终止进程
func (m *Machine) KillProcess(rc *req.Ctx) {
	pid := rc.Query("pid")
	biz.NotEmpty(pid, "pid cannot be empty")
	// 校验 pid 为纯数字，防止命令注入
	pidNum, pidErr := strconv.Atoi(pid)
	biz.IsTrue(pidErr == nil && pidNum > 0, "invalid pid")

	machineCode := GetMachineCode(rc)
	biz.ErrIsNil(m.machineAccess.CheckDefaultByCode(rc.MetaCtx, machineCode))
	cli, err := m.machineApp.GetCliByCode(rc.MetaCtx, machineCode)
	biz.ErrIsNilAppendErr(err, "connection error: %s")

	cmd := fmt.Sprintf("sudo kill -9 %d", pidNum)
	if _, err := application.CheckMachineCmd(rc.MetaCtx, cli.Info.CodePath, cmd); err != nil {
		biz.ErrIsNilAppendErr(err, "%s")
	}
	res, err := cli.RunWithTimeout(10*time.Second, cmd)
	biz.ErrIsNil(err, "kill fail: %s", res)
}

func (m *Machine) GetUsers(rc *req.Ctx) {
	machineCode := GetMachineCode(rc)
	biz.ErrIsNil(m.machineAccess.CheckDefaultByCode(rc.MetaCtx, machineCode))
	cli, err := m.machineApp.GetCliByCode(rc.MetaCtx, machineCode)
	biz.ErrIsNilAppendErr(err, "connection error: %s")

	if _, cmdErr := application.CheckMachineCmd(rc.MetaCtx, cli.Info.CodePath, mcm.UsersShell); cmdErr != nil {
		biz.ErrIsNilAppendErr(cmdErr, "%s")
		return
	}
	res, err := cli.GetUsers()
	biz.ErrIsNil(err)
	rc.ResData = res
}

func (m *Machine) GetGroups(rc *req.Ctx) {
	machineCode := GetMachineCode(rc)
	biz.ErrIsNil(m.machineAccess.CheckDefaultByCode(rc.MetaCtx, machineCode))
	cli, err := m.machineApp.GetCliByCode(rc.MetaCtx, machineCode)
	biz.ErrIsNilAppendErr(err, "connection error: %s")

	if _, cmdErr := application.CheckMachineCmd(rc.MetaCtx, cli.Info.CodePath, mcm.GroupsShell); cmdErr != nil {
		biz.ErrIsNilAppendErr(cmdErr, "%s")
		return
	}
	res, err := cli.GetGroups()
	biz.ErrIsNil(err)
	rc.ResData = res
}

func (m *Machine) WsSSH(rc *req.Ctx) {
	wsConn, err := ws.Upgrader.Upgrade(rc.GetWriter(), rc.GetRequest(), nil)
	defer func() {
		if wsConn != nil {
			if err := recover(); err != nil {
				wsConn.WriteMessage(websocket.TextMessage, []byte(anyx.ToString(err)))
			}
			wsConn.Close()
		}
	}()
	biz.ErrIsNilAppendErr(err, "Upgrade websocket fail: %s")
	wsConn.WriteMessage(websocket.TextMessage, []byte("Connecting to host..."))

	// 权限校验
	rc = rc.WithRequiredPermission(req.NewPermission("machine:terminal"))
	err = req.PermissionHandler(rc)
	biz.ErrIsNil(err, mcm.GetErrorContentRn("You do not have permission to operate the machine terminal, please log in again and try again ~"))

	biz.ErrIsNilAppendErr(m.machineAccess.CheckByAc(rc.MetaCtx, GetMachineAc(rc)), mcm.GetErrorContentRn("%s"))
	cli, err := m.machineApp.NewCli(rc.MetaCtx, GetMachineAc(rc))
	biz.ErrIsNilAppendErr(err, mcm.GetErrorContentRn("connection error: %s"))
	defer cli.Close()

	event.PublishResourceOp(rc.MetaCtx, cli.Info.CodePath)

	cols := rc.QueryIntDefault("cols", 80)
	rows := rc.QueryIntDefault("rows", 32)

	// 记录系统操作日志
	rc.WithLog(req.NewLogSaveI(imsg.LogMachineTerminalOp))
	rc.ReqParam = cli.Info

	err = m.machineTermOpApp.TermConn(rc.MetaCtx, cli, wsConn, rows, cols, rc.Query("charset"))
	biz.ErrIsNilAppendErr(err, mcm.GetErrorContentRn("connect fail: %s"))
}

func (m *Machine) MachineTermOpRecords(rc *req.Ctx) {
	machineCode := GetMachineCode(rc)
	biz.ErrIsNil(m.machineAccess.CheckByCode(rc.MetaCtx, machineCode))
	res, err := m.machineTermOpApp.GetPageList(&entity.MachineTermOp{MachineCode: machineCode}, rc.GetPageParam())
	biz.ErrIsNil(err)
	rc.ResData = res
}

const (
	SocketTimeout            = 15 * time.Second
	MaxGuacMessage           = 8192
	websocketReadBufferSize  = MaxGuacMessage
	websocketWriteBufferSize = MaxGuacMessage * 2
)

var (
	sessions = guac.NewMemorySessionStore()
)

func (m *Machine) WsGuacamole(rc *req.Ctx) {
	upgrader := websocket.Upgrader{
		ReadBufferSize:  websocketReadBufferSize,
		WriteBufferSize: websocketWriteBufferSize,
		CheckOrigin: func(r *http.Request) bool {
			return true
		},
	}

	reqWriter := rc.GetWriter()
	request := rc.GetRequest()

	wsConn, err := upgrader.Upgrade(reqWriter, request, nil)
	biz.ErrIsNil(err)
	defer func() {
		if cerr := wsConn.Close(); cerr != nil {
			logx.Warnf("Error closing websocket: %v", cerr)
		}
	}()

	rc = rc.WithRequiredPermission(req.NewPermission("machine:terminal"))
	err = req.PermissionHandler(rc)
	biz.ErrIsNil(err, mcm.GetErrorContentRn("You do not have permission to operate the machine terminal, please log in again and try again ~"))

	ac := GetMachineAc(rc)

	mi, err := m.machineApp.ToMachineInfoByAc(rc.MetaCtx, ac)
	if err != nil {
		logx.Warnf("guacamole prepare machine info failed, ac=%s: %v", ac, err)
		return
	}
	biz.ErrIsNil(m.machineAccess.CheckByAc(rc.MetaCtx, ac))

	err = mi.IfUseSshTunnelChangeIpPort(rc.MetaCtx, true)
	if err != nil {
		logx.Warnf("guacamole open ssh tunnel failed, ac=%s: %v", ac, err)
		return
	}

	params := make(map[string]string)
	params["hostname"] = mi.Ip
	params["port"] = strconv.Itoa(mi.Port)
	params["username"] = mi.Username
	params["password"] = mi.Password
	params["ignore-cert"] = "true"

	if mi.Variant == entity.MachineVariantRdp {
		params["scheme"] = "rdp"
	} else if mi.Variant == entity.MachineVariantVnc {
		params["scheme"] = "vnc"
	}

	if mi.EnableRecorder {
		// 操作记录 查看文档：https://guacamole.apache.org/doc/gug/configuring-guacamole.html#graphical-recording
		params["recording-path"] = fmt.Sprintf("/rdp-rec/%s", ac)
		params["create-recording-path"] = "true"
		params["recording-include-keys"] = "true"
	}

	if rc.Query("force") != "" {
		// 判断是否强制连接，是的话，查询是否有正在连接的会话，有的话强制关闭
		if cast.ToBool(rc.Query("force")) {
			tn := sessions.Get(ac)
			if tn != nil {
				_ = tn.Close()
			}
		}
	}

	tunnel, err := guac.DoConnect(request.URL.Query(), params, rc.GetLoginAccount().Username)
	if err != nil {
		return
	}
	defer func() {
		if err = tunnel.Close(); err != nil {
			logx.Warnf("Error closing tunnel: %v", err)
		}
	}()

	sessions.Add(ac, wsConn, request, tunnel)

	defer sessions.Delete(ac, wsConn, request, tunnel)

	writer := tunnel.AcquireWriter()
	reader := tunnel.AcquireReader()

	defer tunnel.ReleaseWriter()
	defer tunnel.ReleaseReader()

	gox.Go(func() {
		guac.WsToGuacd(wsConn, tunnel, writer)
	})
	guac.GuacdToWs(wsConn, tunnel, reader)

	//OnConnect
	//OnDisconnect
}

// GetMachineCode 取路径参数中的机器资源 code
func GetMachineCode(rc *req.Ctx) string {
	machineCode := rc.PathParam("machineCode")
	biz.IsTrue(machineCode != "", "machineCode error")
	return machineCode
}

func GetMachineAc(rc *req.Ctx) string {
	ac := rc.PathParam("ac")
	biz.IsTrue(ac != "", "authCertName error")
	return ac
}

// RunCmd 非交互式命令执行（适合 agent/CLI 使用）
func (m *Machine) RunCmd(rc *req.Ctx) {
	type RunCmdForm struct {
		Cmd string `json:"cmd" binding:"required"`
	}
	form := rc.BindJson[RunCmdForm]()

	ac := GetMachineAc(rc)
	biz.ErrIsNilAppendErr(m.machineAccess.CheckByAc(rc.MetaCtx, ac), "%s")
	cli, err := m.machineApp.GetCliByAc(rc.MetaCtx, ac)
	biz.ErrIsNilAppendErr(err, "connection error: %s")
	biz.IsTrue(rc.PathParam("machineCode") == cli.Info.Code, "the authorization credential does not belong to the target machine")

	// 命令安全策略：与 Web 终端、AI Agent 共用同一个前置校验入口（流程定义触发策略）
	warnNotice, cmdErr := application.CheckMachineCmd(rc.MetaCtx, cli.Info.CodePath, form.Cmd)
	biz.ErrIsNil(cmdErr)

	rc.ReqParam = collx.Kvs("machine", cli.Info, "cmd", form.Cmd)

	res, err := cli.RunWithTimeout(30*time.Second, form.Cmd)
	if res == "" && err != nil {
		biz.ErrIsNilAppendErr(err, "execute failed: %s")
	}

	// 返回结果包含输出和可能的错误信息
	result := map[string]interface{}{
		"output": res,
	}
	// 「仅提醒」命中不是失败，不能混进 output 影响脚本解析，单独立一个字段给调用方展示
	if warnNotice != "" {
		result["policyNotice"] = warnNotice
	}
	if err != nil {
		result["error"] = err.Error()
	}
	rc.ResData = result
}

// BatchRunCmd 多机批量命令执行：单台失败/超时不影响他台，逐台结果聚合返回
func (m *Machine) BatchRunCmd(rc *req.Ctx) {
	type BatchRunCmdForm struct {
		MachineCodes []string `json:"machineCodes" binding:"required"`
		Cmd          string   `json:"cmd" binding:"required"`
	}
	form := rc.BindJson[BatchRunCmdForm]()

	rc.ReqParam = collx.Kvs("machineCodes", form.MachineCodes, "cmd", form.Cmd)

	res, err := m.machineBatchExecApp.RunBatchCmd(rc.MetaCtx, form.MachineCodes, form.Cmd)
	biz.ErrIsNil(err)
	rc.ResData = res
}
