<template>
    <el-dialog
        v-model="visible"
        width="640px"
        :title="$t('mongo.exportTitle', { ns })"
        destroy-on-close
        :close-on-click-modal="false"
        :show-close="!ioState.exporting"
        :close-on-press-escape="!ioState.exporting"
        :before-close="onBeforeClose"
        @closed="onClosed"
    >
        <div class="flex flex-col gap-3">
            <!-- 范围必须说清楚导的是「这一批」还是「这一个条件」：两者条数差几个数量级 -->
            <div>
                <div class="field-label">{{ $t('mongo.exportScope') }}</div>
                <el-radio-group v-model="scope" :disabled="ioState.exporting">
                    <el-radio-button value="condition">{{ $t('mongo.exportByCondition') }}</el-radio-button>
                    <el-radio-button value="selected" :disabled="!selectedDocs.length">
                        {{ $t('mongo.exportSelected', { count: selectedDocs.length }) }}
                    </el-radio-button>
                </el-radio-group>
                <div v-if="selectedDocs.length && !selectedFilter" class="mt-1 text-xs text-warning-readable">
                    {{ $t('mongo.exportSelectedNoId') }}
                </div>
            </div>

            <div>
                <div class="field-label">{{ $t('mongo.exportFilter') }}</div>
                <pre class="filter-preview">{{ effectiveFilterText }}</pre>
                <span class="text-xs text-muted-foreground">{{ $t('mongo.exportFilterTip') }}</span>
                <div v-if="scope === 'condition' && !conditionFilter.valid" class="mt-1 text-xs text-warning-readable">
                    {{ $t('mongo.conditionInvalid', { field: $t('mongo.filter') }) }}
                </div>
            </div>

            <div>
                <div class="field-label">{{ $t('mongo.exportFormat') }}</div>
                <el-radio-group v-model="ioState.format" :disabled="ioState.exporting">
                    <el-radio v-for="item in FORMATS" :key="item.value" :value="item.value">
                        {{ $t(item.labelKey) }}
                    </el-radio>
                </el-radio-group>
                <div class="text-xs text-muted-foreground">{{ $t(formatTipKey) }}</div>
            </div>

            <el-alert v-if="ioState.error" :title="ioState.error" type="error" show-icon :closable="false" />
            <el-alert
                v-else-if="ioState.exported !== null"
                :title="$t('mongo.exportDone', { count: ioState.exported })"
                type="success"
                show-icon
                :closable="false"
            />
        </div>

        <template #footer>
            <el-button :disabled="ioState.exporting" @click="visible = false">{{ $t('common.cancel') }}</el-button>
            <el-button v-auth="perms.dataExport" type="primary" :loading="ioState.exporting" :disabled="!canExport" @click="onExport">
                {{ $t('mongo.exportDo') }}
            </el-button>
        </template>
    </el-dialog>
</template>

<script lang="ts" setup>
import { computed, ref, watch } from 'vue';

import { perms } from '../perms';
import { idInFilter } from '../docview/conditions';
import { useDocIO } from '../resource/composables/useDocIO';
import type { CollectionParam, ExportFormat, ExportScope, MongoDoc } from '../types';

const props = defineProps<{
    target: CollectionParam | null;
    /** 打开时带入的查询条件文本 */
    filterText: string;
    /** 已勾选的文档：非空时才提供「仅导出选中」 */
    selectedDocs: MongoDoc[];
    /** 打开时的默认范围：从底部动作条的「导出选中」进来就直接选中，不用再点一次单选 */
    defaultScope?: ExportScope;
}>();

const visible = defineModel<boolean>('visible', { default: false });

const { state: ioState, exportDocs } = useDocIO();

/** 取值与后端 mongoexport.Formats 同源，label/tip 走语言包 */
const FORMATS: { value: ExportFormat; labelKey: string; tipKey: string }[] = [
    { value: 'json', labelKey: 'mongo.exportFormatJson', tipKey: 'mongo.exportFormatJsonTip' },
    { value: 'csv', labelKey: 'mongo.exportFormatCsv', tipKey: 'mongo.exportFormatCsvTip' },
];

const scope = ref<ExportScope>('condition');

watch(visible, (opened) => {
    if (opened) {
        scope.value = props.selectedDocs.length ? (props.defaultScope ?? 'condition') : 'condition';
        ioState.exported = null;
        ioState.error = '';
    }
});

/** 范围或格式换了，上一轮导出的成功/失败提示就不再对应当前选择 */
watch([scope, () => ioState.format], () => {
    ioState.exported = null;
    ioState.error = '';
});

const ns = computed(() => (props.target ? `${props.target.database}.${props.target.collection}` : ''));

/** 选中范围用的主键过滤器；缺 _id（被投影排除）时为 null，此时不允许按选中导出 */
const selectedFilter = computed(() => idInFilter(props.selectedDocs ?? []));

/** 当前查询条件的解析结果：非法时绝不退回 `{}`，否则一个写错的条件会悄悄放大成整库导出 */
const conditionFilter = computed<{ valid: boolean; value: Record<string, unknown> }>(() => {
    const text = (props.filterText ?? '').trim();
    if (!text || text === '{}') {
        return { valid: true, value: {} };
    }
    try {
        const parsed: unknown = JSON.parse(text);
        if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) {
            return { valid: false, value: {} };
        }
        return { valid: true, value: parsed as Record<string, unknown> };
    } catch {
        return { valid: false, value: {} };
    }
});

const effectiveFilter = computed<Record<string, unknown> | null>(() => {
    if (scope.value === 'selected') {
        return selectedFilter.value;
    }
    return conditionFilter.value.valid ? conditionFilter.value.value : null;
});

const effectiveFilterText = computed(() => {
    if (scope.value === 'selected') {
        return selectedFilter.value ? JSON.stringify(selectedFilter.value) : '{}';
    }
    return (props.filterText ?? '').trim() || '{}';
});

const formatTipKey = computed(() => FORMATS.find((item) => item.value === ioState.format)?.tipKey ?? FORMATS[0].tipKey);

const canExport = computed(() => Boolean(props.target) && effectiveFilter.value !== null);

async function onExport() {
    if (ioState.exporting || !props.target || effectiveFilter.value === null) {
        return;
    }
    await exportDocs(props.target, effectiveFilter.value);
}

function onBeforeClose(done: (cancel?: boolean) => void) {
    // 导出进行中不允许关闭：否则请求完成后结果会落在已关闭的面板上
    if (ioState.exporting) {
        return;
    }
    done();
}

function onClosed() {
    scope.value = 'condition';
    ioState.exported = null;
    ioState.error = '';
}
</script>

<style scoped>
.field-label {
  margin-bottom: 4px;
  font-size: var(--font-size-sm);
  color: var(--el-text-color-secondary);
}

.filter-preview {
  max-height: 96px;
  margin: 0 0 4px;
  padding: 8px 10px;
  overflow: auto;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 4px;
  background: var(--el-fill-color-light);
  font-family: var(--el-font-family-mono, monospace);
  font-size: var(--font-size-xs);
  line-height: 1.6;
  word-break: break-all;
  white-space: pre-wrap;
}
</style>
