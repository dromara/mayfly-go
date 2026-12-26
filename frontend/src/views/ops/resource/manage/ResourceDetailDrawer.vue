<template>
    <el-drawer
        v-model="visible"
        :size="'52%'"
        :destroy-on-close="true"
        append-to-body
        class="resource-detail-drawer"
    >
        <template #header>
            <DrawerHeader :header="title" :back="() => (visible = false)" />
        </template>

        <div v-loading="loading" class="detail-body">
            <template v-if="vo">
                <section v-for="sec in sections" :key="sec.title" class="detail-section">
                    <h4 class="section-title">{{ sec.title }}</h4>
                    <div class="section-grid">
                        <div v-for="row in sec.rows" :key="row.label" :class="['detail-row', { 'col-span-2': row.full }]">
                            <span class="detail-label">{{ row.label }}</span>
                            <!-- 路径类值走全站单源展示组件（与列表/树同形），普通值纯文本 -->
                            <span v-if="row.kind === 'path' && row.raw?.length" class="detail-value">
                                <TagCodePath :path="row.raw" />
                            </span>
                            <!-- 子类型等带图标的行：图标与列表/筛选条/编辑表单同源（按资源类型解析） -->
                            <span v-else class="detail-value">
                                <span v-if="row.icon" class="inline-flex items-center gap-1">
                                    <SvgIcon :name="row.icon" :size="15" />
                                    <span>{{ row.value }}</span>
                                </span>
                                <template v-else>{{ row.value }}</template>
                            </span>
                        </div>
                    </div>
                </section>
            </template>
        </div>

        <template #footer>
            <div class="flex items-center justify-end gap-2 w-full">
                <el-button @click="visible = false">{{ $t('common.close') }}</el-button>
                <el-button v-if="canEdit" type="primary" @click="onEdit">{{ $t('common.edit') }}</el-button>
            </div>
        </template>
    </el-drawer>
</template>

<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import DrawerHeader from '@/components/drawer-header/DrawerHeader.vue';
import { hasPerm } from '@/components/auth/auth';
import { formatDate } from '@/common/utils/format';
import { TagCodePath } from '@/views/ops/component/ui';
import SvgIcon from '@/components/svg-icon/index.vue';
import { resourceApi } from '../api';
import { authCertDisplayName, resolvePublicAuthCertMap } from '@/views/ops/tag/authCertDisplay';
import { addrTextOf, compileResourceSchema, fieldLabelOf, formatFieldValue, groupLabelKey, groupOfField, groupWeight, resolveListValue, variantTextOf } from '../model/schema';
import { toParentTagPaths } from '@/views/ops/tag/codePath';
import { getResourceTypeDesc } from '../model/useResourceTypes';
import { variantIconOf } from '../model/variantIcon';
import type { ResourceVO } from '../types';

/**
 * 统一资源详情抽屉（只读）
 *
 * 列表行不再直接进编辑表单：详情承载「看」，编辑承载「改」，与业界资产目录（Datadog/Rancher）
 * 的 view-first 口径一致。展示分组复用类型 schema 的 group 声明（端点/SSH/代理…），
 * 敏感属性只列键名不回显值；本组件无任何具体资源类型分支。
 */
const props = defineProps<{ code: string }>();
const visible = defineModel<boolean>('visible', { default: false });

const emit = defineEmits<{ edit: [vo: ResourceVO] }>();

const { t } = useI18n();
const vo = ref<ResourceVO | null>(null);
const loading = ref(false);
/** 隧道机器名称（详情 VO 只带编码，按编码补查名称展示） */
const tunnelName = ref('');

const desc = computed(() => (vo.value ? getResourceTypeDesc(vo.value.type) : undefined));
const title = computed(() => (vo.value ? t('common.detailTitle', { name: vo.value.name }) : t('common.detail')));

const canEdit = computed(() => {
    const p = desc.value?.perm?.save;
    return !p || hasPerm(p);
});

type Row = { label: string; value: string; full?: boolean; kind?: 'text' | 'path'; icon?: string; raw?: string[] };

const sections = computed<{ title: string; rows: Row[] }[]>(() => {
    const row = vo.value;
    if (!row) {
        return [];
    }
    const out: { title: string; rows: Row[] }[] = [];
    const parentPaths = toParentTagPaths(row.tags);
    // 子类型与类型名不重复时才占一行（显式顺序构造，不依赖数组下标插入）；
    // 子类型图标与列表/筛选条/编辑表单同一注册表（按资源类型解析），扩展新类型无需改这里
    const vt = variantTextOf(row, desc.value, t);
    const basicRows: Row[] = [
        { label: t('common.name'), value: row.name },
        { label: t('common.type'), value: desc.value ? t(desc.value.label) : String(row.type) },
        ...(vt !== '-' ? [{ label: t('resource.variantFilter'), value: vt, icon: variantIconOf(row.type, row.variant) }] : []),
        { label: t('common.status'), value: row.status === 1 ? t('common.enable') : t('common.disable') },
        // 资源分组只展示父路径（末段是资源自身，与名称行重复），与列表口径一致
        { label: t('resource.tags'), value: parentPaths.join(' / ') || '-', full: true, kind: 'path', raw: parentPaths },
        { label: t('common.remark'), value: row.remark || '-', full: true },
    ];
    out.push({ title: t('resource.detailBasic'), rows: basicRows });

    const compiled = compileResourceSchema(desc.value);
    const conn: Row[] = [];
    if (row.host) {
        conn.push({ label: t('resource.address'), value: addrTextOf(row), full: true });
    }
    if (tunnelName.value) {
        conn.push({ label: t('resource.detailTunnel'), value: tunnelName.value, full: true });
    }
    if (conn.length) {
        out.push({ title: t('resource.detailConn'), rows: conn });
    }

    // schema 属性按后端分组归并（与编辑表单同一分组函数/顺序）；空值属性不渲染占位行，
    // 空组整组隐藏（大面积「-」是噪音，值在编辑页签本就能看到）
    const byGroup = new Map<string, Row[]>();
    for (const f of compiled.fields) {
        if (f.source === 'common' || f.source === 'secret') {
            continue;
        }
        const v = resolveListValue(row, f);
        if (v === undefined || v === null || v === '') {
            continue;
        }
        if (Array.isArray(v) && !v.length) {
            continue;
        }
        const g = groupOfField(f.field);
        (byGroup.get(g) ?? byGroup.set(g, []).get(g)!).push({
            label: fieldLabelOf(f.field, f.key, t),
            value: formatFieldValue(v, f.field, t),
            full: typeof v === 'object',
        });
    }
    for (const [g, rows] of Array.from(byGroup.entries()).sort((a, b) => groupWeight(a[0]) - groupWeight(b[0]))) {
        out.push({ title: groupTitle(g), rows });
    }

    const cert: Row[] = [];
    if (row.authCerts?.length) {
        // 展示可读的 username 与备注（公共引用行解析被引用公共凭证），不展示内部凭证编码
        cert.push({
            label: t('resource.tabAuthCert'),
            value: row.authCerts.map((c) => authCertDisplayName(c) || '-').join(', '),
            full: true,
        });
    }
    if (row.secretsConfigured?.length) {
        cert.push({ label: t('resource.detailSecrets'), value: row.secretsConfigured.join(', '), full: true });
    }
    if (cert.length) {
        out.push({ title: t('resource.detailCredSection'), rows: cert });
    }

    out.push({
        title: t('resource.detailAudit'),
        rows: [
            { label: t('common.creator'), value: row.creator || '-' },
            { label: t('common.createTime'), value: row.createTime ? formatDate(row.createTime) : '-' },
            { label: t('common.modifier'), value: row.modifier || '-' },
            { label: t('common.updateTime'), value: row.updateTime ? formatDate(row.updateTime) : '-' },
        ],
    });
    return out;
});

/** 分组标题走 i18n（与表单分组同源键）；未知键回退原组名 */
const groupTitle = (group: string): string => {
    const key = groupLabelKey(group);
    const label = t(key);
    return label === key ? group : label;
};

let loadSeq = 0;

const load = async () => {
    const seq = ++loadSeq;
    if (!props.code) {
        vo.value = null;
        tunnelName.value = '';
        loading.value = false;
        return;
    }
    loading.value = true;
    // 换目标先清旧内容：加载期间与失败时都不展示上一个资源的详情（避免把 A 的信息当成 B）
    vo.value = null;
    tunnelName.value = '';
    try {
        const res = await resourceApi.detail.request({ code: props.code });
        if (seq !== loadSeq) {
            return;
        }
        vo.value = res;
        if (res.sshTunnelMachineCode) {
            void loadTunnelName(seq, res.sshTunnelMachineCode);
        }
        // 公共引用行按共享索引翻译可读名（响应式：刷新后 sections 自动重算）
        await resolvePublicAuthCertMap(res.authCerts ?? []);
    } finally {
        if (seq === loadSeq) {
            loading.value = false;
        }
    }
};

/** 隧道信息展示机器名称而非资源编号：按编码补查名称（查不到/无权限时省略该行，不回退展示编码） */
const loadTunnelName = async (seq: number, code: string) => {
    try {
        const tunnel = await resourceApi.detail.request({ code }, { silentError: true });
        if (seq === loadSeq) {
            tunnelName.value = tunnel?.name || '';
        }
    } catch {
        // 静默失败：不展示无法解析名称的隧道行
    }
};

watch(
    () => [visible.value, props.code],
    ([v]) => {
        if (v) {
            // 失败原因由统一请求层 toast；这里兜底避免未处理的 Promise rejection
            load().catch(() => undefined);
        }
    },
    { immediate: true }
);

const onEdit = () => {
    if (vo.value) {
        emit('edit', vo.value);
    }
};
</script>

<style>
/* 与 AutoFormDrawer 同口径的紧凑抽屉头：EP 默认 header margin-bottom 32px，
   在页签上方顶出一段无信息死区，收口为 0 并用 page-header 自身内边距控制呼吸 */
.resource-detail-drawer .el-drawer__header {
  margin-bottom: 0;
  padding: 0 20px;
}
.resource-detail-drawer .el-drawer__header .el-page-header {
  padding: 10px 0;
}
.resource-detail-drawer .el-drawer__body {
  padding: 10px 20px;
}
</style>

<style scoped>
.detail-body {
    min-height: 160px;
}

.detail-section + .detail-section {
    margin-top: 18px;
}

.section-title {
    margin: 0 0 8px;
    font-size: var(--font-size-xs);
    font-weight: 600;
    color: var(--app-text-meta);
}

.section-grid {
    /* flex wrap 而非定列 grid：奇数字段时不会出现「左半有底线、右半空白孤线」的错位 */
    display: flex;
    flex-wrap: wrap;
    gap: 0 20px;
}

.detail-row {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 2px;
    flex: 1 1 44%;
    min-width: 240px;
    padding: 6px 0;
    border-bottom: 1px solid var(--el-border-color-lighter);
}

.col-span-2 {
    flex-basis: 100%;
}

.detail-label {
    font-size: var(--font-size-xs);
    color: var(--app-text-meta);
}

.detail-value {
    min-width: 0;
    width: 100%;
    font-size: var(--font-size-sm);
    color: var(--el-text-color-primary);
    word-break: break-all;
}
</style>
