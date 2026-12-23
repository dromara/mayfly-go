<template>
    <el-dialog :title="t('es.makeSearchParam')" v-model="visible" :width="state.searchBoxWidth" class="es-search-form-inline">
        <el-tabs v-model="state.activeName">
            <el-tab-pane :label="t('es.standardSearch')" name="standard">
                <el-card>
                    <template #header>
                        <el-space>
                            <span>{{ t('es.searchParams') }}</span>
                            <el-text type="info" size="small">{{ t('es.searchParamsDesc') }}</el-text>
                        </el-space>
                    </template>
                    <el-button v-if="state.queryParams.length == 0" size="small" @click="onAddParam" type="primary" icon="plus">{{
                        t('common.add')
                    }}</el-button>
                    <div v-for="item in state.queryParams" :key="item.uuid">
                        <el-form :inline="true" :model="item">
                            <el-form-item>
                                <el-switch v-model="item.enable" inline-prompt />
                            </el-form-item>
                            <el-form-item>
                                <el-select v-model="item.type">
                                    <el-option v-for="p in paramTypes" :key="p" :label="p" :value="p" />
                                </el-select>
                            </el-form-item>
                            <el-form-item>
                                <el-select filterable v-model="item.field" class="field-select">
                                    <el-option v-for="f in fields" :key="f" :label="f" :value="f" />
                                </el-select>
                            </el-form-item>
                            <el-form-item>
                                <el-select filterable v-model="item.matchType">
                                    <el-option v-for="d in matchTypes" :key="d" :label="d" :value="d" />
                                </el-select>
                            </el-form-item>
                            <el-form-item v-if="item.matchType !== 'range'">
                                <el-input
                                    v-model.trim="item.value"
                                    :placeholder="item.matchType === 'terms' || item.type === 'should' ? t('common.MultiPlaceholder') : ''"
                                />
                            </el-form-item>
                            <el-form-item>
                                <el-button link @click="onAddParam" type="primary" icon="plus" />
                            </el-form-item>
                            <el-form-item>
                                <el-button link @click="onCopyParam(item)" type="primary" icon="CopyDocument" />
                            </el-form-item>
                            <el-form-item>
                                <el-button link @click="onDelParam(item.uuid)" type="danger" icon="delete" />
                            </el-form-item>
                            <div v-if="item.matchType === 'range'">
                                <el-form-item>
                                    <el-select v-model="item.gtType" class="es-range-select">
                                        <el-option value="gt">gt &gt;</el-option>
                                        <el-option value="gte">gte &gt;=</el-option>
                                    </el-select>
                                </el-form-item>
                                <el-form-item>
                                    <el-input class="es-range-input" v-model.trim="item.gtValue" placeholder="> or >=" />
                                </el-form-item>
                                <el-form-item>
                                    <el-select v-model="item.ltType" class="es-range-select">
                                        <el-option value="lt">lt &lt;</el-option>
                                        <el-option value="lte">lte &lt;=</el-option>
                                    </el-select>
                                </el-form-item>
                                <el-form-item>
                                    <el-input class="es-range-input" v-model.trim="item.ltValue" placeholder="< or <=" />
                                </el-form-item>
                            </div>
                        </el-form>
                    </div>
                </el-card>

                <el-card :header="t('es.sortParams')">
                    <el-button v-if="state.sortParams.length == 0" size="small" @click="onAddSort" type="primary" icon="plus">{{ t('common.add') }}</el-button>

                    <div v-for="item in state.sortParams" :key="item.uuid">
                        <el-form :inline="true" :model="item">
                            <el-form-item>
                                <el-switch v-model="item.enable" inline-prompt></el-switch>
                            </el-form-item>
                            <el-form-item>
                                <el-select filterable v-model="item.field" class="field-select">
                                    <el-option v-for="f in fields" :key="f" :label="f" :value="f" />
                                </el-select>
                            </el-form-item>
                            <el-form-item>
                                <el-select filterable v-model="item.order">
                                    <el-option v-for="t in orderTypes" :key="t" :label="t" :value="t" />
                                </el-select>
                            </el-form-item>
                            <el-form-item>
                                <el-button link @click="onAddSort" type="primary" icon="plus" />
                            </el-form-item>
                            <el-form-item>
                                <el-button link @click="onDelSort(item.uuid)" type="danger" icon="delete" />
                            </el-form-item>
                        </el-form>
                    </div>
                </el-card>

                <el-card :header="t('es.otherParams')">
                    <el-form label-width="200px" label-position="left">
                        <el-form-item label="track_total_hits">
                            <el-checkbox v-model="state.track_total_hits" />
                        </el-form-item>
                        <el-form-item label="minimum_should_match">
                            <el-input-number size="small" v-model="state.minimum_should_match" :min="1" :max="10" />
                        </el-form-item>
                    </el-form>
                </el-card>
            </el-tab-pane>
            <el-tab-pane :label="t('es.AggregationSearch')" name="aggs">{{ t('common.developing') }}</el-tab-pane>
            <el-tab-pane :label="t('es.SqlSearch')" name="sql">{{ t('common.developing') }}</el-tab-pane>
        </el-tabs>

        <template #footer>
            <div>
                <el-button size="small" @click="onClearParam" icon="refresh">{{ t('common.reset') }}</el-button>
                <el-button size="small" @click="visible = false" icon="close">{{ t('common.close') }}</el-button>
                <el-button size="small" @click="onSearch" type="primary" icon="search">{{ t('common.search') }}</el-button>
            </div>
        </template>
    </el-dialog>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n';
import { reactive, ref, watch } from 'vue';
import { randomUuid } from '@/common/utils/string';
import MonacoEditorBox from '@/components/monaco/MonacoEditorBox';
import { Msg } from '@/hooks/useI18n';
import { esApi } from '@/views/ops/es/api';

const { t } = useI18n();

/**
 * ES 查询速查（本弹窗字段语义参考）
 * bool 子句：must 必须满足且计分（AND）；should 任一满足（OR，默认计分，minimum_should_match 控制个数）；must_not 必须不满足（不计分）。
 * 匹配方式：match 分词匹配（text 全文） / match_phrase 短语连续 / term 精确不分词（keyword/boolean/number） /
 *          terms 多值任一（类比 IN，逗号分隔） / exists 字段存在 / wildcard 通配（* ?，大数据量慎用） / range 数值或日期区间。
 * 查询骨架：{ query: { bool: { must: [], should: [], must_not: [], minimum_should_match } },
 *            sort: { field: { order: 'desc' } }, aggs: {}, from: 0, size: 25, track_total_hits: true }
 * 聚合：size:0 只取统计；指标聚合 avg/sum/min/max/value_count/cardinality；
 *      桶聚合 terms/date_histogram/range/histogram，可嵌套并支持 order。
 */

const defaultSearch: {
    sort: Record<string, { order: string }>;
    query: { bool: { must: Record<string, unknown>[]; should: Record<string, unknown>[]; must_not: Record<string, unknown>[]; minimum_should_match?: number } };
    aggs: Record<string, unknown>;
    track_total_hits?: boolean;
} = {
    sort: {},
    query: { bool: { must: [], should: [], must_not: [] } },
    aggs: {},
};

interface Props {
    instCode: string;
    idxName: string;
}

const fields = ref<string[]>([]);
let mappingSeq = 0;

const props = defineProps<Props>();

const emit = defineEmits(['search']);

const visible = defineModel<boolean>('visible');

/** 拉取索引 mapping 字段：可选字段（含子字段）供筛选条件下拉使用；失败时置空，不阻断筛选弹窗 */
const loadFields = async () => {
    if (!props.idxName) {
        fields.value = [];
        return;
    }
    const seq = ++mappingSeq;
    try {
        const mp = await esApi.proxyReq<Record<string, { mappings?: { properties?: Record<string, { fields?: Record<string, unknown> }> } }>>(
            'get',
            props.instCode,
            `/${props.idxName}/_mappings`
        );
        if (seq !== mappingSeq) {
            return;
        }
        const properties = mp?.[props.idxName]?.mappings?.properties ?? {};
        const data = ['_id'];
        for (const key in properties) {
            data.push(key);
            const item = properties[key];
            if (item?.fields) {
                for (const f in item.fields) {
                    data.push(`${key}.${f}`);
                }
            }
        }
        fields.value = data;
    } catch {
        if (seq === mappingSeq) {
            fields.value = [];
        }
    }
};

watch(
    [visible, () => props.idxName],
    ([isVisible]) => {
        if (isVisible) {
            void loadFields();
            return;
        }
        // 关闭即作废在途 mapping 请求，避免下次打开时被旧回包覆盖
        mappingSeq++;
    },
    { immediate: true }
);

const paramTypes = ['must', 'should', 'must_not'] as const;
const matchTypes = ['match', 'match_phrase', 'term', 'terms', 'exists', 'wildcard', 'range'] as const;
const orderTypes = ['asc', 'desc'] as const;
const gtTypes = ['gt', 'gte'] as const;
const ltTypes = ['lt', 'lte'] as const;

type searchParam = {
    uuid: string; // 唯一id
    enable: boolean; // 是否启用，启用后才应用到搜索
    type: (typeof paramTypes)[number];
    field: string;
    matchType: (typeof matchTypes)[number];
    value: string;
    gtType: (typeof gtTypes)[number];
    gtValue: string;
    ltType: (typeof ltTypes)[number];
    ltValue: string;
};

type sortParam = {
    uuid: string; // 唯一id
    enable: boolean; // 是否启用，启用后才应用到搜索
    field: string;
    order: (typeof orderTypes)[number];
};

const state = reactive({
    searchBoxWidth: '720px',
    queryParams: [] as searchParam[],
    sortParams: [] as sortParam[],
    search: defaultSearch,
    minimum_should_match: 1,
    track_total_hits: false,

    activeName: 'standard',
});

const onAddParam = () => {
    state.queryParams.push({
        uuid: randomUuid(),
        enable: true,
        type: 'must',
        field: '',
        matchType: 'term',
        value: '',
        gtType: 'gt',
        gtValue: '',
        ltType: 'lt',
        ltValue: '',
    });
};

const onCopyParam = (item: searchParam) => {
    state.queryParams.push({ ...item, uuid: randomUuid() });
};

const onDelParam = (uuid: string) => {
    state.queryParams = state.queryParams.filter((item) => item.uuid !== uuid);
};
const onAddSort = () => {
    state.sortParams.push({
        uuid: randomUuid(),
        enable: true,
        field: '',
        order: 'asc',
    });
};

const onDelSort = (uuid: string) => {
    state.sortParams = state.sortParams.filter((item) => item.uuid !== uuid);
};

const onClearParam = () => {
    // 清空查询条件
    state.queryParams = [];
    state.sortParams = [];
    state.minimum_should_match = 1;
    state.track_total_hits = false;
};

const onSearch = () => {
    parseParams();
    MonacoEditorBox({
        content: JSON.stringify(state.search, null, 2),
        title: t('es.searchParamsPreview'),
        language: 'json',
        width: state.searchBoxWidth,
        canChangeLang: false,
        options: { wordWrap: 'on', tabSize: 2, readOnly: false }, // 自动换行
        confirmFn: (val: string) => {
            try {
                emit('search', JSON.parse(val));
            } catch {
                Msg.error('common.invalidJson');
            }
        },
    });
};

const parseParams = () => {
    // 组装查询条件并emit search事件
    const must: Record<string, unknown>[] = [];
    const should: Record<string, unknown>[] = [];
    const must_not: Record<string, unknown>[] = [];
    const sort: Record<string, { order: string }> = {};

    for (const item of state.queryParams) {
        const valueText = item.value.trim();
        const gtValue = item.gtValue.trim();
        const ltValue = item.ltValue.trim();
        const isExists = item.matchType === 'exists';
        const isRange = item.matchType === 'range';
        if (!item.enable || !item.field) {
            continue;
        }
        if (isExists) {
            // exists 只判断字段存在，不需要值
        } else if (isRange) {
            if (!gtValue && !ltValue) {
                continue;
            }
        } else if (!valueText) {
            continue;
        }

        let match: Record<string, unknown>;
        if (isExists) {
            match = { exists: { field: item.field } };
        } else if (isRange) {
            const range: Record<string, string> = {};
            if (gtValue) {
                range[item.gtType] = gtValue;
            }
            if (ltValue) {
                range[item.ltType] = ltValue;
            }
            match = {
                range: {
                    [item.field]: range,
                },
            };
        } else {
            // wildcard 自动补全通配符（只作用于本次查询，不回写表单输入）
            const rawValue = item.matchType === 'wildcard' && !item.value.includes('*') && !item.value.includes('?') ? `*${item.value}*` : item.value;
            const value: string | string[] =
                item.matchType === 'terms'
                    ? rawValue
                          .split(',')
                          .map((v) => v.trim())
                          .filter((v) => v !== '')
                    : rawValue;
            match = {
                [item.matchType]: {
                    [item.field]: value,
                },
            };
        }

        switch (item.type) {
            case 'must':
                must.push(match);
                break;
            case 'should':
                should.push(match);
                break;
            case 'must_not':
                must_not.push(match);
                break;
        }
    }

    state.search.query = { bool: { must, should, must_not } };

    // 排序
    state.sortParams.forEach((item) => {
        if (item.enable && item.field) {
            sort[item.field] = { order: item.order };
        }
    });
    state.search.sort = sort;

    // track_total_hits
    if (state.track_total_hits) {
        state.search['track_total_hits'] = true;
    } else {
        delete state.search['track_total_hits'];
    }

    // minimum_should_match 需要结合should使用，默认为1，表示至少一个should条件满足
    if (should.length > 0) {
        state.search.query.bool['minimum_should_match'] = Math.max(1, state.minimum_should_match);
    } else {
        delete state.search.query.bool['minimum_should_match'];
    }
};
</script>

<style scoped>
.es-search-form-inline * {
  border-radius: 3px;
}
.es-search-form-inline .el-card {
  margin-bottom: 10px;
}
.es-search-form-inline .el-card .el-card__header {
  padding: 10px;
}
.es-search-form-inline .el-input {
  --el-input-width: 150px;
}
.es-search-form-inline .es-range-input {
  --el-input-width: 240px;
}
.es-search-form-inline .el-select {
  --el-select-width: 100px;
  font-size: var(--font-size);
}
.es-search-form-inline .es-range-select {
  --el-select-width: 70px;
}
.es-search-form-inline .field-select {
  --el-select-width: 150px;
}
.es-search-form-inline .el-form {
  margin-bottom: 10px;
}
.es-search-form-inline .el-form-item {
  margin-right: 5px;
  margin-bottom: 5px;
}
.es-search-form-inline .el-input-number {
  width: 80px;
}
</style>
