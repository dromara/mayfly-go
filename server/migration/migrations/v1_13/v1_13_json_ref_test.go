package v1_13

import (
	"encoding/json"
	"strings"
	"testing"

	"mayfly-go/migration/migrations/migrationx"
	"mayfly-go/migration/migrations/migtest"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupJSONRefLegacy(t *testing.T) *gorm.DB {
	t.Helper()
	db := setupLegacyDB(t)
	seedLegacyFixtures(t, db)
	// 大写编码旧机器：验证 JSON 引用改写与后续小写化
	require.NoError(t, db.Create(&migrationx.LegacyMachine{
		Model: baseModel(3, 0), Code: "MixCaseM", Name: "upper", Protocol: 1, Ip: "10.0.0.9", Port: 22, Status: 1,
	}).Error)
	return db
}

func rawJSONField(t *testing.T, db *gorm.DB, query string, args ...any) string {
	t.Helper()
	var out string
	require.NoError(t, db.Raw(query, args...).Scan(&out).Error)
	return out
}

func parseJSONMap(t *testing.T, raw string) map[string]any {
	t.Helper()
	m, err := decodeJSONUseNumber(raw)
	require.NoError(t, err, raw)
	require.NotNil(t, m, raw)
	return m
}

// seedRealisticJSONRefRows 构造贴近真实历史数据的 JSON 引用夹具（稳定键 resourceType、旧芯片 id+code+authCertName、
// 按 biz_type 区分的流程表单、TurnItem content、pending/终态提案、在途/终态 Run）。
func seedRealisticJSONRefRows(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Exec(`CREATE TABLE t_aiops_trigger (id INTEGER PRIMARY KEY, match_cond TEXT, extra TEXT)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_aiops_trigger (id, match_cond, extra) VALUES
(1, '{"resourceType":"machine","resourceIds":[3],"severities":["P0"],"keep":"x"}', '{"instructionSegments":[{"type":"resource","text":"upper","extra":{"resourceType":"machine","id":"3","code":"MixCaseM","ip":"10.0.0.9","port":"22","authCertName":"CertA","username":"root"}}]}'),
(2, '{"resourceType":"machine","resourceIds":[],"keep":"empty"}', NULL)`).Error)

	require.NoError(t, db.Exec(`CREATE TABLE t_aiops_task (id INTEGER PRIMARY KEY, extra TEXT)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_aiops_task (id, extra) VALUES (1, '{"instructionSegments":[{"type":"skill","text":"guide","extra":{"skillCode":"S1"}},{"type":"resource","text":"b","extra":{"resourceType":"db","id":"2","code":"DB_B","db":"mydb","authCertName":"DB_Cert","username":"u"}}],"keep":"k"}')`).Error)

	require.NoError(t, db.Exec(`CREATE TABLE t_flow_procinst (id INTEGER PRIMARY KEY, biz_type TEXT, status INTEGER, biz_form TEXT)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_flow_procinst (id, biz_type, status, biz_form) VALUES
(1, 'redis_run_cmd_flow', 1, '{"id":1,"db":0,"cmd":"GET k"}'),
(2, 'db_sql_exec_flow', 2, '{"dbId":2,"dbName":"mydb","sql":"insert into t values(1)","atomic":true,"other":"keep"}'),
(3, 'db_export_flow', -11, '{"dbId":1,"dbName":"a","tables":["t"],"dumpType":"1","reason":"r"}'),
(4, 'custom_flow', 1, '{"id":999,"keep":"custom"}')`).Error)

	require.NoError(t, db.Exec(`CREATE TABLE t_ai_turn_item (id INTEGER PRIMARY KEY, item_type TEXT, payload TEXT)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_ai_turn_item (id, item_type, payload) VALUES
(1, 'message', '{"role":"user","content":[{"type":"input_text","text":"hi"},{"type":"resource","text":"upper","extra":{"resourceType":"machine","id":"3","code":"MixCaseM","ip":"10.0.0.9","port":"22","authCertName":"CertA","username":"root"}}]}'),
(2, 'tool_call', '{"tool_name":"MachineCommandExec","arguments":"{\"machineId\":3,\"authCertName\":\"CertA\",\"command\":\"true\",\"remark\":\"r\"}","status":"success"}')`).Error)

	require.NoError(t, db.Exec(`CREATE TABLE t_aiops_proposal (id INTEGER PRIMARY KEY, status TEXT, action TEXT, params TEXT)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_aiops_proposal (id, status, action, params) VALUES
(1, 'pending', 'MachineCommandExec', '{"authCertName":"CertA","command":"true","remark":"r"}'),
(2, 'pending', 'ExecSql', '{"dbId":2,"dbName":"mydb","sql":"select 1","remark":"r"}'),
(3, 'executed', 'ExecSql', '{"dbId":999,"dbName":"x","sql":"old","remark":"r"}'),
(4, 'rejected', 'MachineCommandExec', '{"authCertName":"CertA","authCertCode":"other","command":"true","remark":"r"}')`).Error)

	require.NoError(t, db.Exec(`CREATE TABLE t_aiops_run (id INTEGER PRIMARY KEY, status TEXT, instruction TEXT, input TEXT, extra TEXT)`).Error)
	instruction := "检查资源\n[引用资源] 机器: upper (id=3, code=MixCaseM, ip=10.0.0.9, port=22, authCertName=CertA, username=root)\n[引用资源] 数据库: b (id=2, code=DB_B, db=mydb, authCertName=DB_Cert, username=u)\n"
	input := "触发事件(JSON):\n" + `{"source":"alert","sourceRef":"1","resourceType":"machine","resourceId":3,"resourceName":"upper","severity":"P0","metric":"cpu","value":90,"occurredAt":1700000000,"payload":{}}` + "\n\n请针对上述事件所指资源做只读根因诊断。"
	extra := `{"approvedActions":{"MachineCommandExec":"{\"authCertName\":\"CertA\",\"command\":\"true\",\"remark\":\"r\"}"}}`
	require.NoError(t, db.Exec(`INSERT INTO t_aiops_run (id, status, instruction, input, extra) VALUES (1, 'queued', ?, ?, ?)`, instruction, input, extra).Error)
	// 终态历史 Run 必须原样保留（仅展示）
	require.NoError(t, db.Exec(`INSERT INTO t_aiops_run (id, status, instruction, input, extra) VALUES (2, 'succeeded', ?, ?, ?)`,
		"[引用资源] 机器: old (id=3, code=MixCaseM, ip=10.0.0.9, port=22, authCertName=CertA)",
		"触发事件(JSON):\n"+`{"resourceType":"machine","resourceId":3}`+"\n\nhist",
		`{"approvedActions":{"MachineCommandExec":"{\"authCertName\":\"CertA\",\"command\":\"true\",\"remark\":\"r\"}"}}`).Error)
}

// TestJSONRefMigrationRealLegacyShapes 全链升级真实历史形态：字符串 resourceType、旧芯片 id+code+authCertName、
// 按 biz_type 路由流程表单、TurnItem content、pending/终态提案、在途/终态 Run 全部按契约改写且保持大小写规范。
func TestJSONRefMigrationRealLegacyShapes(t *testing.T) {
	db := setupJSONRefLegacy(t)
	seedRealisticJSONRefRows(t, db)

	// 记录终态 Run 原始值用于断言未被改写
	terminalInstruction := rawJSONField(t, db, "SELECT instruction FROM t_aiops_run WHERE id = 2")
	terminalInput := rawJSONField(t, db, "SELECT input FROM t_aiops_run WHERE id = 2")
	terminalExtra := rawJSONField(t, db, "SELECT extra FROM t_aiops_run WHERE id = 2")

	require.NoError(t, migtest.NewChainMigrator(db, Migrations()).Migrate())

	// trigger 1 match_cond：字符串类型 + resourceIds → resourceCodes（小写），保留未知键
	cond := parseJSONMap(t, rawJSONField(t, db, "SELECT match_cond FROM t_aiops_trigger WHERE id = 1"))
	require.Equal(t, "machine", cond["resourceType"])
	codes, ok := cond["resourceCodes"].([]any)
	require.True(t, ok)
	require.Len(t, codes, 1)
	require.Equal(t, "mixcasem", codes[0])
	_, hasIDs := cond["resourceIds"]
	require.False(t, hasIDs)
	require.Equal(t, "x", cond["keep"])
	require.NotNil(t, cond["severities"])

	// trigger 1 内联指令段：code 小写、id 删除、authCertName → authCertCode
	triggerExtra := parseJSONMap(t, rawJSONField(t, db, "SELECT extra FROM t_aiops_trigger WHERE id = 1"))
	segs := triggerExtra["instructionSegments"].([]any)
	segExtra := segs[0].(map[string]any)["extra"].(map[string]any)
	require.Equal(t, "machine", segExtra["resourceType"])
	require.Equal(t, "mixcasem", segExtra["code"])
	require.Equal(t, "certa", segExtra["authCertCode"])
	_, hasSegmentID := segExtra["id"]
	require.False(t, hasSegmentID)
	_, hasAuthName := segExtra["authCertName"]
	require.False(t, hasAuthName)
	require.Equal(t, "root", segExtra["username"])

	// trigger 2 空 resourceIds 清理旧键且不产生空 resourceCodes
	emptyCond := parseJSONMap(t, rawJSONField(t, db, "SELECT match_cond FROM t_aiops_trigger WHERE id = 2"))
	_, hasLegacyIDs := emptyCond["resourceIds"]
	require.False(t, hasLegacyIDs)
	_, hasCodes := emptyCond["resourceCodes"]
	require.False(t, hasCodes)
	require.Equal(t, "empty", emptyCond["keep"])

	// task extra：skill 段不动、resource 段 id → code、authCertName → authCertCode
	taskExtra := parseJSONMap(t, rawJSONField(t, db, "SELECT extra FROM t_aiops_task WHERE id = 1"))
	taskSegs := taskExtra["instructionSegments"].([]any)
	skillExtra := taskSegs[0].(map[string]any)["extra"].(map[string]any)
	require.Equal(t, "S1", skillExtra["skillCode"])
	taskResExtra := taskSegs[1].(map[string]any)["extra"].(map[string]any)
	require.Equal(t, "db", taskResExtra["resourceType"])
	require.Equal(t, "db_b", taskResExtra["code"])
	require.Equal(t, "db_cert", taskResExtra["authCertCode"])
	require.Equal(t, "mydb", taskResExtra["db"])
	_, hasTaskID := taskResExtra["id"]
	require.False(t, hasTaskID)

	// flow：按 biz_type 路由改写；自定义流程同名字段不得被误改
	flow1 := parseJSONMap(t, rawJSONField(t, db, "SELECT biz_form FROM t_flow_procinst WHERE id = 1"))
	require.Equal(t, "r1", flow1["code"])
	_, hasFlow1ID := flow1["id"]
	require.False(t, hasFlow1ID)
	flow2 := parseJSONMap(t, rawJSONField(t, db, "SELECT biz_form FROM t_flow_procinst WHERE id = 2"))
	require.Equal(t, "db_b", flow2["dbCode"])
	require.Equal(t, "keep", flow2["other"])
	_, hasDBID := flow2["dbId"]
	require.False(t, hasDBID)
	flow3 := parseJSONMap(t, rawJSONField(t, db, "SELECT biz_form FROM t_flow_procinst WHERE id = 3"))
	require.Equal(t, "db_a", flow3["dbCode"])
	_, hasExportDBID := flow3["dbId"]
	require.False(t, hasExportDBID)
	require.Equal(t, `{"id":999,"keep":"custom"}`, rawJSONField(t, db, "SELECT biz_form FROM t_flow_procinst WHERE id = 4"))

	// TurnItem message payload 真实 content 字段：保留 id、补写/小写 code、rename 凭证键
	turn1 := parseJSONMap(t, rawJSONField(t, db, "SELECT payload FROM t_ai_turn_item WHERE id = 1"))
	content := turn1["content"].([]any)
	turnExtra := content[1].(map[string]any)["extra"].(map[string]any)
	require.Equal(t, "mixcasem", turnExtra["code"])
	require.Equal(t, "3", turnExtra["id"])
	require.Equal(t, "certa", turnExtra["authCertCode"])
	_, hasTurnAuthName := turnExtra["authCertName"]
	require.False(t, hasTurnAuthName)

	// TurnItem tool_call arguments：保留原 machineId/authCertName 并补写 code
	turn2 := parseJSONMap(t, rawJSONField(t, db, "SELECT payload FROM t_ai_turn_item WHERE id = 2"))
	argsRaw, ok := turn2["arguments"].(string)
	require.True(t, ok)
	args := parseJSONMap(t, argsRaw)
	require.Contains(t, args, "machineId")
	require.Equal(t, "mixcasem", args["machineCode"])
	require.Equal(t, "CertA", args["authCertName"])
	require.Equal(t, "certa", args["authCertCode"])
	require.Equal(t, "true", args["command"])

	// 提案：pending 改写新键；终态 resolvable 正常改写；终态无法解析/冲突保留原值不阻断
	prop1 := parseJSONMap(t, rawJSONField(t, db, "SELECT params FROM t_aiops_proposal WHERE id = 1"))
	require.Equal(t, "certa", prop1["authCertCode"])
	_, hasPropAuthName := prop1["authCertName"]
	require.False(t, hasPropAuthName)
	require.Equal(t, "true", prop1["command"])
	prop2 := parseJSONMap(t, rawJSONField(t, db, "SELECT params FROM t_aiops_proposal WHERE id = 2"))
	require.Equal(t, "db_b", prop2["dbCode"])
	_, hasPropDBID := prop2["dbId"]
	require.False(t, hasPropDBID)
	require.Equal(t, "mydb", prop2["dbName"])
	require.Contains(t, rawJSONField(t, db, "SELECT params FROM t_aiops_proposal WHERE id = 3"), `"dbId":999`)
	require.NotContains(t, rawJSONField(t, db, "SELECT params FROM t_aiops_proposal WHERE id = 3"), `"dbCode"`)
	prop4Raw := rawJSONField(t, db, "SELECT params FROM t_aiops_proposal WHERE id = 4")
	require.Contains(t, prop4Raw, `"authCertName":"CertA"`)
	require.Contains(t, prop4Raw, `"authCertCode":"other"`)

	// 在途 Run：instruction 去掉 id、code 小写、authCertName → authCertCode；input resourceId → resourceCode；extra 批准参数改写
	wantInstruction := "检查资源\n" +
		"[引用资源] 机器: upper (code=mixcasem, ip=10.0.0.9, port=22, authCertCode=certa, username=root)\n" +
		"[引用资源] 数据库: b (code=db_b, db=mydb, authCertCode=db_cert, username=u)\n"
	require.Equal(t, wantInstruction, rawJSONField(t, db, "SELECT instruction FROM t_aiops_run WHERE id = 1"))
	runInputRaw := rawJSONField(t, db, "SELECT input FROM t_aiops_run WHERE id = 1")
	require.True(t, strings.HasPrefix(runInputRaw, "触发事件(JSON):\n"))
	eventRaw := strings.TrimPrefix(runInputRaw, "触发事件(JSON):\n")
	eventRaw = strings.SplitN(eventRaw, "\n\n", 2)[0]
	event := parseJSONMap(t, eventRaw)
	require.Equal(t, "mixcasem", event["resourceCode"])
	_, hasEventID := event["resourceId"]
	require.False(t, hasEventID)
	require.Equal(t, "alert", event["source"])
	require.True(t, strings.Contains(runInputRaw, "只读根因诊断"))
	runExtraRaw := rawJSONField(t, db, "SELECT extra FROM t_aiops_run WHERE id = 1")
	runExtra := parseJSONMap(t, runExtraRaw)
	approved := runExtra["approvedActions"].(map[string]any)
	approvedParams := parseJSONMap(t, approved["MachineCommandExec"].(string))
	require.Equal(t, "certa", approvedParams["authCertCode"])
	_, hasApprovedAuthName := approvedParams["authCertName"]
	require.False(t, hasApprovedAuthName)
	require.Equal(t, "true", approvedParams["command"])

	// 终态 Run 原样保留
	require.Equal(t, terminalInstruction, rawJSONField(t, db, "SELECT instruction FROM t_aiops_run WHERE id = 2"))
	require.Equal(t, terminalInput, rawJSONField(t, db, "SELECT input FROM t_aiops_run WHERE id = 2"))
	require.Equal(t, terminalExtra, rawJSONField(t, db, "SELECT extra FROM t_aiops_run WHERE id = 2"))

	// 步骤 21 再跑仍幂等
	require.NoError(t, migrateJSONRefCodeLowercase(db))
}

// TestJSONRefCodeLowercaseMigration 独立步骤 21：旧表已删除后，对历史已迁移但未小写/未清理旧键的 JSON 数据归一。
func TestJSONRefCodeLowercaseMigration(t *testing.T) {
	db := migtest.OpenSqlite(t)

	require.NoError(t, db.Exec(`CREATE TABLE t_aiops_trigger (id INTEGER PRIMARY KEY, match_cond TEXT, extra TEXT)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_aiops_trigger (id, match_cond, extra) VALUES
(1, '{"resourceType":1,"resourceCodes":["MixCaseM","K1"],"keep":"x"}', '{"instructionSegments":[{"type":"resource","text":"u","extra":{"resourceType":"machine","id":"3","code":"MixCaseM","authCertName":"CertA","ip":"10.0.0.9","port":"22","username":"root"}}]}'),
(2, '{"resourceType":"db_instance","resourceIds":[],"resourceCodes":["DB_A"]}', NULL)`).Error)

	require.NoError(t, db.Exec(`CREATE TABLE t_aiops_task (id INTEGER PRIMARY KEY, extra TEXT)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_aiops_task (id, extra) VALUES (1, '{"instructionSegments":[{"type":"skill","text":"g","extra":{"skillCode":"S1"}},{"type":"resource","text":"b","extra":{"resourceType":"db","id":"2","code":"DB_B","authCertName":"DB_Cert","db":"mydb","username":"u"}}]}')`).Error)

	require.NoError(t, db.Exec(`CREATE TABLE t_flow_procinst (id INTEGER PRIMARY KEY, biz_type TEXT, status INTEGER, biz_form TEXT)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_flow_procinst (id, biz_type, status, biz_form) VALUES
(1, 'redis_run_cmd_flow', 1, '{"code":"R1","id":1,"db":0,"cmd":"x"}'),
(2, 'db_sql_exec_flow', 1, '{"dbCode":"DB_B","dbId":2,"dbName":"mydb","sql":"s","atomic":false}'),
(3, 'redis_run_cmd_flow', 2, '{"id":777,"cmd":"historical"}')`).Error)

	require.NoError(t, db.Exec(`CREATE TABLE t_ai_turn_item (id INTEGER PRIMARY KEY, item_type TEXT, payload TEXT)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_ai_turn_item (id, item_type, payload) VALUES (1, 'message', '{"role":"user","content":[{"type":"resource","text":"upper","extra":{"resourceType":"machine","id":"3","code":"MixCaseM","authCertName":"CertA"}}]}')`).Error)

	require.NoError(t, db.Exec(`CREATE TABLE t_aiops_proposal (id INTEGER PRIMARY KEY, status TEXT, action TEXT, params TEXT)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_aiops_proposal (id, status, action, params) VALUES
(1, 'pending', 'MachineCommandExec', '{"machineCode":"MixCaseM","dbCode":"DB_B","authCertName":"CertA","command":"true","remark":"r"}'),
(2, 'executed', 'ExecSql', '{"dbCode":"DB_A","dbId":1,"dbName":"a","sql":"s","remark":"r"}')`).Error)

	require.NoError(t, db.Exec(`CREATE TABLE t_aiops_run (id INTEGER PRIMARY KEY, status TEXT, instruction TEXT, input TEXT, extra TEXT)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO t_aiops_run (id, status, instruction, input, extra) VALUES
(1, 'queued', ?, ?, ?),
(2, 'succeeded', ?, ?, ?)`,
		"[引用资源] 机器: upper (id=3, code=MixCaseM, ip=10.0.0.9, port=22, authCertName=CertA, username=root)",
		"触发事件(JSON):\n"+`{"route":"machine","resourceType":"machine","resourceCode":"MixCaseM"}`+"\n\nsuffix",
		`{"approvedActions":{"MachineCommandExec":"{\"authCertCode\":\"CertA\",\"command\":\"true\",\"remark\":\"r\"}"}}`,
		"[引用资源] 机器: old (id=3, code=MixCaseM, ip=10.0.0.9, port=22, authCertName=CertA)",
		"触发事件(JSON):\n"+`{"resourceType":"machine","resourceCode":"MixCaseM"}`+"\n\nhist",
		`{"approvedActions":{"MachineCommandExec":"{\"authCertCode\":\"CertA\",\"command\":\"true\",\"remark\":\"r\"}"}}`).Error)

	require.NoError(t, migrateJSONRefCodeLowercase(db))

	cond1 := parseJSONMap(t, rawJSONField(t, db, "SELECT match_cond FROM t_aiops_trigger WHERE id = 1"))
	require.Equal(t, "machine", cond1["resourceType"])
	require.Equal(t, []any{"mixcasem", "k1"}, cond1["resourceCodes"])
	cond2 := parseJSONMap(t, rawJSONField(t, db, "SELECT match_cond FROM t_aiops_trigger WHERE id = 2"))
	require.Equal(t, "db", cond2["resourceType"])
	_, hasLegacyIDs := cond2["resourceIds"]
	require.False(t, hasLegacyIDs)

	triggerExtra := parseJSONMap(t, rawJSONField(t, db, "SELECT extra FROM t_aiops_trigger WHERE id = 1"))
	triggerSegExtra := triggerExtra["instructionSegments"].([]any)[0].(map[string]any)["extra"].(map[string]any)
	require.Equal(t, "mixcasem", triggerSegExtra["code"])
	require.Equal(t, "certa", triggerSegExtra["authCertCode"])
	_, hasTriggerSegID := triggerSegExtra["id"]
	require.False(t, hasTriggerSegID)

	taskExtra := parseJSONMap(t, rawJSONField(t, db, "SELECT extra FROM t_aiops_task WHERE id = 1"))
	taskSegs := taskExtra["instructionSegments"].([]any)
	require.Equal(t, "S1", taskSegs[0].(map[string]any)["extra"].(map[string]any)["skillCode"])
	taskResExtra := taskSegs[1].(map[string]any)["extra"].(map[string]any)
	require.Equal(t, "db_b", taskResExtra["code"])
	require.Equal(t, "db_cert", taskResExtra["authCertCode"])
	require.Equal(t, "db", taskResExtra["resourceType"])
	_, hasTaskID := taskResExtra["id"]
	require.False(t, hasTaskID)

	flow1 := parseJSONMap(t, rawJSONField(t, db, "SELECT biz_form FROM t_flow_procinst WHERE id = 1"))
	require.Equal(t, "r1", flow1["code"])
	_, hasFlow1ID := flow1["id"]
	require.False(t, hasFlow1ID)
	flow2 := parseJSONMap(t, rawJSONField(t, db, "SELECT biz_form FROM t_flow_procinst WHERE id = 2"))
	require.Equal(t, "db_b", flow2["dbCode"])
	_, hasFlow2ID := flow2["dbId"]
	require.False(t, hasFlow2ID)
	require.Equal(t, `{"id":777,"cmd":"historical"}`, rawJSONField(t, db, "SELECT biz_form FROM t_flow_procinst WHERE id = 3"))

	turn := parseJSONMap(t, rawJSONField(t, db, "SELECT payload FROM t_ai_turn_item WHERE id = 1"))
	turnExtra := turn["content"].([]any)[0].(map[string]any)["extra"].(map[string]any)
	require.Equal(t, "mixcasem", turnExtra["code"])
	require.Equal(t, "3", turnExtra["id"])
	require.Equal(t, "certa", turnExtra["authCertCode"])
	_, hasTurnAuthName := turnExtra["authCertName"]
	require.False(t, hasTurnAuthName)

	prop1 := parseJSONMap(t, rawJSONField(t, db, "SELECT params FROM t_aiops_proposal WHERE id = 1"))
	require.Equal(t, "mixcasem", prop1["machineCode"])
	require.Equal(t, "db_b", prop1["dbCode"])
	require.Equal(t, "certa", prop1["authCertCode"])
	_, hasPropAuthName := prop1["authCertName"]
	require.False(t, hasPropAuthName)
	prop2 := parseJSONMap(t, rawJSONField(t, db, "SELECT params FROM t_aiops_proposal WHERE id = 2"))
	require.Equal(t, "db_a", prop2["dbCode"])
	require.Equal(t, json.Number("1"), prop2["dbId"])

	require.Equal(t, "[引用资源] 机器: upper (code=mixcasem, ip=10.0.0.9, port=22, authCertCode=certa, username=root)",
		rawJSONField(t, db, "SELECT instruction FROM t_aiops_run WHERE id = 1"))
	runInputRaw := rawJSONField(t, db, "SELECT input FROM t_aiops_run WHERE id = 1")
	eventRaw := strings.SplitN(strings.TrimPrefix(runInputRaw, "触发事件(JSON):\n"), "\n\n", 2)[0]
	event := parseJSONMap(t, eventRaw)
	require.Equal(t, "mixcasem", event["resourceCode"])
	runExtraRaw := rawJSONField(t, db, "SELECT extra FROM t_aiops_run WHERE id = 1")
	runExtra := parseJSONMap(t, runExtraRaw)
	approved := runExtra["approvedActions"].(map[string]any)
	approvedParams := parseJSONMap(t, approved["MachineCommandExec"].(string))
	require.Equal(t, "certa", approvedParams["authCertCode"])
	require.Equal(t, "[引用资源] 机器: old (id=3, code=MixCaseM, ip=10.0.0.9, port=22, authCertName=CertA)",
		rawJSONField(t, db, "SELECT instruction FROM t_aiops_run WHERE id = 2"))
	require.Equal(t, "触发事件(JSON):\n"+`{"resourceType":"machine","resourceCode":"MixCaseM"}`+"\n\nhist",
		rawJSONField(t, db, "SELECT input FROM t_aiops_run WHERE id = 2"))

	// 重跑幂等：二次执行不改变任何原始值
	snapshots := []string{
		rawJSONField(t, db, "SELECT match_cond FROM t_aiops_trigger WHERE id = 1"),
		rawJSONField(t, db, "SELECT extra FROM t_aiops_trigger WHERE id = 1"),
		rawJSONField(t, db, "SELECT match_cond FROM t_aiops_trigger WHERE id = 2"),
		rawJSONField(t, db, "SELECT extra FROM t_aiops_task WHERE id = 1"),
		rawJSONField(t, db, "SELECT biz_form FROM t_flow_procinst WHERE id = 1"),
		rawJSONField(t, db, "SELECT biz_form FROM t_flow_procinst WHERE id = 2"),
		rawJSONField(t, db, "SELECT biz_form FROM t_flow_procinst WHERE id = 3"),
		rawJSONField(t, db, "SELECT payload FROM t_ai_turn_item WHERE id = 1"),
		rawJSONField(t, db, "SELECT params FROM t_aiops_proposal WHERE id = 1"),
		rawJSONField(t, db, "SELECT params FROM t_aiops_proposal WHERE id = 2"),
		rawJSONField(t, db, "SELECT instruction FROM t_aiops_run WHERE id = 1"),
		rawJSONField(t, db, "SELECT input FROM t_aiops_run WHERE id = 1"),
		rawJSONField(t, db, "SELECT extra FROM t_aiops_run WHERE id = 1"),
	}
	require.NoError(t, migrateJSONRefCodeLowercase(db))
	snapshotsAfter := []string{
		rawJSONField(t, db, "SELECT match_cond FROM t_aiops_trigger WHERE id = 1"),
		rawJSONField(t, db, "SELECT extra FROM t_aiops_trigger WHERE id = 1"),
		rawJSONField(t, db, "SELECT match_cond FROM t_aiops_trigger WHERE id = 2"),
		rawJSONField(t, db, "SELECT extra FROM t_aiops_task WHERE id = 1"),
		rawJSONField(t, db, "SELECT biz_form FROM t_flow_procinst WHERE id = 1"),
		rawJSONField(t, db, "SELECT biz_form FROM t_flow_procinst WHERE id = 2"),
		rawJSONField(t, db, "SELECT biz_form FROM t_flow_procinst WHERE id = 3"),
		rawJSONField(t, db, "SELECT payload FROM t_ai_turn_item WHERE id = 1"),
		rawJSONField(t, db, "SELECT params FROM t_aiops_proposal WHERE id = 1"),
		rawJSONField(t, db, "SELECT params FROM t_aiops_proposal WHERE id = 2"),
		rawJSONField(t, db, "SELECT instruction FROM t_aiops_run WHERE id = 1"),
		rawJSONField(t, db, "SELECT input FROM t_aiops_run WHERE id = 1"),
		rawJSONField(t, db, "SELECT extra FROM t_aiops_run WHERE id = 1"),
	}
	require.Equal(t, snapshots, snapshotsAfter)
}

// TestJSONRefCodeLowercaseMissingTables 新装库/旧表不存在时步骤 21 必须幂等 no-op。
func TestJSONRefCodeLowercaseNoopOnEmptyDB(t *testing.T) {
	db := migtest.OpenSqlite(t)
	require.NoError(t, migrateJSONRefCodeLowercase(db))
}

// TestIdentityCodeLowercaseRejectsDuplicateAuthCertCodes 凭证编码大小写不敏重时小写化前 fail-closed；
// 软删除行的同名不影响存活凭证。
func TestIdentityCodeLowercaseRejectsDuplicateAuthCertCodes(t *testing.T) {
	t.Run("alive duplicates fail closed", func(t *testing.T) {
		db := migtest.OpenSqlite(t)
		require.NoError(t, db.Exec(`CREATE TABLE t_resource_auth_cert (id integer primary key, code varchar(50), ciphertext varchar(500), ciphertext_type integer, is_deleted integer NOT NULL DEFAULT 0)`).Error)
		require.NoError(t, db.Exec(`INSERT INTO t_resource_auth_cert (id, code, ciphertext, ciphertext_type) VALUES (1, 'DupCert', 'c1', 1), (2, 'dupcert', 'c2', 1)`).Error)
		err := migrateIdentityCodeLowercase(db)
		require.Error(t, err)
		require.Contains(t, err.Error(), "dupcert(2)")
	})
	t.Run("soft deleted duplicate tolerated", func(t *testing.T) {
		db := migtest.OpenSqlite(t)
		require.NoError(t, db.Exec(`CREATE TABLE t_resource_auth_cert (id integer primary key, code varchar(50), ciphertext varchar(500), ciphertext_type integer, is_deleted integer NOT NULL DEFAULT 0)`).Error)
		require.NoError(t, db.Exec(`INSERT INTO t_resource_auth_cert (id, code, ciphertext, ciphertext_type, is_deleted) VALUES (1, 'DupCert', 'c1', 1, 0), (2, 'dupcert', 'c2', 1, 1)`).Error)
		require.NoError(t, migrateIdentityCodeLowercase(db))
	})
}

// TestJSONRefMigrationLegacyShapesFailClosed 步骤 4 对安全敏感/在途数据无法解析或冲突时 fail-closed 且带出记录 id。
func TestJSONRefMigrationLegacyShapesFailClosed(t *testing.T) {
	t.Run("trigger missing resourceType with ids", func(t *testing.T) {
		db := setupJSONRefLegacy(t)
		require.NoError(t, db.Exec(`CREATE TABLE t_aiops_trigger (id INTEGER PRIMARY KEY, match_cond TEXT)`).Error)
		require.NoError(t, db.Exec(`INSERT INTO t_aiops_trigger (id, match_cond) VALUES (1, '{"resourceIds":[1]}')`).Error)
		err := migrateJSONRefs(db)
		require.Error(t, err)
		require.Contains(t, err.Error(), "t_aiops_trigger id=1")
		require.Contains(t, err.Error(), "resourceType")
	})

	t.Run("trigger resourceIds resourceCodes conflict", func(t *testing.T) {
		db := setupJSONRefLegacy(t)
		require.NoError(t, db.Exec(`CREATE TABLE t_aiops_trigger (id INTEGER PRIMARY KEY, match_cond TEXT)`).Error)
		require.NoError(t, db.Exec(`INSERT INTO t_aiops_trigger (id, match_cond) VALUES (1, '{"resourceType":"machine","resourceIds":[1],"resourceCodes":["other"]}')`).Error)
		err := migrateJSONRefs(db)
		require.Error(t, err)
		require.Contains(t, err.Error(), "conflict")
	})

	t.Run("trigger missing resource id", func(t *testing.T) {
		db := setupJSONRefLegacy(t)
		require.NoError(t, db.Exec(`CREATE TABLE t_aiops_trigger (id INTEGER PRIMARY KEY, match_cond TEXT)`).Error)
		require.NoError(t, db.Exec(`INSERT INTO t_aiops_trigger (id, match_cond) VALUES (1, '{"resourceType":"machine","resourceIds":[999]}')`).Error)
		err := migrateJSONRefs(db)
		require.Error(t, err)
		require.Contains(t, err.Error(), "not found")
	})

	t.Run("task segment string type missing id", func(t *testing.T) {
		db := setupJSONRefLegacy(t)
		require.NoError(t, db.Exec(`CREATE TABLE t_aiops_task (id INTEGER PRIMARY KEY, extra TEXT)`).Error)
		require.NoError(t, db.Exec(`INSERT INTO t_aiops_task (id, extra) VALUES (1, '{"instructionSegments":[{"type":"resource","extra":{"resourceType":"machine","id":"999","code":""}}]}')`).Error)
		err := migrateJSONRefs(db)
		require.Error(t, err)
		require.Contains(t, err.Error(), "t_aiops_task id=1")
		require.Contains(t, err.Error(), "not found")
	})

	t.Run("pending proposal unresolved dbId", func(t *testing.T) {
		db := setupJSONRefLegacy(t)
		require.NoError(t, db.Exec(`CREATE TABLE t_aiops_proposal (id INTEGER PRIMARY KEY, status TEXT, params TEXT)`).Error)
		require.NoError(t, db.Exec(`INSERT INTO t_aiops_proposal (id, status, params) VALUES (1, 'pending', '{"dbId":999,"dbName":"x","sql":"s","remark":"r"}')`).Error)
		err := migrateJSONRefs(db)
		require.Error(t, err)
		require.Contains(t, err.Error(), "t_aiops_proposal id=1")
		require.Contains(t, err.Error(), "unresolved legacy params")
	})

	t.Run("pending proposal auth cert conflict", func(t *testing.T) {
		db := setupJSONRefLegacy(t)
		require.NoError(t, db.Exec(`CREATE TABLE t_aiops_proposal (id INTEGER PRIMARY KEY, status TEXT, params TEXT)`).Error)
		require.NoError(t, db.Exec(`INSERT INTO t_aiops_proposal (id, status, params) VALUES (1, 'pending', '{"authCertName":"CertA","authCertCode":"other","command":"true","remark":"r"}')`).Error)
		err := migrateJSONRefs(db)
		require.Error(t, err)
		require.Contains(t, err.Error(), "unresolved legacy params: authCertName")
	})

	t.Run("active flow unresolved id fails closed", func(t *testing.T) {
		db := setupJSONRefLegacy(t)
		require.NoError(t, db.Exec(`CREATE TABLE t_flow_procinst (id INTEGER PRIMARY KEY, biz_type TEXT, status INTEGER, biz_form TEXT)`).Error)
		require.NoError(t, db.Exec(`INSERT INTO t_flow_procinst (id, biz_type, status, biz_form) VALUES (1, 'redis_run_cmd_flow', 1, '{"id":999,"db":0,"cmd":"x"}')`).Error)
		err := migrateJSONRefs(db)
		require.Error(t, err)
		require.Contains(t, err.Error(), "t_flow_procinst id=1 biz_type=redis_run_cmd_flow")
		require.Contains(t, err.Error(), "missing redis id=999")
	})

	t.Run("completed flow unresolved id keeps original", func(t *testing.T) {
		db := setupJSONRefLegacy(t)
		require.NoError(t, db.Exec(`CREATE TABLE t_flow_procinst (id INTEGER PRIMARY KEY, biz_type TEXT, status INTEGER, biz_form TEXT)`).Error)
		require.NoError(t, db.Exec(`INSERT INTO t_flow_procinst (id, biz_type, status, biz_form) VALUES (1, 'db_sql_exec_flow', 2, '{"dbId":999,"dbName":"x","sql":"s"}')`).Error)
		require.NoError(t, migrateJSONRefs(db))
		require.Equal(t, `{"dbId":999,"dbName":"x","sql":"s"}`, rawJSONField(t, db, "SELECT biz_form FROM t_flow_procinst WHERE id = 1"))
	})

	t.Run("active run instruction unresolved", func(t *testing.T) {
		db := setupJSONRefLegacy(t)
		require.NoError(t, db.Exec(`CREATE TABLE t_aiops_run (id INTEGER PRIMARY KEY, status TEXT, instruction TEXT)`).Error)
		require.NoError(t, db.Exec(`INSERT INTO t_aiops_run (id, status, instruction) VALUES (1, 'queued', '[引用资源] 机器: foo (id=999, code=)')`).Error)
		err := migrateJSONRefs(db)
		require.Error(t, err)
		require.Contains(t, err.Error(), "t_aiops_run id=1 instruction")
		require.Contains(t, err.Error(), "not found")
	})

	t.Run("active run input unresolved", func(t *testing.T) {
		db := setupJSONRefLegacy(t)
		require.NoError(t, db.Exec(`CREATE TABLE t_aiops_run (id INTEGER PRIMARY KEY, status TEXT, input TEXT)`).Error)
		input := "触发事件(JSON):\n" + `{"resourceType":"machine","resourceId":999}` + "\n\nx"
		require.NoError(t, db.Exec(`INSERT INTO t_aiops_run (id, status, input) VALUES (1, 'running', ?)`, input).Error)
		err := migrateJSONRefs(db)
		require.Error(t, err)
		require.Contains(t, err.Error(), "t_aiops_run id=1 input")
		require.Contains(t, err.Error(), "not found")
	})

	t.Run("active run approved actions unresolved", func(t *testing.T) {
		db := setupJSONRefLegacy(t)
		require.NoError(t, db.Exec(`CREATE TABLE t_aiops_run (id INTEGER PRIMARY KEY, status TEXT, extra TEXT)`).Error)
		extra := `{"approvedActions":{"ExecSql":"{\"dbId\":999,\"dbName\":\"x\",\"sql\":\"s\",\"remark\":\"r\"}"}}`
		require.NoError(t, db.Exec(`INSERT INTO t_aiops_run (id, status, extra) VALUES (1, 'queued', ?)`, extra).Error)
		err := migrateJSONRefs(db)
		require.Error(t, err)
		require.Contains(t, err.Error(), "t_aiops_run id=1 extra")
		require.Contains(t, err.Error(), "unresolved")
	})

	t.Run("turn payload unresolved is non block warning", func(t *testing.T) {
		db := setupJSONRefLegacy(t)
		require.NoError(t, db.Exec(`CREATE TABLE t_ai_turn_item (id INTEGER PRIMARY KEY, payload TEXT)`).Error)
		payload := `{"role":"user","content":[{"type":"resource","text":"x","extra":{"resourceType":"machine","id":"999","code":""}}]}`
		require.NoError(t, db.Exec(`INSERT INTO t_ai_turn_item (id, payload) VALUES (1, ?)`, payload).Error)
		require.NoError(t, migrateJSONRefs(db))
	})
}

// TestJSONRefCodeLowercaseFailClosed 步骤 21 对无法回查的在途/待处理 legacy 键 fail-closed，历史终态保留。
func TestJSONRefCodeLowercaseFailClosed(t *testing.T) {
	cases := []struct {
		name    string
		ddl     []string
		inserts []string
		wantErr string
	}{
		{
			name: "trigger residual resourceIds",
			ddl:  []string{`CREATE TABLE t_aiops_trigger (id INTEGER PRIMARY KEY, match_cond TEXT)`},
			inserts: []string{
				`INSERT INTO t_aiops_trigger (id, match_cond) VALUES (1, '{"resourceType":"machine","resourceIds":[1]}')`,
			},
			wantErr: "still has legacy resourceIds",
		},
		{
			name: "instruction segment id without code",
			ddl:  []string{`CREATE TABLE t_aiops_task (id INTEGER PRIMARY KEY, extra TEXT)`},
			inserts: []string{
				`INSERT INTO t_aiops_task (id, extra) VALUES (1, '{"instructionSegments":[{"type":"resource","extra":{"resourceType":"machine","id":"3"}}]}')`,
			},
			wantErr: "id without code",
		},
		{
			name: "pending proposal residual dbId",
			ddl:  []string{`CREATE TABLE t_aiops_proposal (id INTEGER PRIMARY KEY, status TEXT, params TEXT)`},
			inserts: []string{
				`INSERT INTO t_aiops_proposal (id, status, params) VALUES (1, 'pending', '{"dbId":1}')`,
			},
			wantErr: "cannot be resolved after legacy resource tables were dropped",
		},
		{
			name: "active flow residual id",
			ddl:  []string{`CREATE TABLE t_flow_procinst (id INTEGER PRIMARY KEY, biz_type TEXT, status INTEGER, biz_form TEXT)`},
			inserts: []string{
				`INSERT INTO t_flow_procinst (id, biz_type, status, biz_form) VALUES (1, 'redis_run_cmd_flow', 1, '{"id":777,"cmd":"x"}')`,
			},
			wantErr: "still has legacy id",
		},
		{
			name: "active run instruction id without code",
			ddl:  []string{`CREATE TABLE t_aiops_run (id INTEGER PRIMARY KEY, status TEXT, instruction TEXT)`},
			inserts: []string{
				`INSERT INTO t_aiops_run (id, status, instruction) VALUES (1, 'queued', '[引用资源] 机器: foo (id=3)')`,
			},
			wantErr: "without code",
		},
		{
			name: "active run input legacy resourceId",
			ddl:  []string{`CREATE TABLE t_aiops_run (id INTEGER PRIMARY KEY, status TEXT, input TEXT)`},
			inserts: []string{
				"INSERT INTO t_aiops_run (id, status, input) VALUES (1, 'queued', '触发事件(JSON):\n{\"resourceType\":\"machine\",\"resourceId\":5}\n\nx')",
			},
			wantErr: "legacy resourceId",
		},
		{
			name: "active run approvedActions legacy dbId",
			ddl:  []string{`CREATE TABLE t_aiops_run (id INTEGER PRIMARY KEY, status TEXT, extra TEXT)`},
			inserts: []string{
				`INSERT INTO t_aiops_run (id, status, extra) VALUES (1, 'queued', '{"approvedActions":{"ExecSql":"{\"dbId\":1,\"dbName\":\"a\",\"sql\":\"s\",\"remark\":\"r\"}"}}')`,
			},
			wantErr: "legacy parameter dbId",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			db := migtest.OpenSqlite(t)
			for _, ddl := range c.ddl {
				require.NoError(t, db.Exec(ddl).Error)
			}
			for _, insert := range c.inserts {
				require.NoError(t, db.Exec(insert).Error, insert)
			}
			err := migrateJSONRefCodeLowercase(db)
			require.Error(t, err)
			require.Contains(t, err.Error(), c.wantErr)
		})
	}

	t.Run("terminal proposal residual dbId keeps original", func(t *testing.T) {
		db := migtest.OpenSqlite(t)
		require.NoError(t, db.Exec(`CREATE TABLE t_aiops_proposal (id INTEGER PRIMARY KEY, status TEXT, params TEXT)`).Error)
		require.NoError(t, db.Exec(`INSERT INTO t_aiops_proposal (id, status, params) VALUES (1, 'executed', '{"dbId":1,"dbName":"a","sql":"s","remark":"r"}')`).Error)
		require.NoError(t, migrateJSONRefCodeLowercase(db))
		require.Equal(t, `{"dbId":1,"dbName":"a","sql":"s","remark":"r"}`, rawJSONField(t, db, "SELECT params FROM t_aiops_proposal WHERE id = 1"))
	})

	t.Run("completed flow residual id keeps original", func(t *testing.T) {
		db := migtest.OpenSqlite(t)
		require.NoError(t, db.Exec(`CREATE TABLE t_flow_procinst (id INTEGER PRIMARY KEY, biz_type TEXT, status INTEGER, biz_form TEXT)`).Error)
		require.NoError(t, db.Exec(`INSERT INTO t_flow_procinst (id, biz_type, status, biz_form) VALUES (1, 'redis_run_cmd_flow', 2, '{"id":777,"cmd":"x"}')`).Error)
		require.NoError(t, migrateJSONRefCodeLowercase(db))
		require.Equal(t, `{"id":777,"cmd":"x"}`, rawJSONField(t, db, "SELECT biz_form FROM t_flow_procinst WHERE id = 1"))
	})
}
