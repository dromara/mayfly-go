import { ResourceTypeEnum } from '@/common/commonEnum';
import { registerCommand, registerContributor, registerMenu, type TreeCommandCtx } from '@/views/ops/resource';
import { encodeNodePath } from '@/views/ops/resource';
import { defineResourceConfig } from '@/views/ops/resource';
import { createResourceOpTab } from '@/views/ops/resource';
import { listSortedResourcesByTag } from '@/views/ops/resource';
import type { ResourceAction } from '@/views/ops/resource';
import type { ResourceVO } from '@/views/ops/resource';
import { defineAsyncComponent } from 'vue';

export const KafkaIcon = {
    name: ResourceTypeEnum.MqKafka.extra.icon,
    color: ResourceTypeEnum.MqKafka.extra.iconColor,
};

const KafkaOp = defineAsyncComponent(() => import('./KafkaOp.vue'));

const NodeKafka = defineAsyncComponent(() => import('./NodeKafka.vue'));

/**
 * kafka 资源树节点 kind 常量
 */
export const KafkaKind = 'kafka';

/** kafka 集群根节点 path 段 */
export const kafkaNodePath = (code: string) => [{ kind: KafkaKind, code }];

/** kafka 集群根节点 key（path 编码） */
export const kafkaNodeKey = (code: string) => encodeNodePath(kafkaNodePath(code));

const getKafkaOpTab = async (kafka: Record<string, unknown>, nodeKey?: string | number) => {
    const tabKey = `kafka.${kafka.code}`;
    return await createResourceOpTab({
        key: tabKey,
        nodeKey,
        name: kafka.name as string,
        component: KafkaOp,
        componentProps: {
            kafkaCode: kafka.code as string,
            tabKey,
        },
        tabComponentProps: { icon: KafkaIcon },
    });
};

const getKafkaOpTabCompInst = async (kafka: Record<string, unknown>, nodeKey?: string | number) => {
    return (await getKafkaOpTab(kafka, nodeKey)).componentInstance;
};

// kafka 节点单击：打开 kafka 操作 tab
registerCommand({
    id: 'kafka.open',
    txt: '',
    handler: async (ctx: TreeCommandCtx) => {
        const kafka = ctx.node.params ?? {};
        const compRef = await getKafkaOpTabCompInst(kafka, ctx.node.key);
        compRef?.initKafka?.(kafka);
    },
});

registerMenu({ command: 'kafka.open', kinds: [KafkaKind], trigger: 'click' });

// kafka 节点（叶子）：loadRoots 列出标签下 kafka 集群；集群本身即操作目标，选择场景可选
registerContributor({
    kind: KafkaKind,
    resourceType: ResourceTypeEnum.MqKafka.value,
    selectable: true,
    renderer: NodeKafka,
    // 节点 key 由 path 派生（kafka:<code>），定位 code 取 params.code（= 集群 code，与 path 末段一致）
    locateCode: (node) => node.params.code as string,
    loadRoots: async (tagPath) => {
        const list = await listSortedResourcesByTag(ResourceTypeEnum.MqKafka.value, tagPath ?? '');
        return list.map((x) => ({
            key: kafkaNodeKey(x.code),
            path: kafkaNodePath(x.code),
            kind: KafkaKind,
            label: x.name,
            params: {
                code: x.code,
                name: x.name,
                host: x.host,
                hosts: x.host,
                port: x.port,
                variant: x.variant,
                status: x.status,
                remark: x.remark,
                tagPath: tagPath ?? '',
            },
        }));
    },
});

// ---------------------------------- 列表声明式扩展 ----------------------------------

const openRowKafkaOp = (row: ResourceVO) => {
    getKafkaOpTab({ code: row.code, name: row.name })
        .then((tab) => tab.componentInstance?.initKafka?.({ code: row.code }))
        .catch(() => undefined);
};

const kafkaRowActions: ResourceAction[] = [
    {
        key: 'kafkaOp',
        labelKey: 'resource.dataOp',
        perm: 'mq:kafka:base',
        scope: 'workspace',
        handler: ({ row }) => row && openRowKafkaOp(row),
    },
];

export default defineResourceConfig({
    order: 6.1,
    resourceType: ResourceTypeEnum.MqKafka.value,
    list: {
        rowActions: kafkaRowActions,
    },
});
