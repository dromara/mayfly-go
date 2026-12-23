import { fuzzyMatchField } from '@/common/utils/string';
import type { TableColumnDef } from '../../types';
import { getOperatorDef, type TableFilterCondition } from './filterModel';

/** 列清单按关键字过滤（列名/注释模糊匹配；空关键字返回原清单引用） */
export function filterColumnList(searchKey: string, columns: TableColumnDef[]): TableColumnDef[] {
    if (!searchKey) {
        return columns;
    }
    return fuzzyMatchField(
        searchKey,
        columns,
        (x: TableColumnDef) => x.columnName,
        (x: TableColumnDef) => x.columnComment
    );
}

/** 生效条件 chip 文案：`列 操作符 值`（操作符/值形态取构建器同一份声明） */
export function filterChipText(cond: TableFilterCondition, translate: (key: string) => string): string {
    const def = getOperatorDef(cond.operator);
    const operator = def?.symbol ?? translate(def?.labelKey ?? '');
    const value =
        def?.valueKind === 'range'
            ? `${cond.value} ~ ${cond.value2}`
            : def?.valueKind === 'multi'
              ? cond.inValues.join(', ')
              : def?.valueKind === 'single'
                ? cond.value
                : '';
    return value ? `${cond.columnName} ${operator} ${value}` : `${cond.columnName} ${operator}`;
}
