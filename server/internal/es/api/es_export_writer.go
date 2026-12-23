package api

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// streamWriter defines the interface for streaming export data to disk.
// Each batch of hits is written immediately without accumulating in memory.
type streamWriter interface {
	WriteBatch(hits []map[string]any) error
	Close() error
	// Files returns all output file paths created by the writer.
	// CSV may produce multiple files when row count exceeds maxRowsPerFile.
	Files() []string
}

// ---- CSV stream writer ----

type csvStreamWriter struct {
	file        *os.File
	writer      *csv.Writer
	fields      []string
	filePath    string // original file path (first output file)
	dir         string // directory for output files
	baseName    string // file name without extension (e.g. "myindex")
	ext         string // file extension (e.g. "csv")
	rowNum      int    // current row number (1 = header, 2+ = data)
	fileIndex   int    // current file index (1-based)
	outputFiles []string
}

func newCsvStreamWriter(filePath string, fields []string) (*csvStreamWriter, error) {
	dir := filepath.Dir(filePath)
	ext := filepath.Ext(filePath)
	baseName := strings.TrimSuffix(filepath.Base(filePath), ext)

	w := &csvStreamWriter{
		fields:   fields,
		filePath: filePath,
		dir:      dir,
		baseName: baseName,
		ext:      ext,
	}
	if err := w.addNewFile(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *csvStreamWriter) currentFileName() string {
	if w.fileIndex == 1 {
		return w.baseName + w.ext
	}
	return fmt.Sprintf("%s_%d%s", w.baseName, w.fileIndex, w.ext)
}

func (w *csvStreamWriter) addNewFile() error {
	w.fileIndex++
	newPath := filepath.Join(w.dir, w.currentFileName())
	f, err := os.Create(newPath)
	if err != nil {
		return fmt.Errorf("create csv file failed: %w", err)
	}
	// Write BOM for Excel compatibility
	if _, err := f.WriteString("\xef\xbb\xbf"); err != nil {
		f.Close()
		return fmt.Errorf("write csv bom failed: %w", err)
	}
	cw := csv.NewWriter(f)
	// Write header
	if err := cw.Write(w.fields); err != nil {
		f.Close()
		return err
	}
	w.file = f
	w.writer = cw
	w.rowNum = 2 // start from row 2 (after header)
	w.outputFiles = append(w.outputFiles, newPath)
	return nil
}

func (w *csvStreamWriter) WriteBatch(hits []map[string]any) error {
	for _, hit := range hits {
		// Check if current file is full, switch to a new file
		if w.rowNum > maxRowsPerFile {
			w.writer.Flush()
			if err := w.writer.Error(); err != nil {
				w.file.Close()
				return err
			}
			w.file.Close()
			if err := w.addNewFile(); err != nil {
				return err
			}
		}
		row := make([]string, len(w.fields))
		for j, field := range w.fields {
			row[j] = formatValue(hit[field])
		}
		if err := w.writer.Write(row); err != nil {
			return err
		}
		w.rowNum++
	}
	return nil
}

func (w *csvStreamWriter) Close() error {
	w.writer.Flush()
	if err := w.writer.Error(); err != nil {
		w.file.Close()
		return err
	}
	return w.file.Close()
}

func (w *csvStreamWriter) Files() []string {
	return w.outputFiles
}

// ---- JSON stream writer ----

type jsonStreamWriter struct {
	file     *os.File
	buf      *bufio.Writer
	filePath string
	first    bool
}

func newJsonStreamWriter(filePath string) (*jsonStreamWriter, error) {
	f, err := os.Create(filePath)
	if err != nil {
		return nil, fmt.Errorf("create json file failed: %w", err)
	}
	buf := bufio.NewWriterSize(f, 64*1024)
	if _, err := buf.WriteString("[\n"); err != nil {
		f.Close()
		return nil, err
	}
	return &jsonStreamWriter{file: f, buf: buf, filePath: filePath, first: true}, nil
}

func (w *jsonStreamWriter) WriteBatch(hits []map[string]any) error {
	// Build entire batch into buffer, then flush once
	for _, hit := range hits {
		if !w.first {
			w.buf.WriteString(",\n")
		}
		w.first = false
		w.buf.WriteString("  ")
		b, err := json.Marshal(hit)
		if err != nil {
			return err
		}
		w.buf.Write(b)
	}
	return w.buf.Flush()
}

func (w *jsonStreamWriter) Close() error {
	if _, err := w.buf.WriteString("\n]\n"); err != nil {
		w.file.Close()
		return err
	}
	if err := w.buf.Flush(); err != nil {
		w.file.Close()
		return err
	}
	return w.file.Close()
}

func (w *jsonStreamWriter) Files() []string {
	return []string{w.filePath}
}

// ---- Excel stream writer (excelize StreamWriter) ----

// Max rows per file/sheet (including header row).
// Applies to both Excel (new sheet) and CSV (new file).
const maxRowsPerFile = 1000000

type excelStreamWriter struct {
	file         *excelize.File
	streamWriter *excelize.StreamWriter
	sheetIndex   int
	fields       []string
	rowNum       int
	headerStyle  int
}

func newExcelStreamWriter(filePath string, fields []string) (*excelStreamWriter, error) {
	f := excelize.NewFile()

	// Header style
	headerStyle, err := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true},
	})
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("create excel header style failed: %w", err)
	}

	w := &excelStreamWriter{file: f, sheetIndex: 0, fields: fields, headerStyle: headerStyle}
	if err := w.addNewSheet(); err != nil {
		f.Close()
		return nil, err
	}
	// Delete the default "Sheet1" AFTER creating "Data" sheet.
	// DeleteSheet is a no-op when SheetCount==1, so we must create
	// a new sheet first to bring the count to 2.
	if err := f.DeleteSheet("Sheet1"); err != nil {
		f.Close()
		return nil, fmt.Errorf("delete default excel sheet failed: %w", err)
	}
	return w, nil
}

func (w *excelStreamWriter) sheetName() string {
	if w.sheetIndex == 1 {
		return "Data"
	}
	return fmt.Sprintf("Data_%d", w.sheetIndex)
}

func (w *excelStreamWriter) addNewSheet() error {
	w.sheetIndex++
	name := w.sheetName()
	index, err := w.file.NewSheet(name)
	if err != nil {
		return fmt.Errorf("create excel sheet %s failed: %w", name, err)
	}
	w.file.SetActiveSheet(index)

	sw, err := w.file.NewStreamWriter(name)
	if err != nil {
		return fmt.Errorf("create excel stream writer failed: %w", err)
	}

	// Write header row with bold style via StreamWriter's StyledCell
	headerRow := make([]any, len(w.fields))
	for i, field := range w.fields {
		headerRow[i] = excelize.Cell{StyleID: w.headerStyle, Value: field}
	}
	if err := sw.SetRow("A1", headerRow); err != nil {
		sw.Flush()
		return err
	}
	w.streamWriter = sw
	w.rowNum = 2 // start from row 2 (after header)
	return nil
}

func (w *excelStreamWriter) WriteBatch(hits []map[string]any) error {
	for _, hit := range hits {
		// Check if current sheet is full, switch to a new sheet
		if w.rowNum > maxRowsPerFile {
			if err := w.streamWriter.Flush(); err != nil {
				return err
			}
			if err := w.addNewSheet(); err != nil {
				return err
			}
		}
		row := make([]any, len(w.fields))
		for j, field := range w.fields {
			row[j] = formatValue(hit[field])
		}
		cellName, err := excelize.CoordinatesToCellName(1, w.rowNum)
		if err != nil {
			return err
		}
		if err := w.streamWriter.SetRow(cellName, row); err != nil {
			return err
		}
		w.rowNum++
	}
	return nil
}

func (w *excelStreamWriter) Close() error {
	if err := w.streamWriter.Flush(); err != nil {
		w.file.Close()
		return err
	}
	return w.file.Close()
}

func newStreamWriter(exportType, filePath string, fields []string) (streamWriter, error) {
	switch exportType {
	case "csv":
		return newCsvStreamWriter(filePath, fields)
	case "excel":
		sw, err := newExcelStreamWriter(filePath, fields)
		if err != nil {
			return nil, err
		}
		// Override close to save to specific path
		return &excelStreamWriterCloser{sw: sw, filePath: filePath}, nil
	case "json":
		return newJsonStreamWriter(filePath)
	default:
		return nil, fmt.Errorf("unsupported export type: %s", exportType)
	}
}

// excelStreamWriterCloser wraps excelStreamWriter to save to the correct path
type excelStreamWriterCloser struct {
	sw       *excelStreamWriter
	filePath string
}

func (c *excelStreamWriterCloser) WriteBatch(hits []map[string]any) error {
	return c.sw.WriteBatch(hits)
}

func (c *excelStreamWriterCloser) Close() error {
	if err := c.sw.streamWriter.Flush(); err != nil {
		c.sw.file.Close()
		return err
	}
	saveErr := c.sw.file.SaveAs(c.filePath)
	// Always close to release temp files created by bufferedWriter
	c.sw.file.Close()
	return saveErr
}

func (c *excelStreamWriterCloser) Files() []string {
	return []string{c.filePath}
}

func exportTypeExt(exportType string) string {
	switch exportType {
	case "excel":
		return "xlsx"
	default:
		return exportType
	}
}

// formatValue converts any ES field value to its string representation.
// Uses strconv for numbers which is significantly faster than fmt.Sprintf.
func formatValue(val any) string {
	if val == nil {
		return ""
	}
	switch v := val.(type) {
	case string:
		return v
	case float64:
		if v == float64(int64(v)) {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'g', -1, 64)
	case bool:
		if v {
			return "true"
		}
		return "false"
	case json.Number:
		return v.String()
	default:
		b, _ := json.Marshal(v)
		return string(b)
	}
}
