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

// TestI18nMsgMapsConsistent 属性校验消息的 id 与中英文文案必须齐备一致。
//
// 这些文案会直接作为接口响应 msg 弹在「资源属性管理」页与资源编辑表单上：
// 某一语言漏配会静默回落成另一种语言（英文界面冒出中文串），占位符不一致则渲染出
// {{.dataType}} 字面量，用户既看不懂也定位不到是哪个属性。
func TestI18nMsgMapsConsistent(t *testing.T) {
	zhKeys := mapKeys(Zh_CN)
	enKeys := mapKeys(En)
	assert.ElementsMatch(t, zhKeys, enKeys, "中英文消息键集合不一致")

	// iota 顺序编号：键集合必须是从本模块起始 id 开始的连续区间。
	// 跳号说明有消息只在一边配了文案；常量插进 const 块中段会让其后 id 整体重编号，
	// 而 id 会随操作日志落库，历史日志的 id→文案映射随之错位且编译单测都不报错。
	sort.Slice(zhKeys, func(i, j int) bool { return zhKeys[i] < zhKeys[j] })
	for index, id := range zhKeys {
		assert.Equalf(t, i18n.MsgId(consts.ImsgNumResource+index), id, "消息ID不连续，可能存在漏配文案的消息")
	}

	// 每个常量都必须有文案：以 const 块末位哨兵 msgIdEnd 推导应有条数，新增常量而漏配中英文时这里直接变红
	// （msgIdEnd 紧随最后一个消息常量、不参与渲染；新增常量只需追加在它之前，无需改测试）
	assert.Equalf(t,
		int(msgIdEnd-consts.ImsgNumResource),
		len(zhKeys),
		"文案条数与常量声明不符：存在漏配消息，或新常量没有追加在 msgIdEnd 之前",
	)

	pattern := regexp.MustCompile(`\{\{\s*\.([A-Za-z0-9_]+)\s*\}\}`)
	for _, id := range zhKeys {
		zhMsg, enMsg := Zh_CN[id], En[id]
		assert.NotEmptyf(t, zhMsg, "消息ID %d 中文文案为空", id)
		assert.NotEmptyf(t, enMsg, "消息ID %d 英文文案为空", id)
		assert.Falsef(t, containsHan(enMsg), "消息ID %d 英文文案含中文：%s", id, enMsg)
		assert.Equalf(t, placeholders(pattern, zhMsg), placeholders(pattern, enMsg), "消息ID %d 中英文占位符不一致", id)
	}
}

func mapKeys(msgs map[i18n.MsgId]string) []i18n.MsgId {
	keys := make([]i18n.MsgId, 0, len(msgs))
	for key := range msgs {
		keys = append(keys, key)
	}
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
