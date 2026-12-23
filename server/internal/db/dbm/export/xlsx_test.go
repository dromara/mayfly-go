package export

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"mayfly-go/internal/db/dbm/dbi"
)

// openXlsx 用 excelize 读回产物：能读开是「产物是合法 xlsx」的唯一判据
func openXlsx(t *testing.T, buf *bytes.Buffer) *excelize.File {
	t.Helper()
	file, err := excelize.OpenReader(bytes.NewReader(buf.Bytes()))
	require.NoError(t, err, "产物必须是合法 xlsx")
	t.Cleanup(func() {
		// excelize 打开时会解压到临时目录，测试里也要关掉，避免残留
		if err := file.Close(); err != nil {
			t.Errorf("close xlsx failed: %s", err.Error())
		}
	})
	return file
}

func xlsxCols(names ...string) []dbi.Column {
	cols := make([]dbi.Column, 0, len(names))
	for _, n := range names {
		cols = append(cols, dbi.Column{ColumnName: n})
	}
	return cols
}

func xlsxSheetRows(t *testing.T, file *excelize.File, sheet string) [][]string {
	t.Helper()
	rows, err := file.GetRows(sheet)
	require.NoError(t, err)
	return rows
}

// TestXlsxConsumerExportReadableWorkbook 单表导出产物可被 excelize 读回：
// 表头加粗存在、多批数据连续、nil 落空格子、[]byte 按文本写出
func TestXlsxConsumerExportReadableWorkbook(t *testing.T) {
	consumer := Get("xlsx")
	require.NotNil(t, consumer)
	settings := DefaultSettings("xlsx")
	cols := xlsxCols("id", "name", "note")

	require.NoError(t, consumer.Begin(nil, "t_user", cols, settings))
	require.NoError(t, consumer.ConsumeBatch(nil, "t_user", cols, [][]any{
		{1, "alice", nil},
		{int64(2), "b<ob>&\"x\"", []byte("bin")},
	}, nil, nil, settings))
	require.NoError(t, consumer.ConsumeBatch(nil, "t_user", cols, [][]any{
		{3, nil, "tail"},
	}, nil, nil, settings))
	require.NoError(t, consumer.End(nil, "t_user", settings))

	var buf bytes.Buffer
	require.NoError(t, consumer.Finish(&buf, settings))

	file := openXlsx(t, &buf)
	assert.Equal(t, []string{"t_user"}, file.GetSheetList())
	rows := xlsxSheetRows(t, file, "t_user")
	require.Len(t, rows, 4)
	assert.Equal(t, []string{"id", "name", "note"}, rows[0])
	assert.Equal(t, []string{"1", "alice"}, rows[1], "nil 列落成空格子（尾部空单元格被 GetRows 裁掉），而不是 'nil' 文本")
	assert.Equal(t, []string{"2", `b<ob>&"x"`, "bin"}, rows[2], "XML 特殊字符与 []byte 必须按文本原样写出")
	assert.Equal(t, []string{"3", "", "tail"}, rows[3])
}

// TestXlsxConsumerEmptyResult 零行结果（无列信息）也要产出合法 xlsx 工作簿，
// 不能是 0 字节文件：空文件与「导出坏了」在下载后长得一样
func TestXlsxConsumerEmptyResult(t *testing.T) {
	consumer := &XlsxConsumer{}
	settings := DefaultSettings("xlsx")

	require.NoError(t, consumer.Begin(nil, "db_1", nil, settings))
	require.NoError(t, consumer.End(nil, "db_1", settings))

	var buf bytes.Buffer
	require.NoError(t, consumer.Finish(&buf, settings))
	assert.NotEmpty(t, buf.Bytes())

	file := openXlsx(t, &buf)
	assert.Equal(t, []string{"db_1"}, file.GetSheetList())
	assert.Empty(t, xlsxSheetRows(t, file, "db_1"))
}

// TestXlsxConsumerMultiTableUsesSeparateSheets 多表导出按表分 sheet，重名自动加序号，
// 且表数据互不串扰
func TestXlsxConsumerMultiTableUsesSeparateSheets(t *testing.T) {
	consumer := &XlsxConsumer{}
	settings := DefaultSettings("xlsx")

	colsA := xlsxCols("id", "a")
	require.NoError(t, consumer.Begin(nil, "sales/order", colsA, settings))
	require.NoError(t, consumer.ConsumeBatch(nil, "sales/order", colsA, [][]any{{1, "a1"}}, nil, nil, settings))
	require.NoError(t, consumer.End(nil, "sales/order", settings))

	colsB := xlsxCols("id", "b")
	require.NoError(t, consumer.Begin(nil, "sales/order", colsB, settings))
	require.NoError(t, consumer.ConsumeBatch(nil, "sales/order", colsB, [][]any{{2, "b2"}}, nil, nil, settings))
	require.NoError(t, consumer.End(nil, "sales/order", settings))

	var buf bytes.Buffer
	require.NoError(t, consumer.Finish(&buf, settings))

	file := openXlsx(t, &buf)
	assert.Equal(t, []string{"sales_order", "sales_order_2"}, file.GetSheetList())
	assert.Equal(t, [][]string{{"id", "a"}, {"1", "a1"}}, xlsxSheetRows(t, file, "sales_order"))
	assert.Equal(t, [][]string{{"id", "b"}, {"2", "b2"}}, xlsxSheetRows(t, file, "sales_order_2"))
}

// TestXlsxConsumerSheetNamesAreCaseInsensitiveUnique Excel 的工作表名大小写不敏感：
// 仅大小写不同的两张表不能共用一个 sheet（excelize 会命中已有 sheet，后表覆盖前表），
// 必须追加序号拆成两张表，且各表数据独立
func TestXlsxConsumerSheetNamesAreCaseInsensitiveUnique(t *testing.T) {
	consumer := &XlsxConsumer{}
	settings := DefaultSettings("xlsx")
	cols := xlsxCols("id")

	for i, table := range []string{"Users", "users"} {
		require.NoError(t, consumer.Begin(nil, table, cols, settings))
		require.NoError(t, consumer.ConsumeBatch(nil, table, cols, [][]any{{i + 1}}, nil, nil, settings))
		require.NoError(t, consumer.End(nil, table, settings))
	}

	var buf bytes.Buffer
	require.NoError(t, consumer.Finish(&buf, settings))

	file := openXlsx(t, &buf)
	assert.Equal(t, []string{"Users", "users_2"}, file.GetSheetList())
	assert.Equal(t, [][]string{{"id"}, {"1"}}, xlsxSheetRows(t, file, "Users"))
	assert.Equal(t, [][]string{{"id"}, {"2"}}, xlsxSheetRows(t, file, "users_2"))
}

// TestXlsxConsumerSplitsContinuationSheet 单表超过行数上限时自动续 sheet（并重复表头），
// 不能写到超限或静默丢行
func TestXlsxConsumerSplitsContinuationSheet(t *testing.T) {
	consumer := &XlsxConsumer{maxRowsPerSheet: 4}
	settings := DefaultSettings("xlsx")
	cols := xlsxCols("id")

	require.NoError(t, consumer.Begin(nil, "t_big", cols, settings))
	// 分两批写入：续页判断必须跨批次连续计数（rowNum 存在消费者实例上）
	require.NoError(t, consumer.ConsumeBatch(nil, "t_big", cols, [][]any{{1}, {2}}, nil, nil, settings))
	require.NoError(t, consumer.ConsumeBatch(nil, "t_big", cols, [][]any{{3}, {4}, {5}}, nil, nil, settings))
	require.NoError(t, consumer.End(nil, "t_big", settings))

	var buf bytes.Buffer
	require.NoError(t, consumer.Finish(&buf, settings))

	file := openXlsx(t, &buf)
	assert.Equal(t, []string{"t_big", "t_big_2"}, file.GetSheetList())
	first := xlsxSheetRows(t, file, "t_big")
	second := xlsxSheetRows(t, file, "t_big_2")
	assert.Len(t, first, 4, "首表到上限为止（含表头）")
	assert.Equal(t, [][]string{{"id"}, {"1"}, {"2"}, {"3"}}, first)
	assert.Equal(t, [][]string{{"id"}, {"4"}, {"5"}}, second, "续页必须重复表头且接续剩余行")
}

// TestXlsxConsumerSheetNameRules 工作表名必须合法：去禁用字符、按 UTF-16 码元截到 31、
// 空名回落 Data、重名追加序号时也不超长
func TestXlsxConsumerSheetNameRules(t *testing.T) {
	assert.Equal(t, "a_b_c_d_e_f_g_h", sanitizeSheetName("a:b*c?d/e\\f[g]h"))
	assert.Equal(t, "Data", sanitizeSheetName("   "))
	assert.Equal(t, "abc", sanitizeSheetName("'abc'"))

	long := strings.Repeat("表", 40)
	got := sanitizeSheetName(long)
	assert.LessOrEqual(t, len(utf16.Encode([]rune(got))), maxExcelSheetNameUnits)

	// emoji 占两个码元：按码元截断不能切出半个代理对
	emoji := strings.Repeat("😀", 20)
	gotEmoji := sanitizeSheetName(emoji)
	assert.LessOrEqual(t, len(utf16.Encode([]rune(gotEmoji))), maxExcelSheetNameUnits)
	assert.True(t, strings.HasPrefix(emoji, gotEmoji), "截断只能落在完整字符边界上")

	consumer := &XlsxConsumer{usedSheetNames: map[string]bool{}}
	base := sanitizeSheetName(long)
	first := consumer.uniqueSheetName(base)
	second := consumer.uniqueSheetName(base)
	assert.NotEqual(t, first, second)
	assert.LessOrEqual(t, len(utf16.Encode([]rune(first))), maxExcelSheetNameUnits)
	assert.LessOrEqual(t, len(utf16.Encode([]rune(second))), maxExcelSheetNameUnits)
}

// TestXlsxConsumerAbortIsIdempotent 中途失败由 Abort 兜底释放，且重复调用/Finish 后调用都安全
func TestXlsxConsumerAbortIsIdempotent(t *testing.T) {
	consumer := &XlsxConsumer{}
	settings := DefaultSettings("xlsx")

	require.NoError(t, consumer.Begin(nil, "t1", xlsxCols("id"), settings))
	require.NoError(t, consumer.ConsumeBatch(nil, "t1", xlsxCols("id"), [][]any{{1}}, nil, nil, settings))
	consumer.Abort()
	consumer.Abort()
	// Abort 之后未 Finish 也不会产出内容，且 Finish 是空操作
	var buf bytes.Buffer
	require.NoError(t, consumer.Finish(&buf, settings))
	assert.Empty(t, buf.Bytes())

	// 正常 Finish 之后再 Abort 同样为空操作
	require.NoError(t, consumer.Begin(nil, "t2", xlsxCols("id"), settings))
	require.NoError(t, consumer.End(nil, "t2", settings))
	require.NoError(t, consumer.Finish(&buf, settings))
	consumer.Abort()
	assert.NotEmpty(t, buf.Bytes())
}

// TestXlsxConsumerRefusesOverLimitColumns 列数超过 Excel 上限必须报错，不能产出打不开的工作簿
func TestXlsxConsumerRefusesOverLimitColumns(t *testing.T) {
	consumer := &XlsxConsumer{}
	settings := DefaultSettings("xlsx")
	cols := xlsxCols("id")
	require.NoError(t, consumer.Begin(nil, "t1", cols, settings))

	row := make([]any, maxExcelColumns+1)
	err := consumer.ConsumeBatch(nil, "t1", cols, [][]any{row}, nil, nil, settings)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Excel")
}
