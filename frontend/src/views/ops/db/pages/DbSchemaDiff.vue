<template>
    <div class="db-schema-diff flex h-full flex-col">
        <el-form inline class="mb-1">
            <el-form-item :label="$t('db.diffSource')">
                <!-- 源库固定为打开本面板的那个库；显示其所属资源树路径，多真实库名时仍可下拉选具体库 -->
                <div class="flex flex-wrap items-center gap-2">
                    <TagCodePath v-if="srcCode" :code="srcCode" />
                    <el-select v-if="srcDbs.length > 1" v-model="state.srcDb" style="width: 200px">
                        <el-option v-for="item in srcDbs" :key="item" :label="item" :value="item" />
                    </el-select>
                    <el-tag v-else type="info" effect="plain">{{ state.srcDb }}</el-tag>
                </div>
            </el-form-item>
            <el-form-item :label="$t('db.diffTarget')">
                <!-- 目标库走统一资源树选择器：深路径由组件自行折叠到末两段（悬浮可见折叠段），
                     宽度与表清单保持一致，不再靠拉宽选择器硬撑 -->
                <DbSelectTree
                    v-model:db-code="state.dstDbCode"
                    v-model:db-name="state.dstDb"
                    :placeholder="$t('db.selectDbPlaceholder')"
                    style="width: 320px"
                    @select-db="state.errorText = ''"
                />
            </el-form-item>
            <el-form-item :label="$t('db.diffTables')">
                <!-- 留空即比对两侧表名并集（有上限），上限内不选也能看出缺表 -->
                <el-select
                    v-model="state.tables"
                    multiple
                    filterable
                    collapse-tags
                    clearable
                    style="width: 320px"
                    :placeholder="$t('db.diffTablesPlaceholder')"
                >
                    <el-option v-for="table in state.sourceTables" :key="table" :label="table" :value="table" />
                </el-select>
            </el-form-item>
            <el-form-item>
                <el-button type="primary" :loading="state.loading" @click="run">{{ $t('db.diffRun') }}</el-button>
            </el-form-item>
        </el-form>

        <!-- 失败必须留在界面上：只把表格清空会被读成「比过了，没有差异」 -->
        <el-alert v-if="state.errorText" :title="state.errorText" type="error" :closable="false" show-icon class="mb-2" />

        <template v-else-if="state.result">
            <div class="mb-2 text-xs text-muted-foreground">
                {{ $t('db.diffCompared', { compared: state.result.compared, diff: state.result.diffTables }) }}
            </div>
            <el-alert v-if="state.result.note" :title="state.result.note" type="warning" :closable="false" show-icon class="mb-2" />

            <el-empty v-if="!state.result.tables?.length" :description="$t('db.diffClean')" :image-size="70" />
            <el-table v-else :data="state.result.tables" size="small" max-height="460">
                <el-table-column type="expand">
                    <template #default="{ row }">
                        <div class="px-8 py-2">
                            <div v-for="column in row.columns ?? []" :key="column.column + column.kind" class="text-xs">
                                <span class="text-muted-foreground">{{ kindText(column.kind) }}</span>
                                <span class="ml-2">{{ column.column }}</span>
                                <!-- 单侧存在的列只有一侧有值：拼上「→」会渲染出悬空箭头，读起来像截断 -->
                                <span v-if="column.source && column.target" class="ml-2 text-muted-foreground">{{ column.source }} → {{ column.target }}</span>
                                <span v-else class="ml-2 text-muted-foreground">{{ column.source || column.target }}</span>
                            </div>
                            <div v-for="(index, idx) in row.indexes ?? []" :key="'idx-' + idx" class="text-xs">
                                <span class="text-muted-foreground">{{ kindText(index.kind) }}</span>
                                <span class="ml-2">({{ index.columns }})</span>
                                <span v-if="index.source && index.target" class="ml-2 text-muted-foreground">{{ index.source }} → {{ index.target }}</span>
                                <span v-else class="ml-2 text-muted-foreground">{{ index.source || index.target }}</span>
                            </div>
                            <div v-if="row.primaryKey" class="text-xs">
                                <span class="text-muted-foreground">{{ kindText(row.primaryKey.kind) }}</span>
                                <span v-if="row.primaryKey.source && row.primaryKey.target" class="ml-2 text-muted-foreground"
                                    >{{ row.primaryKey.source }} → {{ row.primaryKey.target }}</span
                                >
                                <span v-else class="ml-2 text-muted-foreground">{{ row.primaryKey.source || row.primaryKey.target }}</span>
                            </div>
                            <!-- 「比不了」不是差异也不是一致：单独呈现，不混进差异计数 -->
                            <div v-for="(item, unIdx) in row.unavailable ?? []" :key="'un-' + unIdx" class="text-xs text-warning-readable">
                                <span>{{ $t('db.diffUnavailable') }}</span>
                                <span class="ml-2">{{ aspectText(item.aspect) }}：{{ item.reason }}</span>
                            </div>
                        </div>
                    </template>
                </el-table-column>
                <el-table-column prop="table" :label="$t('db.table')" min-width="180" show-overflow-tooltip />
                <el-table-column :label="$t('db.diffKind')" width="160">
                    <template #default="{ row }">{{ kindText(row.kind) }}</template>
                </el-table-column>
                <el-table-column :label="$t('db.diffSummary')" min-width="240">
                    <template #default="{ row }">{{ summary(row) }}</template>
                </el-table-column>
            </el-table>
        </template>

        <el-divider content-position="left">{{ $t('db.baselineSection') }}</el-divider>

        <!-- 基线主体是源库：面板就是从这条库记录打开的，被持续跟踪的应当是它本身而不是一次性的对比对侧 -->
        <div class="mb-2 flex flex-wrap items-center gap-2">
            <el-button size="small" :loading="state.baselineSaving" @click="saveBaseline">
                {{ state.baselineRows.length ? $t('db.baselineRefresh') : $t('db.baselineSave') }}
            </el-button>
            <el-button size="small" :loading="state.driftLoading" :disabled="!state.baselineRows.length" @click="checkDrift">
                {{ $t('db.baselineCheck') }}
            </el-button>
            <el-button size="small" text type="danger" :loading="state.baselineClearing" :disabled="!state.baselineRows.length" @click="clearBaseline">
                {{ $t('db.baselineClear') }}
            </el-button>
            <span class="text-xs text-muted-foreground">{{ baselineSummary }}</span>
        </div>

        <!-- 覆盖范围被截断时必须常驻：不然下一次「无漂移」会被读成整个库都没变 -->
        <el-alert v-if="state.baselineNote" :title="state.baselineNote" type="warning" :closable="false" show-icon class="mb-2" />

        <el-alert
            v-if="state.drift && !state.drift.driftedTables?.length"
            :title="$t('db.baselineNoDrift')"
            type="success"
            :closable="false"
            show-icon
            class="mb-2"
        />

        <el-table v-if="state.drift?.driftedTables?.length" :data="state.drift.driftedTables" size="small" max-height="260">
            <el-table-column prop="table" :label="$t('db.table')" min-width="180" show-overflow-tooltip />
            <el-table-column prop="detail" :label="$t('db.baselineDriftDetail')" min-width="320" show-overflow-tooltip />
        </el-table>
    </div>
</template>

<script lang="ts" setup>
/**
 * 库间结构对比（漂移检测）面板。
 *
 * 结论全部来自服务端：这里不重算任何差异，只做呈现与文案映射。
 * 面板刻意不提供「生成修复 DDL」——跨方言生成 ALTER 的每一个猜测都可能把生产库改坏，
 * 差异给人看，人再决定走哪条变更通道（那条通道上有预检与审批）。
 */
import { computed, onMounted, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { dbApi } from '../api';
import type { SchemaBaselineRow, SchemaDiffResult, SchemaDriftResult, SchemaTableDiff } from '../types';
import { Msg, useI18nConfirm } from '@/hooks/useI18n';
import { formatDate } from '@/common/utils/format';
import DbSelectTree from '../widgets/DbSelectTree.vue';
import { TagCodePath } from '@/views/ops/component/ui';

const props = defineProps<{
    srcDbCode: string;
    /** 源库记录对应的真实库名清单（可能多个） */
    srcDbs: string[];
}>();

const { t } = useI18n();

/** 源库所属资源标签路径（按 srcDbCode 反查记录后渲染，让「这个库挂在哪个资源树下」可见） */
const srcCode = ref('');

const KIND_KEYS: Record<string, string> = {
    'only-in-source': 'db.diffOnlyInSource',
    'only-in-target': 'db.diffOnlyInTarget',
    changed: 'db.diffChanged',
    'column-only-in-source': 'db.diffColumnOnlyInSource',
    'column-only-in-target': 'db.diffColumnOnlyInTarget',
    'column-type-changed': 'db.diffColumnType',
    'column-size-changed': 'db.diffColumnSize',
    'column-nullable-diff': 'db.diffColumnNullable',
    'column-default-diff': 'db.diffColumnDefault',
    'column-auto-increment-diff': 'db.diffColumnAutoInc',
    'primary-key-changed': 'db.diffPrimaryKey',
    'index-only-in-source': 'db.diffIndexOnlyInSource',
    'index-only-in-target': 'db.diffIndexOnlyInTarget',
    'index-unique-diff': 'db.diffIndexUnique',
};

const ASPECT_KEYS: Record<string, string> = {
    columns: 'db.diffAspectColumns',
    'column-types': 'db.diffAspectColumnTypes',
    indexes: 'db.diffAspectIndexes',
    'primary-key': 'db.diffAspectPrimaryKey',
};

const state = reactive({
    loading: false,
    /** 对比失败的原因：留在界面上，不清空表格区就看不见 */
    errorText: '',
    result: null as SchemaDiffResult | null,
    sourceTables: [] as string[],
    srcDb: props.srcDbs[0] ?? '',
    // 目标库经资源树选择器直接落到具体库（dbCode + 真实库名），不再需要候选清单与二级下拉
    dstDbCode: '',
    dstDb: '',
    tables: [] as string[],
    /** 源库已有的基线行（一张表一行） */
    baselineRows: [] as SchemaBaselineRow[],
    baselineSaving: false,
    baselineClearing: false,
    baselineNote: '',
    drift: null as SchemaDriftResult | null,
    driftLoading: false,
});

// 库名候选是宿主异步取好后传进来的（浮层入口首次挂载时还是空数组），到货后必须把源库
// 落到第一个可用库上：否则 srcDb 停在初始化时的空值，面板既选不出库也不会发任何请求
watch(
    () => props.srcDbs,
    (dbs) => {
        if (!dbs.includes(state.srcDb)) {
            state.srcDb = dbs[0] ?? '';
        }
    }
);

let tablesSeq = 0;
/** 拉取源库表清单候选（带序号守卫：快速切换源库时丢弃过期响应） */
async function loadSourceTables(db: string) {
    const mine = ++tablesSeq;
    if (!db) {
        state.sourceTables = [];
        return;
    }
    try {
        const tables = await dbApi.tableInfos.request({ dbCode: props.srcDbCode, db, limit: 500, offset: 0 }, { silentError: true });
        if (mine === tablesSeq) {
            state.sourceTables = (tables ?? []).map((table) => table.tableName);
        }
    } catch {
        if (mine === tablesSeq) {
            state.sourceTables = [];
        }
    }
}

let baselineSeq = 0;
/** 拉取已有基线行；读不到就当没建过（不弹错：面板首次加载不该因为一个可选信息报错） */
async function loadBaseline(db = state.srcDb) {
    const mine = ++baselineSeq;
    if (!db) {
        state.baselineRows = [];
        return;
    }
    try {
        const rows = (await dbApi.listSchemaBaseline.request({ dbCode: props.srcDbCode, db }, { silentError: true })) ?? [];
        if (mine === baselineSeq) {
            state.baselineRows = rows;
        }
    } catch {
        if (mine === baselineSeq) {
            state.baselineRows = [];
        }
    }
}

// 表清单候选、差异结论与基线都属于源库：切了源库必须全部换代，避免旧库内容冒充新库
watch(
    () => state.srcDb,
    async (db) => {
        state.tables = [];
        state.sourceTables = [];
        state.result = null;
        state.drift = null;
        state.baselineRows = [];
        state.baselineNote = '';
        state.errorText = '';
        await Promise.all([loadSourceTables(db), loadBaseline(db)]);
    }
);

const run = async () => {
    if (state.loading) {
        return;
    }
    if (!state.srcDb) {
        state.errorText = t('db.diffNeedSource');
        return;
    }
    if (!state.dstDbCode || !state.dstDb) {
        state.errorText = state.dstDbCode ? t('db.diffTargetUnresolved') : t('db.diffNeedTarget');
        return;
    }
    if (state.dstDbCode === props.srcDbCode && state.dstDb === state.srcDb) {
        state.errorText = t('db.diffSameDb');
        return;
    }

    state.loading = true;
    state.errorText = '';
    try {
        state.result = await dbApi.schemaDiff.request({
            srcDbCode: props.srcDbCode,
            srcDb: state.srcDb,
            dstDbCode: state.dstDbCode,
            dstDb: state.dstDb,
            tables: state.tables.length ? state.tables : undefined,
        });
    } catch (e: unknown) {
        // 中心层已 toast 过一次，但一次性弹窗的结果必须留在面板上，否则关掉 toast 就只剩一张空表
        state.errorText = e instanceof Error ? e.message : String(e);
        state.result = null;
    } finally {
        state.loading = false;
    }
};

function kindText(kind?: string): string {
    if (!kind) {
        return '-';
    }
    // 未知 kind 直接透出服务端原文：新增判据时这里不会静默漏翻译，看得到也能查
    return KIND_KEYS[kind] ? t(KIND_KEYS[kind]) : kind;
}

function aspectText(aspect: string): string {
    return ASPECT_KEYS[aspect] ? t(ASPECT_KEYS[aspect]) : aspect;
}

/** 概览列：差异数与「比不了」数必须分开说，合并成一个数字就等于把观测缺口算进结论里 */
function summary(row: SchemaTableDiff): string {
    const parts: string[] = [];
    const columns = row.columns?.length ?? 0;
    const indexes = row.indexes?.length ?? 0;
    if (columns) {
        parts.push(t('db.diffColumnCount', { n: columns }));
    }
    if (indexes) {
        parts.push(t('db.diffIndexCount', { n: indexes }));
    }
    if (row.primaryKey) {
        parts.push(t('db.diffPrimaryKey'));
    }
    const unavailable = row.unavailable?.length ?? 0;
    if (unavailable) {
        parts.push(t('db.diffUnavailableCount', { n: unavailable }));
    }
    return parts.join(' · ') || '-';
}

/** 基线状态一句话：没建过基线就说没建过，不拿「0 张表漂移」冒充「结构稳定」 */
const baselineSummary = computed(() => {
    if (!state.baselineRows.length) {
        return t('db.baselineNone');
    }
    const checkedAt = state.baselineRows
        .map((row) => row.checkedAt)
        .filter(Boolean)
        .sort()
        .pop();
    const drifted = state.baselineRows.filter((row) => row.drifted).length;
    const parts = [t('db.baselineRowCount', { n: state.baselineRows.length })];
    if (drifted) {
        parts.push(t('db.baselineDriftCount', { n: drifted }));
    }
    parts.push(checkedAt ? t('db.baselineCheckedAt', { time: formatDate(checkedAt) }) : t('db.baselineNeverChecked'));
    return parts.join(' · ');
});

/**
 * 基线三个动作的前置校验：源库未定时后端 db 必填，直接发就是一条「db cannot be empty」全局
 * 报错 toast。与「开始对比」同口径把原因留在面板上（而不是禁用按钮让用户猜为何点不动）。
 */
const needSource = () => {
    if (state.srcDb) {
        return false;
    }
    state.errorText = t('db.diffNeedSource');
    return true;
};

async function saveBaseline() {
    if (state.baselineSaving || state.driftLoading || state.baselineClearing) {
        return;
    }
    if (needSource()) {
        return;
    }
    state.baselineSaving = true;
    state.errorText = '';
    try {
        // 基线范围跟当前表清单选择走：选了几个表就只跟踪几个表，不隐式扩大到整库
        const result = await dbApi.saveSchemaBaseline.request({
            dbCode: props.srcDbCode,
            db: state.srcDb,
            tables: state.tables.length ? state.tables : undefined,
        });
        state.baselineNote = result?.note ?? '';
        state.drift = null;
        Msg.success(t('db.baselineSaved', { n: result?.tables ?? 0 }));
        await loadBaseline();
    } catch (e: unknown) {
        state.errorText = e instanceof Error ? e.message : String(e);
    } finally {
        state.baselineSaving = false;
    }
}

async function checkDrift() {
    if (state.baselineSaving || state.driftLoading || state.baselineClearing) {
        return;
    }
    if (needSource()) {
        return;
    }
    state.driftLoading = true;
    state.errorText = '';
    try {
        state.drift = await dbApi.checkSchemaBaseline.request({ dbCode: props.srcDbCode, db: state.srcDb });
        state.baselineNote = state.drift?.note ?? '';
        await loadBaseline();
    } catch (e: unknown) {
        state.errorText = e instanceof Error ? e.message : String(e);
        state.drift = null;
    } finally {
        state.driftLoading = false;
    }
}

async function clearBaseline() {
    if (state.baselineSaving || state.driftLoading || state.baselineClearing) {
        return;
    }
    if (needSource()) {
        return;
    }
    state.baselineClearing = true;
    try {
        if (!(await useI18nConfirm(t('db.baselineClearConfirm'), { type: 'warning' }))) {
            return;
        }
        state.errorText = '';
        await dbApi.deleteSchemaBaseline.request({ dbCode: props.srcDbCode, db: state.srcDb });
        state.drift = null;
        state.baselineNote = '';
        Msg.success(t('db.baselineCleared'));
        await loadBaseline();
    } catch (e: unknown) {
        state.errorText = e instanceof Error ? e.message : String(e);
    } finally {
        state.baselineClearing = false;
    }
}

onMounted(async () => {
    // 反查源库 code 以渲染其资源树路径；拿不到不影响面板（只是少一行来源标签）
    try {
        const dbRes = await dbApi.dbs.request({ code: props.srcDbCode }, { silentError: true });
        srcCode.value = dbRes?.list?.[0]?.code ?? '';
    } catch {
        srcCode.value = '';
    }
    // 源库候选未到货时不取表清单（后续 watch(srcDb) 会在候选到货后自动补拉）
    if (!state.srcDb) {
        return;
    }
    await Promise.all([loadSourceTables(state.srcDb), loadBaseline(state.srcDb)]);
});
</script>
