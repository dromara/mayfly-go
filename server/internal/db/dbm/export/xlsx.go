package export

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf16"

	"github.com/xuri/excelize/v2"

	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/pkg/logx"
)

// ========== XlsxConsumer：Excel (.xlsx) 格式导出消费者 ==========
//
// 基于 excelize 的 StreamWriter 逐行写入：行数据不会全部聚合在内存里，缓冲超过
// 16MB 时 excelize 自动转存临时文件。产物是 zip 结构的 .xlsx，必须在 Finish 时
// 才整体写给 w（而非像 CSV/JSON 那样边写边落流）。
//
// 多表导出（整库 dump）按表分 sheet；单表（查询结果导出）就是唯一 sheet。
// 单个 sheet 行数达到 Excel 上限时自动续一个带序号的新 sheet（重复表头），
// 不让超大结果在写入中途报错或被静默截断。
//
// 单元格取值保持数据库驱动给的原始类型交给 excelize：数值仍是数字、布尔仍是布尔，
// nil 写成空格子，[]byte 写成文本（与 CSV 的 formatValue 口径一致）。
// 已知限制：Excel 单格文本上限 32767 字符，超长值由 excelize 截断到该上限。

const (
	// maxExcelRowsPerSheet Excel 单工作表最大行数（含表头）
	maxExcelRowsPerSheet = 1048576
	// maxExcelColumns Excel 单工作表最大列数
	maxExcelColumns = 16384
	// maxExcelSheetNameUnits Excel 工作表名上限（按 UTF-16 码元计数：中文/emoji 都要按它算）
	maxExcelSheetNameUnits = 31
)

// XlsxConsumer Excel 格式导出消费者。
type XlsxConsumer struct {
	file *excelize.File
	// headerStyle 表头加粗样式 id
	headerStyle int
	// usedSheetNames 已占用的 sheet 名：Excel 不允许同一工作簿出现同名工作表
	usedSheetNames map[string]bool
	// firstSheet 首表复用 excelize 默认的 Sheet1 并改名，避免产物里多留一个空表
	firstSheet bool
	// sheetBase 当前表的基础名（供续页命名）
	sheetBase string
	// sw 当前表的流式写入器；End 后置 nil
	sw *excelize.StreamWriter
	// rowNum 下一行待写行号（1-based）
	rowNum int
	// header 当前表表头（续页时重复写表头）
	header []string
	// maxRowsPerSheet 单表行数上限（测试可调小以验证续页逻辑）
	maxRowsPerSheet int
}

// 编译期接口断言
var _ Consumer = (*XlsxConsumer)(nil)

func (c *XlsxConsumer) Format() string { return "xlsx" }

func (c *XlsxConsumer) SupportsScript() bool { return false }

func (c *XlsxConsumer) Name() string { return "Excel" }

func (c *XlsxConsumer) ContentType() string {
	return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
}

func (c *XlsxConsumer) FileExtension() string { return ".xlsx" }

func (c *XlsxConsumer) Begin(_ io.Writer, tableName string, columns []dbi.Column, settings *Settings) error {
	if c.file == nil {
		c.file = excelize.NewFile()
		c.usedSheetNames = make(map[string]bool)
		c.firstSheet = true
		style, err := c.file.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
		if err != nil {
			return fmt.Errorf("create xlsx header style failed: %w", err)
		}
		c.headerStyle = style
	}
	if c.maxRowsPerSheet <= 0 {
		c.maxRowsPerSheet = maxExcelRowsPerSheet
	}
	c.sheetBase = sanitizeSheetName(tableName)
	c.header = nil
	if settings == nil || settings.IncludeHeader {
		for _, col := range columns {
			c.header = append(c.header, col.ColumnName)
		}
	}
	if err := c.startSheet(c.sheetBase); err != nil {
		return err
	}
	return c.writeHeader()
}

func (c *XlsxConsumer) ConsumeBatch(_ io.Writer, _ string, _ []dbi.Column, rows [][]any,
	_ dbi.DumpTxnWrapper, _ dbi.SQLGenerator, _ *Settings) error {
	if c.file == nil || c.sw == nil {
		return fmt.Errorf("xlsx export: ConsumeBatch called before Begin")
	}
	for _, row := range rows {
		if len(row) > maxExcelColumns {
			return fmt.Errorf("xlsx export: row has %d columns, exceeding Excel's limit of %d", len(row), maxExcelColumns)
		}
		if c.rowNum > c.maxRowsPerSheet {
			// 达到 Excel 单表行数上限：先把当前表刷完，再续一个新 sheet（带同表头）
			if err := c.sw.Flush(); err != nil {
				return err
			}
			if err := c.startSheet(c.sheetBase); err != nil {
				return err
			}
			if err := c.writeHeader(); err != nil {
				return err
			}
		}
		cell, err := excelize.CoordinatesToCellName(1, c.rowNum)
		if err != nil {
			return err
		}
		if err := c.sw.SetRow(cell, row); err != nil {
			return err
		}
		c.rowNum++
	}
	return nil
}

func (c *XlsxConsumer) End(_ io.Writer, _ string, _ *Settings) error {
	if c.sw == nil {
		return nil
	}
	err := c.sw.Flush()
	c.sw = nil
	return err
}

// Finish 把工作簿整体写入 w 并关闭（释放 excelize 的临时文件）。
// 即使写入失败也必须 Close：临时文件与句柄由本次调用负责收尾，不能留给 GC。
func (c *XlsxConsumer) Finish(w io.Writer, _ *Settings) error {
	if c.file == nil {
		return nil
	}
	file := c.file
	// 先置空：无论成功与否都已完成关闭，兜底的 Abort 不应再碰这个工作簿
	c.file = nil
	c.sw = nil
	writeErr := file.Write(w)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

// Abort 导出中途失败、Finish 不会被调用时释放工作簿及其临时文件（幂等）。
//
// Finish 成功后 c.file 已置空，此处为空操作；Begin 之前调用同样为空操作。
func (c *XlsxConsumer) Abort() {
	c.sw = nil
	if c.file == nil {
		return
	}
	if err := c.file.Close(); err != nil {
		logx.Warnf("close xlsx export workbook on abort failed: %s", err.Error())
	}
	c.file = nil
}

// startSheet 创建当前表（或其续页）的 sheet 并初始化流式写入器
func (c *XlsxConsumer) startSheet(base string) error {
	name := c.uniqueSheetName(base)
	if c.firstSheet {
		c.firstSheet = false
		if err := c.file.SetSheetName("Sheet1", name); err != nil {
			return err
		}
	} else if _, err := c.file.NewSheet(name); err != nil {
		return err
	}
	sw, err := c.file.NewStreamWriter(name)
	if err != nil {
		return err
	}
	c.sw = sw
	c.rowNum = 1
	return nil
}

// writeHeader 写入（或续页重写）表头行；无列信息（零行结果）时不写
func (c *XlsxConsumer) writeHeader() error {
	if len(c.header) == 0 {
		return nil
	}
	cell, err := excelize.CoordinatesToCellName(1, c.rowNum)
	if err != nil {
		return err
	}
	row := make([]any, len(c.header))
	for i, name := range c.header {
		row[i] = excelize.Cell{StyleID: c.headerStyle, Value: name}
	}
	if err := c.sw.SetRow(cell, row); err != nil {
		return err
	}
	c.rowNum++
	return nil
}

// uniqueSheetName 在 base 被占用时追加 _2/_3… 后缀，并保证截断后仍不超过长度上限。
// Excel 判断工作表重名不区分大小写（excelize 也按 EqualFold 查找）：Users 与 users
// 若只按原样登记，第二张表会命中已存在的 sheet 并覆盖写入，因此统一以小写键去重
func (c *XlsxConsumer) uniqueSheetName(base string) string {
	if !c.sheetNameTaken(base) {
		c.usedSheetNames[strings.ToLower(base)] = true
		return base
	}
	for i := 2; ; i++ {
		suffix := fmt.Sprintf("_%d", i)
		prefix := truncateUTF16(base, maxExcelSheetNameUnits-len(suffix))
		candidate := prefix + suffix
		if !c.sheetNameTaken(candidate) {
			c.usedSheetNames[strings.ToLower(candidate)] = true
			return candidate
		}
	}
}

func (c *XlsxConsumer) sheetNameTaken(name string) bool {
	return c.usedSheetNames[strings.ToLower(name)]
}

// sanitizeSheetName 生成合法的工作表名：去除 Excel 禁用字符、首尾单引号，按 UTF-16 截到上限
func sanitizeSheetName(name string) string {
	name = strings.TrimSpace(name)
	var b strings.Builder
	for _, r := range name {
		switch {
		case strings.ContainsRune("[]:*?/\\", r), r < 0x20:
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	name = strings.Trim(b.String(), "'")
	name = truncateUTF16(name, maxExcelSheetNameUnits)
	name = strings.Trim(name, "'")
	if name == "" {
		return "Data"
	}
	return name
}

// truncateUTF16 按 UTF-16 码元数截断字符串（Excel 的表名长度按码元计，emoji 占 2 个）
func truncateUTF16(s string, maxUnits int) string {
	if maxUnits <= 0 {
		return ""
	}
	used := 0
	for index, r := range s {
		width := len(utf16.Encode([]rune{r}))
		if used+width > maxUnits {
			return s[:index]
		}
		used += width
	}
	return s
}

func init() {
	// XlsxConsumer 持有工作簿与流式写入器状态，每次获取需创建新实例
	RegisterFactory("xlsx", func() Consumer {
		return &XlsxConsumer{}
	})
}
