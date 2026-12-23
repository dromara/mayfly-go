import ExcelJS from 'exceljs';
import { downloadBlob } from './file';

/**
 * 导出CSV文件
 * @param filename 文件名
 * @param columns 列信息
 * @param datas 数据
 */
function escapeCsvCell(rawVal: unknown): string {
    if (rawVal === null || rawVal === undefined) {
        return '';
    }
    let val = typeof rawVal === 'string' ? rawVal.replace(/[\r\n]/g, '\\n') : String(rawVal);
    // 含逗号或双引号时整体加双引号，内部双引号翻倍转义（表头与数据同一口径）
    if (val.includes(',') || val.includes('"')) {
        val = `"${val.replace(/"/g, '""')}"`;
    }
    return val;
}

export function exportCsv(filename: string, columns: string[], datas: Record<string, unknown>[]) {
    const csvData = [columns.map(escapeCsvCell)];
    for (const data of datas) {
        csvData.push(columns.map((column) => escapeCsvCell(data[column])));
    }
    const csvString = csvData.map((row) => row.join(',')).join('\n');
    exportFile(`${filename}.csv`, csvString);
}

/**
 * 导出文件
 * @param filename 文件名
 * @param content 文件内容
 */
export function exportFile(filename: string, content: string) {
    // 加 BOM 让 Excel 正确识别 UTF-8 中文；文件类型固定 text/plain 兼容各类表格软件
    const blob = new Blob(['\uFEFF' + content], {
        type: 'text/plain;charset=utf-8',
    });
    downloadBlob(blob, filename);
}

/**
 * 计算字符串显示宽度（考虑中英文字符差异）
 * @param str 要计算的字符串
 * @returns 计算后的宽度值
 */
function getStringWidth(str: string): number {
    if (!str) return 0;

    // 统计中文字符数量（包括中文标点）
    const chineseChars = str.match(/[\u4e00-\u9fa5\u3000-\u303f\uff00-\uffef]/g);
    const chineseCount = chineseChars ? chineseChars.length : 0;

    // 英文字符数量
    const englishCount = str.length - chineseCount;

    // 中文字符按2个单位宽度计算，英文字符按1个单位宽度计算
    return chineseCount * 2 + englishCount;
}

/**
 * 导出Excel文件
 * @param filename 文件名
 * @param sheets 多个工作表数据，每个工作表包含名称、列信息和数据
 * 示例: [{name: 'Sheet1', columns: ['列1', '列2'], datas: [{col1: '值1', col2: '值2'}]}]
 */
export async function exportExcel(filename: string, sheets: { name: string; columns: string[]; datas: Record<string, unknown>[] }[]) {
    // 创建工作簿
    const workbook = new ExcelJS.Workbook();

    // 处理每个工作表
    sheets.forEach((sheet) => {
        const worksheet = workbook.addWorksheet(sheet.name);

        // 设置列宽自适应
        worksheet.columns = sheet.columns.map((col) => {
            let maxWidth = getStringWidth(col);
            const checkCount = Math.min(sheet.datas.length, 10);
            for (let i = 0; i < checkCount; i++) {
                const cellData = sheet.datas[i][col];
                const cellStr = cellData ? String(cellData) : '';
                const cellWidth = getStringWidth(cellStr);
                if (cellWidth > maxWidth) {
                    maxWidth = cellWidth;
                }
            }
            return { header: col, key: col, width: Math.min(Math.max(maxWidth + 2, 8), 80) };
        });

        // 添加数据行
        sheet.datas.forEach((row) => {
            worksheet.addRow(row);
        });
    });

    // 导出文件
    const buffer = await workbook.xlsx.writeBuffer();
    const blob = new Blob([buffer], {
        type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    });
    // 复用统一下载入口：内部创建并 revoke object URL，避免每次导出残留一个 blob 地址
    downloadBlob(blob, `${filename}.xlsx`);
}
