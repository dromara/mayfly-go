export interface TabCloseBatchDeps {
    /** 这一批 keys 中未保存 SQL 的页签数 */
    dirtyCountOf: (keys: string[]) => number;
    /** 确认是否关闭（用户否决则一个都不关） */
    confirmDirtyClose: (count: number) => Promise<boolean> | boolean;
    /** 关闭单个页签，返回是否触发了激活项切换 */
    closeTab: (key: string) => boolean;
    /** 激活项发生切换后的副作用 */
    onTabChanged: () => void;
    /** 一批关闭完成后的收尾（如恢复同名表标签消歧） */
    afterClose?: () => void;
}

export interface TabCloseBatch {
    closeTabKeys: (keys: string[]) => Promise<void>;
    /** 页签条的回调入口：同一轮里的多次关闭收拢成一批，只弹一次确认 */
    onRemoveTab: (key: string) => void;
}

/**
 * 页签批量关闭编排：本批含未保存 SQL 时只问一次，否决则一个都不关；
 * 同一轮多次 close 收拢成一批，避免右键「关闭其它/右侧/全部」连环弹框。
 */
export function createTabCloseBatch(deps: TabCloseBatchDeps): TabCloseBatch {
    const closeTabKeys = async (keys: string[]) => {
        const dirtyCount = deps.dirtyCountOf(keys);
        if (dirtyCount && !(await deps.confirmDirtyClose(dirtyCount))) {
            return;
        }
        keys.forEach((key) => {
            if (deps.closeTab(key)) {
                deps.onTabChanged();
            }
        });
        deps.afterClose?.();
    };

    let pendingCloseKeys: string[] = [];
    let closeBatchScheduled = false;
    const onRemoveTab = (targetName: string) => {
        pendingCloseKeys.push(targetName);
        if (closeBatchScheduled) {
            return;
        }
        closeBatchScheduled = true;
        queueMicrotask(() => {
            closeBatchScheduled = false;
            const keys = [...new Set(pendingCloseKeys)];
            pendingCloseKeys = [];
            // 确认弹框等异步环节失败不应成为未处理的 Promise rejection（页签保持原样即可）
            void closeTabKeys(keys).catch(() => undefined);
        });
    };

    return { closeTabKeys, onRemoveTab };
}
