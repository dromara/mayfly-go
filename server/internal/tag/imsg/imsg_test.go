package imsg

import (
	"regexp"
	"sort"
	"testing"
	"unicode"

	"mayfly-go/internal/pkg/consts"
	"mayfly-go/pkg/i18n"

	"github.com/stretchr/testify/assert"
)

// TestI18nMsgMapsConsistent 保证 tag 域文案常量与中英文映射齐备一致：
// 漏配会让接口返回另一种语言或渲染出 {{.param}} 字面量；常量插入 const 块中段会让
// iota 消息 id 整体重编号，历史操作日志的 id→文案映射随之错位。
func TestI18nMsgMapsConsistent(t *testing.T) {
	zhKeys := sortedMsgKeys(Zh_CN)
	enKeys := sortedMsgKeys(En)
	assert.Equal(t, zhKeys, enKeys, "中英文消息键集合不一致")
	assert.Lenf(t, zhKeys, int(msgIdEnd-consts.ImsgNumTag), "文案条数与常量声明不符，请检查新增常量是否漏配或未追加在 msgIdEnd 之前")
	for index, id := range zhKeys {
		assert.Equalf(t, i18n.MsgId(consts.ImsgNumTag+index), id, "消息ID不连续，可能存在漏配文案的消息")
	}

	pattern := regexp.MustCompile(`\{\{\s*\.([A-Za-z0-9_]+)\s*\}\}`)
	for _, id := range zhKeys {
		zhMsg, enMsg := Zh_CN[id], En[id]
		assert.NotEmptyf(t, zhMsg, "消息ID %d 中文文案为空", id)
		assert.NotEmptyf(t, enMsg, "消息ID %d 英文文案为空", id)
		assert.Falsef(t, containsHan(enMsg), "消息ID %d 英文文案含中文：%s", id, enMsg)
		assert.Equalf(t, placeholders(pattern, zhMsg), placeholders(pattern, enMsg), "消息ID %d 中英文占位符不一致", id)
	}
}

func sortedMsgKeys(msgs map[i18n.MsgId]string) []i18n.MsgId {
	keys := make([]i18n.MsgId, 0, len(msgs))
	for id := range msgs {
		keys = append(keys, id)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

func placeholders(re *regexp.Regexp, msg string) []string {
	matches := re.FindAllStringSubmatch(msg, -1)
	names := make([]string, 0, len(matches))
	for _, match := range matches {
		names = append(names, match[1])
	}
	sort.Strings(names)
	return names
}

func containsHan(msg string) bool {
	for _, char := range msg {
		if unicode.Is(unicode.Han, char) {
			return true
		}
	}
	return false
}
