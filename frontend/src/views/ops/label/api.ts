import Api from '@/common/Api';
import type { PageResult } from '@/types/common';
import type { LabelVO, LabelQuery, LabelForm, LabelBindingVO, LabelAutocompleteItem } from './types';

/** 标签管理 API */
export const labelApi = {
    /** 分页查询标签 */
    list: Api.newGet<PageResult<LabelVO>, LabelQuery>('/labels'),
    /** 获取所有标签键 */
    keys: Api.newGet<string[]>('/labels/keys'),
    /** 获取指定 key 的所有值 */
    values: Api.newGet<string[]>('/labels/values'),
    /** 自动补全 */
    autocomplete: Api.newGet<LabelAutocompleteItem[]>('/labels/autocomplete'),
    /** 创建标签 */
    save: Api.newPost<number, LabelForm>('/labels'),
    /** 更新标签 */
    update: Api.newPut<void, LabelForm>('/labels/{id}'),
    /** 删除标签 */
    del: Api.newDelete<void>('/labels/{id}'),
    /** 获取目标的绑定标签（targetCode：资源 code 或非资源目标的十进制 id 字符串） */
    bindings: Api.newGet<LabelBindingVO[], { targetType: string; targetCode: string }>('/labels/bindings/{targetType}/{targetCode}'),
    /** 批量填充标签绑定（类似 TagTree.FillTagInfo），返回按 targetCode 归档 */
    fillBindings: Api.newPost<Record<string, LabelBindingVO[]>, { targetType: string; targetCodes: string[] }>('/labels/bindings/fill'),
};

/**
 * 批量填充标签到列表项（类似 TagTree.FillTagInfo 模式）
 * @param targetType 目标类型（如 'alert_rule'）
 * @param items 列表项数组（需要有 id 字段）
 * @param labelField 标签字段名（默认 'labels'）
 */
export async function fillLabelsToItems<T extends { id: number }>(targetType: string, items: T[], labelField: keyof T = 'labels' as keyof T): Promise<void> {
    if (items.length === 0) return;

    const targetCodes = items.map((item) => String(item.id));
    try {
        const result = await labelApi.fillBindings.request({ targetType, targetCodes });
        // 将标签绑定转换为 JSON 字符串并填充到每个项
        for (const item of items) {
            const bindings = result?.[String(item.id)] ?? [];
            const record = item as Record<string, unknown>;
            if (bindings.length > 0) {
                const labelsObj: Record<string, string> = {};
                for (const b of bindings) {
                    labelsObj[b.labelKey] = b.labelValue;
                }
                record[String(labelField)] = JSON.stringify(labelsObj);
            } else {
                record[String(labelField)] = '';
            }
        }
    } catch (e) {
        // 标签填充失败不影响列表显示，但记录警告日志便于排查
        console.warn('[label] fillLabelsToItems failed:', e);
    }
}
