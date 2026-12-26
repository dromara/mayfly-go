import { TableColumn } from '@/components/data-table';
import type { ResourceAttrDef } from '../types';

type Translate = (key: string) => string;

/** 能力徽章：四个是/否列合并成一列，未开启的不渲染（满屏「否」是噪音） */
export function attrFlagsOf(row: ResourceAttrDef, t: Translate): string[] {
    const out: string[] = [];
    if (row.required) {
        out.push(t('resource.attr.required'));
    }
    if (row.uniqueAttr) {
        out.push(t('resource.attr.uniqueAttr'));
    }
    if (row.searchable) {
        out.push(t('resource.attr.searchable'));
    }
    if (row.listVisible) {
        out.push(t('resource.attr.listVisible'));
    }
    return out;
}

export interface AttrColumnDeps {
    t: Translate;
    dataTypeLabel: (dt: string) => string;
    resourceTypeLabel: (type: number) => string;
    isBlocked: () => boolean;
    onEdit: (row: ResourceAttrDef) => void;
    onDelete: (row: ResourceAttrDef) => void;
}

/** 列声明：展示归属类型与能力徽章；操作列由 DataTable 行内操作统一渲染 */
export function buildAttrColumns(deps: AttrColumnDeps): TableColumn[] {
    return [
        TableColumn.new('resourceType', 'resource.attr.resourceType').setFormatFunc((row: ResourceAttrDef) =>
            deps.resourceTypeLabel(row.resourceType)
        ),
        TableColumn.new('attrKey', 'resource.attr.attrKey'),
        TableColumn.new('label', 'resource.attr.label'),
        TableColumn.new('dataType', 'resource.attr.dataType')
            .isSlot('dataType')
            .setSlotText<ResourceAttrDef>((row) => deps.dataTypeLabel(row.dataType)),
        TableColumn.new('flags', 'resource.attr.flags')
            .isSlot('flags')
            .setSlotText<ResourceAttrDef>((row) => attrFlagsOf(row, deps.t).join(' ')),
        TableColumn.new('groupKey', 'resource.attr.groupKey'),
        TableColumn.new('sort', 'resource.attr.sort').alignCenter(),
        TableColumn.new('description', 'resource.attr.description'),
        TableColumn.new('action', 'common.operation')
            .fixedRight()
            .alignCenter()
            .setActions<ResourceAttrDef>([
                {
                    key: 'edit',
                    label: 'common.edit',
                    type: 'primary',
                    perm: 'resource:attr:save',
                    disabled: () => deps.isBlocked(),
                    onClick: (row) => deps.onEdit(row),
                },
                {
                    key: 'del',
                    label: 'common.delete',
                    type: 'danger',
                    perm: 'resource:attr:del',
                    disabled: () => deps.isBlocked(),
                    onClick: (row) => deps.onDelete(row),
                },
            ]),
    ];
}
