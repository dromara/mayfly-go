import { ResourceTypeEnum } from '@/common/commonEnum';
import { registerCommand, registerContributor, registerMenu, type TreeCommandCtx } from '@/views/ops/resource';
import { encodeNodePath } from '@/views/ops/resource';
import { defineResourceConfig } from '@/views/ops/resource';
import { createResourceOpTab } from '@/views/ops/resource';
import { listSortedResourcesByTag } from '@/views/ops/resource';
import type { ResourceAction } from '@/views/ops/resource';
import type { ResourceVO } from '@/views/ops/resource';
import { defineAsyncComponent } from 'vue';

const ContainerOp = defineAsyncComponent(() => import('./ContainerOp.vue'));

const Icon = {
    name: ResourceTypeEnum.Container.extra.icon,
    color: ResourceTypeEnum.Container.extra.iconColor,
};

const getContainerOpTab = async (container: Record<string, unknown>, nodeKey?: string | number) => {
    const tabKey = `${container.code}`;
    return await createResourceOpTab({
        key: tabKey,
        nodeKey,
        name: container.name as string,
        component: ContainerOp,
        componentProps: {
            containerCode: container.code as string,
            tabKey,
        },
        tabComponentProps: { icon: Icon },
    });
};

/**
 * ContainerOp tab 组件对外方法契约（与 ContainerOp.vue 的 defineExpose 通过 satisfies 双向校验）
 */
export interface ContainerOpTabApi {
    init: (code: string) => void;
}

const getContainerOpTabCompInst = async (container: Record<string, unknown>, nodeKey?: string | number): Promise<ContainerOpTabApi | undefined> => {
    return (await getContainerOpTab(container, nodeKey)).componentInstance as ContainerOpTabApi | undefined;
};

/**
 * docker 资源树节点 kind 常量
 */
export const ContainerKind = 'container';

/** 容器节点 path 段 */
export const containerNodePath = (code: string) => [{ kind: ContainerKind, code }];

/** 容器节点 key（path 编码） */
export const containerNodeKey = (code: string) => encodeNodePath(containerNodePath(code));

// 容器节点单击：打开容器操作 tab
registerCommand({
    id: 'container.open',
    txt: '',
    handler: async (ctx: TreeCommandCtx) => {
        const container = ctx.node.params ?? {};
        const compRef = await getContainerOpTabCompInst(container, ctx.node.key);
        compRef?.init?.(container.code as string);
    },
});

registerMenu({ command: 'container.open', kinds: [ContainerKind], trigger: 'click' });

// 容器节点（叶子）：loadRoots 列出标签下容器；容器本身即操作目标，选择场景可选
registerContributor({
    kind: ContainerKind,
    resourceType: ResourceTypeEnum.Container.value,
    selectable: true,
    icon: Icon,
    locateCode: (node) => node.params.code as string,
    loadRoots: async (tagPath) => {
        const list = await listSortedResourcesByTag(ResourceTypeEnum.Container.value, tagPath ?? '');
        return list.map((x) => ({
            key: containerNodeKey(x.code),
            path: containerNodePath(x.code),
            kind: ContainerKind,
            label: x.name,
            icon: Icon,
            params: {
                code: x.code,
                name: x.name,
                variant: x.variant,
                host: x.host,
                port: x.port,
                status: x.status,
                remark: x.remark,
                tagPath: tagPath ?? '',
            },
        }));
    },
});

// ---------------------------------- 列表声明式扩展 ----------------------------------

const openRowContainerOp = (row: ResourceVO) => {
    void getContainerOpTab({ code: row.code, name: row.name }).catch(() => undefined);
};

const containerRowActions: ResourceAction[] = [
    {
        key: 'containerOp',
        labelKey: 'resource.dataOp',
        perm: 'container',
        scope: 'workspace',
        handler: ({ row }) => row && openRowContainerOp(row),
    },
];

export default defineResourceConfig({
    order: 1.5,
    resourceType: ResourceTypeEnum.Container.value,
    list: {
        rowActions: containerRowActions,
    },
});
