<template>
    <div class="component-container gap-[8px]">
        <div class="card p-2!">
            <el-row :gutter="5">
                <el-col :span="4">
                    <el-input :placeholder="$t('docker.imageName')" v-model="params.name" plain clearable></el-input>
                </el-col>

                <el-col :span="4">
                    <EnumSelect v-model="params.state" :enums="ImageStateEnum" :placeholder="$t('docker.status')" clearable />
                </el-col>

                <el-col :span="4">
                    <div class="flex items-center gap-2">
                        <el-button @click="getImages" type="primary" icon="refresh" circle plain></el-button>
                        <el-upload action="" :http-request="uploadImage" :headers="{ token }" :show-file-list="false" name="file">
                            <el-button type="primary" icon="upload" circle plain></el-button>
                        </el-upload>
                    </div>
                </el-col>
            </el-row>
        </div>

        <el-table :data="filterTableDatas" v-loading="state.loadingImages">
            <el-table-column prop="id" label="ID" :min-width="100" show-overflow-tooltip>
                <template #default="{ row }">
                    <el-link type="primary" underline="never">
                        {{ formatImageId(row.id) }}
                    </el-link>
                </template>
            </el-table-column>

            <el-table-column prop="tags" :label="$t('docker.tag')" :min-width="250">
                <template #default="{ row }">
                    <el-tag v-for="tag in row.tags ?? []" :key="tag" type="primary">{{ tag || '-' }}</el-tag>
                </template>
            </el-table-column>

            <el-table-column prop="size" :label="$t('docker.size')" :min-width="60">
                <template #default="{ row }">
                    {{ formatByteSize(row.size) }}
                </template>
            </el-table-column>

            <el-table-column prop="createTime" :label="$t('common.createTime')" width="160">
                <template #default="scope">
                    {{ formatDate(scope.row.createTime) }}
                </template>
            </el-table-column>

            <el-table-column prop="isUse" :label="$t('common.status')" :min-width="50">
                <template #default="{ row }">
                    <!-- 后端 isUse 为 bool，EnumTag 枚举值为 0/1，显式映射避免布尔值无法命中 -->
                    <EnumTag :enums="ImageStateEnum" :value="row.isUse ? ImageStateEnum.Used.value : ImageStateEnum.UnUsed.value" />
                </template>
            </el-table-column>

            <el-table-column :label="$t('common.operation')" width="130">
                <template #default="{ row }">
                    <el-button @click="exportImage(row)" type="warning" link plain>{{ $t('docker.export') }}</el-button>

                    <el-popconfirm :title="$t('docker.stopImageConfirm')" @confirm="imageRemove(row)" width="170">
                        <template #reference>
                            <el-button :disabled="row.isUse" type="danger" link plain>
                                {{ $t('common.delete') }}
                            </el-button>
                        </template>
                    </el-popconfirm>
                </template>
            </el-table-column>
        </el-table>
    </div>
</template>

<script lang="ts" setup>
import config from '@/common/config';
import { joinClientParams } from '@/common/request';
import { downloadFile } from '@/common/utils/file';
import { formatByteSize, formatDate } from '@/common/utils/format';
import { getToken } from '@/common/utils/storage';
import { fuzzyMatchField } from '@/common/utils/string';
import EnumSelect from '@/components/enum-select/EnumSelect.vue';
import EnumTag from '@/components/enum-tag/EnumTag.vue';
import { Msg } from '@/hooks/useI18n';
import { computed, onBeforeUnmount, onMounted, reactive, toRefs } from 'vue';
import { dockerApi } from '../api';
import { ImageStateEnum } from '../enums';
import type { DockerImageItem } from '../types';

const props = defineProps({
    code: {
        type: String,
        default: '',
    },
});

const state = reactive({
    params: {
        code: '',
        name: '',
        state: null as number | null,
    },
    loadingImages: false,
    images: [] as DockerImageItem[],
});

const { params } = toRefs(state);

const token = getToken();
let refreshTimer: ReturnType<typeof setTimeout> | undefined;

const formatImageId = (id: string) => {
    const raw = id.includes(':') ? id.split(':')[1] : id;
    return raw ? raw.slice(0, 12) : '-';
};

onMounted(() => {
    void getImages();
});

onBeforeUnmount(() => {
    if (refreshTimer) {
        clearTimeout(refreshTimer);
        refreshTimer = undefined;
    }
});

const filterTableDatas = computed(() => {
    let tables: DockerImageItem[] = state.images;
    const nameSearch = state.params.name;
    const stateSearch = state.params.state;

    if (stateSearch != null) {
        tables = tables.filter((table) => {
            const used = table.isUse ? ImageStateEnum.Used.value : ImageStateEnum.UnUsed.value;
            return used === stateSearch;
        });
    }

    if (nameSearch) {
        tables = fuzzyMatchField(nameSearch, tables, (table) => table.tags?.[0] ?? '');
    }

    return tables;
});

let imagesSeq = 0;
const getImages = async () => {
    if (!props.code) {
        return;
    }
    const seq = ++imagesSeq;
    state.params.code = props.code;
    state.loadingImages = true;
    try {
        const res = await dockerApi.images.request(state.params);
        if (seq !== imagesSeq) return;
        state.images = res ?? [];
    } catch {
        // 失败提示已由请求层统一 toast
    } finally {
        if (seq === imagesSeq) {
            state.loadingImages = false;
        }
    }
};

const exportImage = (row: DockerImageItem) => {
    const tag = row.tags?.[0];
    if (!tag) {
        return;
    }
    downloadFile(`${config.baseApiUrl}/docker/${props.code}/images/save?tag=${encodeURIComponent(tag)}&${joinClientParams()}`);
};

const uploadImage = (content: { file: File }) => {
    const file = content.file;
    // 直接使用文件流作为 body，不包装为 FormData
    dockerApi.imageUpload.uploadRaw(
        file,
        { code: props.code },
        {
            onSuccess: () => {
                Msg.success('docker.uploadSuccess');
                if (refreshTimer) {
                    clearTimeout(refreshTimer);
                }
                refreshTimer = setTimeout(() => {
                    refreshTimer = undefined;
                    void getImages();
                }, 1000);
            },
            onError: (error) => {
                Msg.error(error.message);
            },
        }
    );

    Msg.info('docker.imageUploading');
};

const imageRemove = async (row: DockerImageItem) => {
    try {
        await dockerApi.imageRemove.request({ code: props.code, imageId: row.id });
        Msg.deleteSuccess();
        void getImages();
    } catch {
        // 失败提示已由请求层统一 toast
    }
};
</script>

