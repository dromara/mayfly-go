<template>
    <div>
        <el-dialog destroy-on-close :before-close="handleClose" v-model="dialogVisible" :close-on-click-modal="false" top="5vh" width="65%">
            <template #header>
                <!-- 机器上的绝对路径通常很长，截断显示但保留完整值可查 -->
                <div class="flex min-w-0 items-center gap-2">
                    <span class="truncate font-medium" :title="path">{{ title || path }}</span>
                    <el-tag v-if="isDirty" size="small" type="warning" effect="light">{{ $t('machine.unsavedBadge') }}</el-tag>
                </div>
            </template>

            <div v-loading="loadingContent">
                <monaco-editor :can-change-mode="true" v-model="fileContent" :language="fileType" />
            </div>

            <template #footer>
                <el-button @click="handleClose">{{ $t('common.cancel') }}</el-button>
                <el-button v-loading="saveing" :disabled="!isDirty" v-auth="FILE_PERM.write" type="primary" @click="updateContent">
                    {{ $t('common.save') }}
                </el-button>
            </template>
        </el-dialog>
    </div>
</template>

<script lang="ts" setup>
import { Msg, useI18nConfirm } from '@/hooks/useI18n';
import { computed, defineAsyncComponent, reactive, ref, toRefs, watch } from 'vue';
import { machineApi } from '../api';
import { FILE_PERM } from './constants';
import { getFileLanguage } from './utils/fileLang';

const MonacoEditor = defineAsyncComponent(() => import('@/components/monaco/MonacoEditor.vue'));

const props = defineProps({
    variant: { type: String, default: 'ssh' },
    title: { type: String, default: '' },
    machineCode: { type: String, default: '' },
    authCertName: { type: String },
    fileId: { type: Number, default: 0 },
    path: { type: String, default: '' },
});

// 保存成功后通知宿主刷新当前行（mtime/size 不会停留在旧值）
const emit = defineEmits(['saved']);

const dialogVisible = defineModel<boolean>('visible', { default: false });

const updateFileContent = machineApi.updateFileContent;

const saveing = ref(false);
const loadingContent = ref(false);
const fileContent = ref('');

// 本次打开时从服务端读到的内容，作为「有无未保存修改」的基线
const loadedContent = ref('');

const state = reactive({
    fileType: '',
});

const { fileType } = toRefs(state);

const isDirty = computed(() => dialogVisible.value && (fileContent.value ?? '') !== loadedContent.value);

// 读文件请求代际号：重开/切文件时丢弃旧响应，避免旧文件内容覆盖新弹层
let contentSeq = 0;

const getFileContent = async () => {
    const seq = ++contentSeq;
    fileContent.value = '';
    loadedContent.value = '';
    state.fileType = getFileLanguage(props.path);
    loadingContent.value = true;
    try {
        const res = await machineApi.fileContent.request({
            fileId: props.fileId,
            path: props.path,
            machineCode: props.machineCode,
            authCertName: props.authCertName ?? '',
            variant: props.variant,
        });
        if (seq !== contentSeq) return;
        fileContent.value = res ?? '';
        // 取内容失败时内容与基线同为空，不会把空内容误判成未保存修改；成功时以服务端内容为基线
        loadedContent.value = fileContent.value;
    } catch {
        // 失败已由统一请求层提示，保持空内容且不标脏
    } finally {
        if (seq === contentSeq) {
            loadingContent.value = false;
        }
    }
};

// 重开同一路径（props 未变但 visible 由 false→true）也必须重新拉取内容
watch(
    [dialogVisible, () => props.fileId, () => props.path, () => props.machineCode, () => props.authCertName, () => props.variant],
    ([visible]) => {
        if (visible) {
            void getFileContent();
        } else {
            // 关闭后丢弃在途响应，避免影响下次打开时的基线
            contentSeq++;
            loadingContent.value = false;
        }
    },
    { immediate: true }
);

/**
 * 关闭弹层：内容有未保存修改时先二次确认，避免误按 Esc 直接丢改动
 */
const handleClose = async () => {
    if (isDirty.value) {
        if (!(await useI18nConfirm('machine.unsavedCloseConfirm'))) {
            // 取消或关掉弹窗：不继续后续操作
            return;
        }
    }
    dialogVisible.value = false;
};

const updateContent = async () => {
    if (saveing.value) return;
    saveing.value = true;
    try {
        await updateFileContent.request({
            content: fileContent.value ?? '',
            fileId: props.fileId,
            path: props.path,
            machineCode: props.machineCode,
            authCertName: props.authCertName ?? '',
            variant: props.variant,
        });
        Msg.saveSuccess();
        // 先归基线再关闭，否则关闭会被脏检查二次拦住
        loadedContent.value = fileContent.value ?? '';
        emit('saved');
        dialogVisible.value = false;
    } catch {
        // 失败已由统一请求层提示；保留编辑内容与脏标记，便于重试
    } finally {
        saveing.value = false;
    }
};
</script>
