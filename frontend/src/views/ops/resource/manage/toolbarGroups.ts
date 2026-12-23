import type { ResourceAction } from '../contracts';

/**
 * 工具条动作分组（纯函数，可脱离组件单测）。
 *
 * 规则：
 * - 未声明 `group` 的动作留在工具条上（常驻）；
 * - 声明了 `group` 的按 `group.id` 聚合，组顺序 = 该组首个动作的出现顺序，组内顺序 = 声明顺序；
 * - 不可见（权限不足或 `show()` 为假）的动作在任何一侧都不出现，因此分组也不会为它开位。
 *
 * 公共层不认识任何资源类型：分组信息是动作自带的声明，新增一类工具只要带上 `group` 就自动成组。
 */
export interface ToolbarActionGroup {
    id: string;
    labelKey: string;
    icon?: string;
    actions: ResourceAction[];
}

export interface ToolbarLayout {
    inline: ResourceAction[];
    groups: ToolbarActionGroup[];
}

export function layoutToolbarActions(
    actions: readonly ResourceAction[],
    isVisible: (action: ResourceAction) => boolean = () => true
): ToolbarLayout {
    const inline: ResourceAction[] = [];
    const groups: ToolbarActionGroup[] = [];

    for (const action of actions) {
        if (!isVisible(action)) {
            continue;
        }
        const group = action.group;
        if (!group) {
            inline.push(action);
            continue;
        }
        const bucket = groups.find((g) => g.id === group.id);
        if (bucket) {
            bucket.actions.push(action);
        } else {
            groups.push({ id: group.id, labelKey: group.labelKey, icon: group.icon, actions: [action] });
        }
    }

    return { inline, groups };
}
