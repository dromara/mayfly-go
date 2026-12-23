<template>
    <ResourceSelect
        :key="hydrationKey"
        v-bind="$attrs"
        class="db-select-tree"
        v-model="selectNode"
        @change="changeNode"
        :resource-type="ResourceTypeEnum.Db.value"
        :leaf-kinds="databaseOnly ? [DbKind] : [DbSchemaKind]"
        :cache-data="cacheData"
        :transform-node="transformNode"
    >
        <template #iconPrefix>
            <SvgIcon class="shrink-0" v-if="dbType && getDbDialect(dbType)" :name="getDbDialect(dbType).getInfo().icon" :size="16" />
            <!-- 折叠交给组件按容器实际宽度自适应：放得下全段展示，放不下才收前置段（悬浮「…」可见段名） -->
            <span class="db-select-path">
                <TagCodePath auto-fold :code="dbCode ?? ''" />
            </span>
        </template>
    </ResourceSelect>
</template>

<script setup lang="ts">
import { ResourceTypeEnum } from '@/common/commonEnum';
import { getDbDialect, getDialectCapabilities } from '@/views/ops/db/dialect';
import { DbKind, DbSchemaKind, buildDbNodeKey, buildDbResourceNodeKey, dbNodeParams } from '@/views/ops/db/resource/helpers';
import type { TreeNodeData } from '@/views/ops/resource';
import { ResourceSelect } from '@/views/ops/resource/ui';
import { TagCodePath } from '@/views/ops/component/ui';
import { dbApi } from '@/views/ops/db/api';
import type { DbNodeParams } from '@/views/ops/db/types';
import { computed, ref, watch } from 'vue';

const props = defineProps<{
    /** 外部已解析的真实树节点 key，提供时跳过按 dbCode 回查 */
    nodeKey?: string;
    /** 外部已解析的节点显示名 */
    nodeLabel?: string;
    /** 只允许选择数据库节点，不继续下钻 schema */
    databaseOnly?: boolean;
}>();

// 资源 code 是选择器的唯一身份与展示状态：树节点直接提供，外部 dbCode 回填时异步补齐实例编码
const dbCode = defineModel<string>('dbCode');
const instName = defineModel<string>('instName');
const dbName = defineModel<string>('dbName');
const tagPath = defineModel<string>('tagPath');
const dbType = defineModel<string>('dbType');
// 可选：选中库节点后由 db 记录回填的实例编码（如脱敏列标签按实例维度存储）
const instanceCode = defineModel<string | undefined>('instanceCode');

const selectedNodeKey = ref<string>();
const selectedNodeLabel = ref('');
const hydrationKey = ref(0);
const syncedDbCode = ref<string>();
let dbLookupSeq = 0;
let dbCodeInitialized = false;

// 编辑回填时树节点尚未懒加载，用缓存项保证选择器能显示库名并渲染清除按钮。
const cacheData = computed(() =>
    selectedNodeKey.value && selectedNodeLabel.value ? [{ key: selectedNodeKey.value, label: selectedNodeLabel.value }] : []
);

const emits = defineEmits<{
    /** 选中库/表节点，回传节点参数 */
    selectDb: [params: DbNodeParams];
}>();

const clearSelection = () => {
    dbLookupSeq++;
    dbCode.value = '';
    instName.value = '';
    dbName.value = '';
    tagPath.value = '';
    dbType.value = '';
    instanceCode.value = undefined;
    selectedNodeKey.value = undefined;
    selectedNodeLabel.value = '';
    syncedDbCode.value = undefined;
};

const selectNode = computed({
    get: () => selectedNodeKey.value,
    set: (value) => {
        selectedNodeKey.value = value || undefined;
        if (!value) {
            clearSelection();
        }
    },
});

watch(
    () => [dbCode.value, props.nodeKey, props.nodeLabel] as const,
    async ([val]) => {
        const seq = ++dbLookupSeq;
        const initial = !dbCodeInitialized;
        dbCodeInitialized = true;
        if (!val) {
            // 首次挂载可能早于宿主异步回填；此时不能把外部传入的实例/库名当旧选择清掉。
            if (!initial) clearSelection();
            return;
        }
        // 外部已给出真实节点 key 时直接水合，避免二次请求和记录名/物理库名错配。
        if (props.nodeKey) {
            hydrationKey.value++;
            syncedDbCode.value = val;
            selectedNodeKey.value = props.nodeKey;
            selectedNodeLabel.value = props.nodeLabel || dbName.value || '';
            return;
        }
        // 树选择已同步完整节点信息，不再按 code 重复请求。
        if (syncedDbCode.value === val) {
            return;
        }

        // 外部切换 dbCode 时先清掉旧缓存，避免异步回查期间显示上一个库。
        syncedDbCode.value = undefined;
        selectedNodeKey.value = undefined;
        selectedNodeLabel.value = '';
        try {
            const dbRes = await dbApi.dbs.request({ code: val });
            if (seq !== dbLookupSeq || dbCode.value !== val) return;
            const db = dbRes.list?.[0];
            if (!db) return;

            instanceCode.value = db.instanceCode;
            if (db.instanceCode) {
                if (dbName.value) {
                    // dbName 是宿主保存的物理库/schema 身份，不能被资源记录名覆盖。
                    selectedNodeKey.value = buildDbNodeKey(db.instanceCode, db.code, dbName.value);
                    selectedNodeLabel.value = dbName.value.split('/').at(-1) || dbName.value;
                } else {
                    // 缺少物理库位时只水合资源节点，不把资源记录名伪装成物理库名。
                    selectedNodeKey.value = buildDbResourceNodeKey(db.instanceCode, db.code);
                    selectedNodeLabel.value = db.name;
                }
                hydrationKey.value++;
            }
            syncedDbCode.value = val;
        } catch {
            // 路径是展示增强；回查失败保持空值，用户仍可重新选择。
        }
    },
    { immediate: true }
);

/** 节点转换函数：动态判断数据库节点是否为叶子节点（返回新对象，不修改树缓存里的共享节点） */
const transformNode = (node: TreeNodeData): TreeNodeData => {
    if (node.kind === DbKind) {
        const params = dbNodeParams(node);
        const hasSchema = getDialectCapabilities(getDbDialect(params.type ?? '')).supportsSchema;
        // 没有 schema 的数据库（如 MySQL），标记为叶子节点
        if (!hasSchema) {
            return { ...node, isLeaf: true } as TreeNodeData & { isLeaf?: boolean };
        }
    }
    return node;
};

const changeNode = (nodeData: TreeNodeData) => {
    // 有 db/schema 粒度才进入此回调（el-tree-select 任意节点点击的 change 守卫已收口到 ResourceSelect）
    const params: DbNodeParams = { ...dbNodeParams(nodeData), nodeKey: nodeData.key };
    dbLookupSeq++;
    selectedNodeKey.value = nodeData.key;
    selectedNodeLabel.value = nodeData.label;
    syncedDbCode.value = params.dbCode;
    dbName.value = params.db;
    instName.value = params.name;
    dbCode.value = params.dbCode;
    // 树节点已携带实例编码，选择时同步给出，避免查询方等待 dbCode 异步回查期间拿到旧实例。
    instanceCode.value = params.instCode;
    tagPath.value = params.tagPath;
    dbType.value = params.type;

    emits('selectDb', params);
};
</script>

<style>
/* 选择框内容单行契约：面包屑可收缩（超出省略），选中库名保持完整，避免靠拉宽选择器换布局 */
.db-select-tree .el-select__selection {
  flex-wrap: nowrap;
}
.db-select-tree .el-select__prefix {
  flex-shrink: 1;
  min-width: 0;
}
.db-select-tree .el-select__selected-item {
  flex-shrink: 0;
  flex-wrap: nowrap;
}
.db-select-tree .db-select-path {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
