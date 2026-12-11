package imsg

import (
	"regexp"
	"sort"
	"testing"
	"unicode"

	"github.com/stretchr/testify/assert"

	"mayfly-go/internal/pkg/consts"
	"mayfly-go/pkg/i18n"
)

// TestI18nMsgMapsConsistent 消息ID与中英文文案必须齐备一致
//
// 导入/执行链路的失败提示直接决定运维如何处理残留数据（例如「已提交部分不会回滚」），
// 某一语言缺失文案时会静默回落成另一种语言，运维可能读错结论；
// 占位符不一致则渲染出 {{.err}} 字面量，真实错误信息丢失。
func TestI18nMsgMapsConsistent(t *testing.T) {
	zhKeys := mapKeys(Zh_CN)
	enKeys := mapKeys(En)
	assert.ElementsMatch(t, zhKeys, enKeys, "中英文消息键集合不一致（缺失语言会导致提示静默回落成另一种语言）")

	// 键集合必须是从本包起始ID开始的连续区间：imsg 用 iota 顺序编号，跳号说明有消息ID漏配文案
	sort.Slice(zhKeys, func(i, j int) bool { return zhKeys[i] < zhKeys[j] })
	for i, id := range zhKeys {
		assert.Equalf(t, i18n.MsgId(consts.ImsgNumDb+i), id, "消息ID不连续，可能存在漏配文案的消息")
	}

	pattern := regexp.MustCompile(`\{\{\s*\.([A-Za-z0-9_]+)\s*\}\}`)
	for _, id := range zhKeys {
		zhMsg, enMsg := Zh_CN[id], En[id]
		assert.NotEmptyf(t, zhMsg, "消息ID %d 中文文案为空", id)
		assert.NotEmptyf(t, enMsg, "消息ID %d 英文文案为空", id)
		// 英文文案不应残留中文（漏翻译检测）
		assert.Falsef(t, containsHan(enMsg), "消息ID %d 英文文案含中文：%s", id, enMsg)
		assert.Equalf(t, placeholders(pattern, zhMsg), placeholders(pattern, enMsg), "消息ID %d 中英文占位符不一致", id)
	}
}

// TestMsgIdOffsetsFrozen 消息 id 绝对偏移冻结守卫。
//
// 历史操作日志按消息 id 存库、渲染时反查文案：iota 块中段删除/插入常量会使后续全部 id 漂移，
// 历史审计日志集体渲染成别的操作。TestI18nMsgMapsConsistent 只查连续性，
// 「删常量+同步删文案」依然全绿，故这里把全部 Log* 审计常量与已废弃占位常量的
// 绝对偏移钉死（基准：HEAD 发布序列）。新增消息只允许追加在块末尾，不得改动本表已有行。
func TestMsgIdOffsetsFrozen(t *testing.T) {
	frozen := []struct {
		id     i18n.MsgId
		offset int
	}{
		{LogDbInstSave, 0},
		{LogDbInstDelete, 1},
		{LogDbSave, 3},
		{LogDbDelete, 4},
		{LogDbRunSQL, 5},
		{LogDbRunSQLFile, 6},
		{LogDbImportData, 7},
		{LogDbDump, 8},
		{LogDbTableAclSave, 12},
		{LogDbTableAclDelete, 13},
		{LogDbColumnAclSave, 14},
		{LogDbColumnAclDelete, 15},
		// 已废弃占位：语义改为盲区放行+出口遮盖，但 id 必须保留，否则后续 19+ 个审计 id 整体 -1
		{ErrAclUnresolvable, 28},
		{LogDtsSave, 47},
		{LogDtsDelete, 48},
		{LogDtsChangeStatus, 49},
		{LogDtsRun, 50},
		{LogDtsStop, 51},
		{LogDtsDeleteFile, 52},
		{LogDtsRunSQLFile, 53},
		{LogDtsVerify, 54},
		{LogDataSyncSave, 55},
		{LogDataSyncDelete, 56},
		{LogDataSyncChangeStatus, 57},
		{LogDbMaskRuleSave, 63},
		{LogDbMaskRuleDelete, 64},
		{LogDbMaskTagSave, 65},
		{LogDbMaskTagDelete, 66},
		{LogDtsDownloadFile, 69},
		{LogDbCancelSession, 88},
		{LogDbCancelExec, 89},
		{LogDbGenRollback, 91},
		{LogDbExportQuery, 113},
		{LogDbExplainPlan, 115},
		{LogDbSchemaBaselineSave, 127},
		{LogDbSchemaBaselineDel, 128},
		{LogDbSqlDraft, 131},
		{LogDbAiTermSave, 166},
		{LogDbAiTermDelete, 167},
	}
	for _, f := range frozen {
		assert.Equalf(t, i18n.MsgId(consts.ImsgNumDb+f.offset), f.id,
			"消息 id 偏移漂移（offset=%d）：iota 块中段被删除/插入，历史审计日志会渲染成别的操作；新增只能追加末尾，废弃常量保留占位", f.offset)
	}
}

func mapKeys(m map[i18n.MsgId]string) []i18n.MsgId {
	keys := make([]i18n.MsgId, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func placeholders(re *regexp.Regexp, msg string) []string {
	matches := re.FindAllStringSubmatch(msg, -1)
	names := make([]string, 0, len(matches))
	for _, m := range matches {
		names = append(names, m[1])
	}
	sort.Strings(names)
	return names
}

func containsHan(msg string) bool {
	for _, r := range msg {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}
