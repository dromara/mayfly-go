import type { editor } from 'monaco-editor';
import { getDialectCapabilities, type DbDialect } from '../../dialect';
import { getCurrentStatement, splitSqlStatements } from '../utils/sqlParser';

/** 编辑器选区优先取 SQL；无选中时取光标所在语句，按方言切割语义拆分多条 */
export function extractSelectedSql(monacoEditor: editor.IStandaloneCodeEditor | null, dialect: DbDialect): string[] {
    const model = monacoEditor?.getModel();
    // 编辑器还没初始化
    if (!monacoEditor || !model) {
        return [];
    }

    // 按方言切割语义，感知反引号/#注释/dollar-quote/字符串转义中的分号（切割错误会导致执行错误SQL）
    const splitOpts = getDialectCapabilities(dialect).sqlSplitOptions;

    // 选择选中的sql（去掉前导空白），有内容则按方言拆分为多条返回
    const selection = monacoEditor.getSelection();
    const selectedSql = selection ? model.getValueInRange(selection).replace(/^\s*/, '') : '';
    if (selectedSql.trim()) {
        return splitSqlStatements(selectedSql, ';', splitOpts).map((x) => x.text);
    }

    // 没有选中任何内容时，自动选择当前光标所在的SQL语句行
    const currentPosition = monacoEditor.getPosition();
    if (currentPosition) {
        const fullSql = model.getValue();
        const sqlStatement = getCurrentStatement(fullSql, currentPosition, model, splitOpts);
        if (sqlStatement) {
            return [sqlStatement];
        }
    }

    return [];
}

/**
 * 获取编辑器内的全部 SQL 语句：忽略选区与光标，按方言切割语义拆分为多条。
 * 供「执行全部」使用，与 extractSelectedSql（选区优先、否则光标所在单条）互补。
 */
export function extractAllSql(monacoEditor: editor.IStandaloneCodeEditor | null, dialect: DbDialect): string[] {
    const model = monacoEditor?.getModel();
    // 编辑器还没初始化
    if (!model) {
        return [];
    }

    // 按方言切割语义，感知反引号/#注释/dollar-quote/字符串转义中的分号（切割错误会导致执行错误SQL）
    const splitOpts = getDialectCapabilities(dialect).sqlSplitOptions;
    const fullSql = model.getValue();
    if (!fullSql.trim()) {
        return [];
    }
    return splitSqlStatements(fullSql, ';', splitOpts).map((x) => x.text);
}
