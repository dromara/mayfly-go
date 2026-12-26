<template>
    <el-select
        v-model="modelValue"
        filterable
        remote
        :remote-method="search"
        clearable
        :loading="loading"
        :placeholder="$t('resource.machineSelectorPlaceholder')"
        class="w-full"
        @visible-change="onVisibleChange"
    >
        <el-option v-for="m in options" :key="m.code" :label="m.name" :value="m.code" />
    </el-select>
</template>

<script lang="ts" setup>
import { onMounted, ref, watch } from 'vue';
import { resourceApi } from '../../api';
import { getCachedResourceTypes, loadResourceTypes } from '../../model/useResourceTypes';
import type { ResourceVO } from '../../types';

/**
 * SSH 隧道机器选择共享控件（AttrDef.Control = machineSelector）
 *
 * 选项来自统一资源接口中声明了隧道能力（Capabilities.TunnelProvider）的资源类型，
 * 提交值为资源 code（不再有自由文本输入），不写死具体类型数值：
 * 新增可作为隧道的资源类型只需注册时声明能力位，本控件无需改动。
 * 选项走服务端 keyword 远程搜索取首页：一次性拉固定条数会在资源数量超过上限时静默截断选项；
 * 选中值若不在当前搜索结果中，按 code 单独回显名称，避免已选隧道资源显示为裸 code 或丢失。
 */
const modelValue = defineModel<string>({ default: '' });

// 单次远程搜索取的首页条数（配合 keyword 过滤，正常运维规模足够覆盖）
const pageSize = 50;

const options = ref<ResourceVO[]>([]);
const loading = ref(false);
// 当前选中 code 对应的资源（可能不在搜索结果里），置顶保证 label 回显
const selected = ref<ResourceVO | null>(null);

// 请求序号：展开/远程搜索/挂载可能并发触发，只认最后一次的结果与 loading
let seq = 0;

/** 可作 SSH 隧道入口的资源类型（按类型元数据能力位推导，不硬编码类型数值） */
const tunnelProviderDescs = async () => {
    let descs = getCachedResourceTypes();
    if (!descs.length) {
        descs = await loadResourceTypes().catch(() => []);
    }
    return descs.filter((d) => d.capabilities?.tunnelProvider);
};

const fetchPage = async (keyword: string) => {
    const mySeq = ++seq;
    loading.value = true;
    try {
        const descs = await tunnelProviderDescs();
        if (mySeq !== seq) {
            return;
        }
        const types = descs.map((d) => d.type);
        if (!types.length) {
            options.value = [];
            return;
        }
        // 服务端按类型（及声明的隧道变体）收窄取数：避免非隧道变体占满首页把可用隧道资源挤出；
        // 逐变体并发取首页后合并，单次展示总条数仍受 pageSize 限制
        const targets: { type: number; variant?: string }[] = [];
        for (const d of descs) {
            const allowed = d.capabilities?.tunnelVariants ?? [];
            if (allowed.length) {
                for (const variant of allowed) {
                    targets.push({ type: d.type, variant });
                }
            } else {
                targets.push({ type: d.type });
            }
        }
        const pages = await Promise.all(
            targets.map((target) => resourceApi.page.request({ type: target.type, variant: target.variant, pageNum: 1, pageSize, keyword }))
        );
        if (mySeq !== seq) {
            return;
        }
        // 子类型是否可作隧道由类型声明（capabilities.tunnelVariants）决定，控件不写死具体子类型值；
        // 未声明则该类型全部子类型都可作隧道（含未填变体的资源）；声明后无变体的资源不得入选
        const allowedByType = new Map(descs.map((d) => [d.type, d.capabilities?.tunnelVariants ?? []]));
        const seen = new Set<string>();
        const list = pages
            .flatMap((res) => res?.list ?? [])
            .filter((m) => {
                if (seen.has(m.code)) {
                    return false;
                }
                const allowed = allowedByType.get(m.type);
                if (allowed?.length && (!m.variant || !allowed.includes(m.variant))) {
                    return false;
                }
                seen.add(m.code);
                return true;
            })
            .slice(0, pageSize);
        const chosen = selected.value;
        options.value = chosen && !list.some((m) => m.code === chosen.code) ? [chosen, ...list] : list;
    } catch {
        // 失败由统一请求层 toast；保留已有选项
    } finally {
        if (mySeq === seq) {
            loading.value = false;
        }
    }
};

const search = (keyword: string) => {
    fetchPage((keyword ?? '').trim());
};

// 每次展开重新拉首页：新建资源后无需重开抽屉即可选到
const onVisibleChange = (visible: boolean) => {
    if (visible) {
        fetchPage('');
    }
};

let detailSeq = 0;

watch(
    modelValue,
    async (code) => {
        const mySeq = ++detailSeq;
        if (!code) {
            selected.value = null;
            return;
        }
        if (options.value.some((m) => m.code === code)) {
            // 同步选中项：否则下次展开会把上一个选中资源置顶进候选列表
            selected.value = options.value.find((m) => m.code === code) ?? null;
            return;
        }
        try {
            const res = await resourceApi.detail.request({ code });
            if (mySeq === detailSeq) {
                selected.value = res;
            }
        } catch {
            if (mySeq === detailSeq) {
                selected.value = null;
            }
        }
    },
    { immediate: true }
);

onMounted(() => {
    fetchPage('');
});
</script>
