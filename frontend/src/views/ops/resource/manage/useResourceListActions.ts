import { computed, type ComputedRef } from 'vue';
import { useRoute } from 'vue-router';
import { hasPerm } from '@/components/auth/auth';
import type { ActionItem } from '@/components/data-table';
import type { ResourceAction, ResourceTarget } from '../contracts';
import { allResourceOpTabs, openResourceWorkspace, RESOURCE_OP_PATH } from '../op/resourceOp';
import type { ResourceVO } from '../types';

export interface ResourceListActionsDeps {
    selectedType: ComputedRef<number>;
    selectedRows: ComputedRef<ResourceVO[]>;
    rowActions: ComputedRef<ResourceAction[]>;
    canSaveType: (type: number) => boolean;
    canDeleteType: (type: number) => boolean;
    reload: () => Promise<void>;
    openDetail: (row: ResourceVO) => void;
    openEdit: (row: ResourceVO) => void;
    onDelete: (row: ResourceVO) => void;
}

/**
 * 统一资源列表的动作装配：
 *
 * - 行内动作唯一性（公共「详情/编辑/删除」恒在首位，模块重复 key 丢弃并 DEV 告警）；
 * - 工具条/行内动作的权限与 show 门控；
 * - 动作目标解析与工作区跳转（`openResourceWorkspace` 单一真源，先跳转定位再执行 handler）。
 *
 * 纯编排逻辑；页面只负责组合与模板渲染。
 */
export function useResourceListActions(deps: ResourceListActionsDeps) {
    const route = useRoute();

    const actionVisible = (action: ResourceAction): boolean => {
        if (action.perm && !hasPerm(action.perm)) {
            return false;
        }
        return action.show ? action.show() : true;
    };

    /**
     * 解析动作的操作目标：只在「无歧义」时替用户决定（模块只报候选，选择规则收在这一处）。
     *
     * - 恰好 1 个候选 → 带着目标精确直达（定位到那一层并执行 handler）
     * - 0 个 / 多个 / 候选取不到（needs 抛错，如 mongo 的库要连服务端）→ 返回 null：
     *   workspace 动作只跳转定位到资源节点，**不执行 handler**（树上展开就是库/账号列表，让用户自己点）；
     *   非 workspace（浮层/新窗口）动作不应声明 needs（无法定位兜底，会静默无响应）。
     */
    const resolveTarget = async (action: ResourceAction, row?: ResourceVO): Promise<ResourceTarget | null> => {
        if (!action.needs || !row) {
            return null;
        }
        let candidates: ResourceTarget[];
        try {
            candidates = await action.needs(row);
        } catch (e) {
            if (import.meta.env.DEV) {
                console.warn(`[resource] 动作 ${action.key} 的目标候选取不到，停在资源节点:`, e);
            }
            return null;
        }
        // 有歧义就不替用户选（含 0 个：没配凭证/没建库时跳过去正是让他去配）
        return candidates.length === 1 ? candidates[0] : null;
    };

    const runAction = async (action: ResourceAction, row?: ResourceVO) => {
        try {
            const target = await resolveTarget(action, row);
            // 工作区类动作（终端/文件/数据操作）先跳转并定位，再执行 handler：顺序反了会导致
            // handler 先连一次目标（凭证坏了就抛错，人被留在原地只看到 toast），且页签建好了却没容器渲染。
            // 跳转复用首页资源卡那条链路 openResourceWorkspace。
            const locates = () => openResourceWorkspace(target?.codePath ?? row?.tags?.[0], target?.path);
            if (action.scope === 'workspace' && route.path !== RESOURCE_OP_PATH) {
                await locates();
            }
            // 目标有歧义：仅工作区动作到资源节点为止，剩下「选哪个库/账号」由用户在工作区树上决定。
            // 非 workspace（浮层/新窗口）动作没有定位兜底，若在这里 return 会静默无响应，
            // 故只拦 workspace；非 workspace 动作本就不应声明 needs（DEV 告警兜底）。
            if (action.scope === 'workspace' && action.needs && !target) {
                return;
            }
            if (action.scope !== 'workspace' && action.needs && import.meta.env.DEV) {
                console.warn(`[resource] 非 workspace 动作 ${action.key} 不应声明 needs（无定位兜底，忽略目标）`);
            }
            // 类型取「行的类型」：跨类型视图下 selectedType 是 0，handler 依赖它会拿到空类型
            const tabsBefore = allResourceOpTabs.size;
            await action.handler?.({
                type: row?.type ?? deps.selectedType.value,
                row,
                rows: deps.selectedRows.value,
                reload: deps.reload,
                target: target ?? undefined,
            });
            // 声明漏标兜底：DEV 显式告警（静默无反馈比多写一个字段更难查），生产仍把人带过去
            if (action.scope !== 'workspace' && allResourceOpTabs.size > tabsBefore && route.path !== RESOURCE_OP_PATH) {
                if (import.meta.env.DEV) {
                    console.warn(`[resource] 动作 ${action.key} 新建了工作区页签却没声明 scope: 'workspace'`);
                }
                await locates();
            }
        } catch (e) {
            // 点击事件回调不得抛成未处理 rejection；失败原因在各自 handler 内已 toast
            if (import.meta.env.DEV) {
                console.warn(`[resource] 动作 ${action.key} 执行失败:`, e);
            }
        }
    };

    /** 行内操作：详情（只读）/ 编辑 / 删除按行类型权限显隐，运行期入口仅在选中单一类型时追加 */
    const actionItems = computed<ActionItem<ResourceVO>[]>(() => {
        const items: ActionItem<ResourceVO>[] = [
            { key: 'detail', label: 'common.detail', type: 'primary', onClick: (row) => deps.openDetail(row) },
            { key: 'edit', label: 'common.edit', type: 'primary', show: (row) => deps.canSaveType(row.type), onClick: (row) => deps.openEdit(row) },
            { key: 'del', label: 'common.delete', type: 'danger', show: (row) => deps.canDeleteType(row.type), onClick: (row) => deps.onDelete(row) },
        ];
        // 公共动作（详情/编辑/删除）恒在首位且唯一：模块若再声明同 key 动作会被跳过，
        // 否则行内会出现两个「详情」入口
        const used = new Set(items.map((item) => item.key));
        for (const action of deps.rowActions.value) {
            if (action.perm && !hasPerm(action.perm)) {
                continue;
            }
            if (used.has(action.key)) {
                if (import.meta.env.DEV) {
                    console.warn(`[resource] 行内动作 key 与公共动作重复，已忽略: ${action.key}`);
                }
                continue;
            }
            used.add(action.key);
            items.push({
                key: action.key,
                label: action.labelKey,
                type: action.type === 'danger' ? 'danger' : action.type === 'default' ? undefined : action.type,
                show: action.show ? (row: ResourceVO) => !!action.show!(row) : undefined,
                disabled: action.disabled ? (row: ResourceVO) => !!action.disabled!(row) : undefined,
                onClick: (row) => {
                    void runAction(action, row);
                },
            });
        }
        return items;
    });

    return { actionVisible, resolveTarget, runAction, actionItems };
}
