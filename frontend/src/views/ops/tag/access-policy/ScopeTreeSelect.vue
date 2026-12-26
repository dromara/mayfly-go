<template>
    <!-- 作用域选择：资源树任意层级节点 = 该节点子树的作用域（选中父节点即覆盖其下全部资源）。
         多选是内联展开的勾选树（与旧「命令配置」同形态，可跨层级连续勾选），单选走下拉树。
         不提供手输路径入口：标签路径是「类型|随机编码」，没人记得住，写错也不会报错，只会静默不生效。
         历史编码型引用不在当前树里时以「不在资源树中」节点保留，既不丢值也无需手输。 -->
    <div class="scope-tree-select w-full!">
        <el-tree-select
            v-if="!multiple"
            :key="treeKey"
            :model-value="picked"
            :data="treeData"
            node-key="codePath"
            :props="{ value: 'codePath', label: 'name', children: 'children', disabled: 'disabled' }"
            filterable
            clearable
            check-strictly
            :render-after-expand="false"
            :default-expanded-keys="expandedKeys"
            :placeholder="$t('tag.accessPolicy.scopeRefTreePlaceholder')"
            :validate-event="false"
            style="width: 100%"
            @update:model-value="onPick"
        >
            <template #default="{ data }">
                <span class="inline-flex min-w-0 items-center gap-1">
                    <SvgIcon v-if="data.icon" :name="data.icon" :color="data.iconColor" />
                    <span class="truncate text-sm">{{ data.name }}</span>
                    <el-tag v-if="data.children?.length" size="small">{{ data.children.length }}</el-tag>
                    <el-tag v-if="data.orphan" size="small" type="info">{{ $t('tag.accessPolicy.scopeRefOrphan') }}</el-tag>
                </span>
            </template>
        </el-tree-select>
        <div v-else class="scope-check w-full">
            <!-- 过滤与已选态同一行：勾了多个跨层级节点时，不用滚到树里去数勾了哪几个 -->
            <div class="scope-check-head">
                <!-- 筛选框同样在宿主 el-form-item 上下文内：关闭内嵌输入触发的提前校验，勾选变更由宿主主动重验 -->
                <el-input
                    v-model="filterText"
                    size="small"
                    clearable
                    :placeholder="$t('tag.keywordFilterPlaceholder')"
                    :validate-event="false"
                    @input="onFilter"
                />
                <span v-if="model.length" class="scope-check-count">{{ $t('tag.accessPolicy.scopeSelectedCount', { count: model.length }) }}</span>
                <el-button v-if="model.length" link type="primary" size="small" @click="clearAll">
                    {{ $t('common.clear') }}
                </el-button>
            </div>
            <div class="scope-check-box mt-1">
                <div v-if="loading" class="scope-check-loading">{{ $t('tag.accessPolicy.scopeLoading') }}</div>
                <el-tree
                    v-else
                    :key="treeKey"
                    ref="treeRef"
                    class="inline-block min-w-full align-top"
                    :data="treeData"
                    node-key="codePath"
                    :props="{ label: 'name', children: 'children', disabled: 'disabled' }"
                    show-checkbox
                    check-strictly
                    :render-after-expand="false"
                    :default-expanded-keys="expandedKeys"
                    :default-checked-keys="model"
                    :filter-node-method="filterNode"
                    @check="onCheck"
                >
                    <template #default="{ data }">
                        <span class="inline-flex min-w-0 items-center gap-1">
                            <SvgIcon v-if="data.icon" :name="data.icon" :color="data.iconColor" />
                            <span class="truncate text-sm">{{ data.name }}</span>
                            <el-tag v-if="data.children?.length" size="small">{{ data.children.length }}</el-tag>
                            <el-tag v-if="data.orphan" size="small" type="info">{{ $t('tag.accessPolicy.scopeRefOrphan') }}</el-tag>
                        </span>
                    </template>
                </el-tree>
            </div>
        </div>
    </div>
</template>

<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { TagResourceTypeEnum } from '@/common/commonEnum';
import EnumValue from '@/common/Enum';
import { allPrefixCodePaths, matchTagTreeNode } from '@/views/ops/tag/codePath';
import { fetchScopeTree, scopeTreeType, type ScopeTreeNode } from './scopeTree';

interface DisplayNode extends ScopeTreeNode {
    icon?: string;
    iconColor?: string;
    /** 不在当前资源树中的引用（历史编码型或预配置路径）：仍可展示与选择 */
    orphan?: boolean;
    disabled?: boolean;
}

const props = defineProps({
    /** 作用域资源类型（consts.ResourceType*）：树只展示该类型的资源节点及其祖先层级 */
    tagType: {
        type: Number,
        required: true,
    },
    /** 是否可同时勾选多个节点（一条规则挂多个资源） */
    multiple: {
        type: Boolean,
        default: false,
    },
});

// 对外统一是数组：单选模式下长度为 0 或 1，避免调用方在两种形态间分叉
const model = defineModel<string[]>({ default: () => [] });

const tree = ref<ScopeTreeNode[]>([]);
const loading = ref(false);
const filterText = ref('');

/** el-tree 实例（仅包含本组件用到的方法，与 TagTreeCheck 同口径） */
interface CheckTreeInstance {
    getCheckedKeys: () => string[];
    setCheckedKeys: (keys: string[]) => void;
    filter: (val: string) => void;
}
const treeRef = ref<CheckTreeInstance>();

const picked = computed(() => model.value[0] ?? '');

// 树里没有当前值时补一个「树外引用」节点：直接渲染原值会显示空白，看起来像配置丢了
//
// 拆成三个依赖各自的 computed：decorate 是整棵树的递归拷贝（只能依赖 tree），
// 而选中值每勾一次就变——合并成一个 computed 会把整棵树重建一遍（万级节点下就是可感卡顿）
const decoratedTree = computed<DisplayNode[]>(() => {
    const decorate = (nodes: ScopeTreeNode[]): DisplayNode[] =>
        nodes.map((node) => {
            const meta = EnumValue.getEnumByValue(TagResourceTypeEnum, node.type)?.extra;
            return {
                ...node,
                icon: meta?.icon,
                iconColor: meta?.iconColor,
                children: node.children?.length ? decorate(node.children) : node.children,
            } as DisplayNode;
        });
    return decorate(tree.value);
});

// 树内已有路径集合：orphan 判定从「每个选中值走一遍树」降为查表 O(1)
const treePaths = computed(() => {
    const paths = new Set<string>();
    const walk = (nodes: ScopeTreeNode[]) => {
        for (const node of nodes) {
            if (node.codePath) {
                paths.add(node.codePath);
            }
            if (node.children?.length) {
                walk(node.children);
            }
        }
    };
    walk(tree.value);
    return paths;
});

const orphans = computed<DisplayNode[]>(() =>
    model.value
        .filter((value) => value && !treePaths.value.has(value))
        .map((value) => ({ id: 0, type: 0, code: value, codePath: value, name: value, children: null, orphan: true }) as DisplayNode)
);

// 无树外引用时直接复用 decoratedTree（引用不变，避开每勾一次就重推一次 el-tree 的 data）
//
// 有树外引用时也不能直接返回新数组：el-tree 对 data 是 deep watch，引用一变就走
// store.setData 的 `newVal !== root.data` 分支——nodesMap 清空 + 整树 Node 重建 + 重放默认勾选，
// 用户手动展开的分支每勾一次就收回去。而数据面 ACL 写的作用域就是纯编码（不含 “/”），
// 必然进 orphan，所以这条不是边角路径。orphan 集合与基础树都未变时才复用上一次的数组
// （只比 orphan 会拿着「旧树 + orphan」的结果等新树到货，树加载完反而显不出真实层级）。
let mergedTreeCache: { key: string; base: DisplayNode[]; nodes: DisplayNode[] } | null = null;
const treeData = computed<DisplayNode[]>(() => {
    const orphanList = orphans.value;
    const base = decoratedTree.value;
    if (!orphanList.length) {
        return base;
    }
    const key = JSON.stringify(orphanList.map((node) => node.codePath));
    if (mergedTreeCache?.key === key && mergedTreeCache.base === base) {
        return mergedTreeCache.nodes;
    }
    const nodes = [...orphanList, ...base];
    mergedTreeCache = { key, base, nodes };
    return nodes;
});

// 重挂只由「换资源类型 / 换一棵树」触发：选中值不能算进 key。
// el-tree 的 default-expanded-keys 有 watch（会直接对已存在节点调 expand），新建成片的节点
// 也在 Node 构造时自身参照 defaultExpandedKeys 展开，所以无需重挂就能让选中节点的祖先展开；
// 而每勾一次就重挂等于把整棵下拉树重建一遍（万级节点下是可感卡顿）
const treeKey = computed(() => `${props.tagType}-${tree.value.length}`);

// 展开当前全部选中值的所有祖先路径，并默认展开顶层节点：
// 初次打开就能看到实例/资源层级，而不是只剩一个折叠的「默认」节点无从下手
const expandedKeys = computed(() => {
    const keys = new Set<string>();
    for (const node of tree.value) {
        if (node.codePath) {
            keys.add(node.codePath);
        }
    }
    for (const value of model.value) {
        if (!value || !value.includes('/')) {
            continue;
        }
        for (const path of allPrefixCodePaths(value)) {
            keys.add(path);
        }
    }
    return [...keys];
});

// 单选下拉（multiple 模式走内联勾选树，不经过此处）
function onPick(value: unknown) {
    model.value = value ? [String(value)] : [];
}

// 勾选式树：check-strictly 下 getCheckedKeys 就是用户勾中的节点集合（不会连带子孙）
function onCheck() {
    model.value = treeRef.value?.getCheckedKeys() || [];
}

// 外部值变更（表单回填/重置）时同步树内勾选：el-tree 的 default-checked-keys 只在挂载时生效，
// 之后 model 变化不会反映到树上；先对比 getCheckedKeys，onCheck 写回的同值集合跳过，避免重复设置
watch(
    model,
    (next) => {
        if (!props.multiple || loading.value) {
            return;
        }
        const treeInstance = treeRef.value;
        if (!treeInstance) {
            return;
        }
        const current = new Set(treeInstance.getCheckedKeys());
        const target = (next || []).filter((key) => typeof key === 'string' && key);
        if (current.size !== target.length || target.some((key) => !current.has(key))) {
            treeInstance.setCheckedKeys(target);
        }
    },
    { flush: 'post' }
);

// 勾错了不用逐个取消；清空绑定值并同步清理树内勾选与筛选关键字
function clearAll() {
    model.value = [];
    treeRef.value?.setCheckedKeys?.([]);
    filterText.value = '';
    treeRef.value?.filter('');
}

function onFilter(val: string) {
    treeRef.value?.filter(val);
}

// 关键字同时匹资源名与路径：只按名过滤时同名节点（两台机器下都有 root）无法区分
function filterNode(value: unknown, data: unknown) {
    return matchTagTreeNode(value, data as ScopeTreeNode);
}

let loadSeq = 0;
async function loadTree(type: number) {
    const seq = ++loadSeq;
    // 树类型由资源类型映射（机器 → 机器/凭证联合树）：命令策略要能选到账号粒度
    loading.value = true;
    try {
        const nodes = await fetchScopeTree(scopeTreeType(type));
        // 快速切换资源类型时丢弃旧响应，避免上一棵树覆盖当前类型
        if (seq !== loadSeq) {
            return;
        }
        tree.value = nodes;
    } catch {
        if (seq === loadSeq) {
            tree.value = [];
        }
    } finally {
        if (seq === loadSeq) {
            loading.value = false;
        }
    }
}

watch(
    () => props.tagType,
    (type) => {
        // 换资源类型后旧关键字属于上一棵树，留着会筛出一棵空树，看起来像「资源被删了」
        filterText.value = '';
        void loadTree(type);
    },
    { immediate: true }
);
</script>

<style scoped>
.scope-check-head {
    display: flex;
    align-items: center;
    gap: 8px;
}

.scope-check-head .el-input {
    flex: 1;
    min-width: 0;
}

.scope-check-count {
    flex-shrink: 0;
    color: var(--el-text-color-secondary);
    font-size: var(--font-size-xs);
    /* 行高必须钉到控件同高：继承的全局行高（32px）比小尺寸输入框高，计数一出现整行就长高 8px，
       树盒子被挤小——用户勾完一个节点会看到节点上下跳 */
    line-height: 24px;
    white-space: nowrap;
}

/* 内联勾选树：固定 192px（根 + 6 个一级资源一屏完整展示），加载/展开/收起/勾选都不引起
   抽屉高度跳动；超出固定高度时内部滚动，不参与抽屉高度分配（表单顺序由依赖链决定）。 */
.scope-check-box {
    box-sizing: border-box;
    height: 192px;
    overflow: auto;
    border: 1px solid var(--el-border-color);
    border-radius: var(--el-border-radius-base);
    padding: 4px;
}

/* 加载占位撑满固定高度并居中，避免资源树替换占位时上下跳动 */
.scope-check-loading {
    display: flex;
    align-items: center;
    justify-content: center;
    height: 100%;
    font-size: var(--font-size-xs);
    line-height: 18px;
    color: var(--el-text-color-secondary);
}
</style>
