import { TabInfo, TabType } from '../TabInfo';

/** 表数据页签上限：超出即淘汰最早打开且无未保存内容的表数据页签 */
export const MAX_TABLE_DATA_TABS = 12;

/**
 * 挑选超限时要淘汰的表数据页签 key（按打开顺序取最早的若干）。
 *
 * 只动表数据页签：查询/表管理/会话页签里有用户写的 SQL 或正在跑的轮询，静默关掉比页签溢出更伤。
 * 激活页签与未保存页签不参与淘汰；超限量从「全部表数据页签」算、候选只从「可淘汰的」里挑
 * （把排除项写进限额会让实际上限变成 max + 1）。
 */
export function pickTableTabsToEvict(tabs: Iterable<TabInfo>, activeKey: string, max = MAX_TABLE_DATA_TABS): string[] {
    const tableTabs = [...tabs].filter((tab) => tab.type === TabType.TableData);
    const overflow = tableTabs.length - max;
    if (overflow <= 0) {
        return [];
    }
    return tableTabs
        .filter((tab) => !tab.dirty && tab.key !== activeKey)
        .slice(0, overflow)
        .map((tab) => tab.key);
}

/**
 * 同名表页签的标签消歧：同一库的多个 schema 分支下裸表名会撞车，重名表统一加上 schema 前缀；
 * 无 schema 层的方言不处理，且两边同时加前缀、不留不对称形态。
 */
export function disambiguateTableTabLabels(tabs: Iterable<TabInfo>): void {
    const tableTabs = [...tabs].filter((tab) => tab.type === TabType.TableData);
    const nameCount = new Map<string, number>();
    for (const tab of tableTabs) {
        const name = String(tab.params.table ?? '');
        nameCount.set(name, (nameCount.get(name) ?? 0) + 1);
    }
    for (const tab of tableTabs) {
        const name = String(tab.params.table ?? '');
        const schema = tab.db.includes('/') ? tab.db.slice(tab.db.indexOf('/') + 1) : '';
        tab.label = nameCount.get(name)! > 1 && schema ? `${schema}.${name}` : name;
    }
}

/** 含未保存 SQL 的页签 key 集合（#label 插槽按 key 回查业务态，不在模板里对通用 TabItem 做类型断言） */
export function dirtyTabKeySet(tabs: Iterable<TabInfo>): Set<string> {
    return new Set([...tabs].filter((tab) => tab.dirty).map((tab) => tab.key));
}
