<template>
    <div class="ddl-preview">
        <div class="ddl-preview__header">
            <span class="ddl-preview__title">{{ $t('db.teDdlPreview') }}</span>
            <div class="ddl-preview__actions">
                <el-button size="small" @click="handleCopy" :disabled="!ddl">
                    <SvgIcon name="DocumentCopy" :size="14" /> {{ $t('db.teDdlCopy') }}
                </el-button>
                <el-button size="small" @click="handleFormat" :disabled="!ddl">
                    <SvgIcon name="MagicStick" :size="14" /> {{ $t('db.teDdlFormat') }}
                </el-button>
            </div>
        </div>
        <div class="ddl-preview__content">
            <div v-if="!ddl" class="ddl-preview__empty">
                <el-empty :description="$t('db.teDdlEmpty')" :image-size="80" />
            </div>
            <div v-else class="ddl-preview__code">
                <pre><code>{{ displayDdl }}</code></pre>
            </div>
        </div>
    </div>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import SvgIcon from '@/components/svg-icon/index.vue';
import { copyToClipboard } from '@/common/utils/string';
import { Msg } from '@/hooks/useI18n';

const { t } = useI18n();

interface Props {
    ddl: string;
}

const props = defineProps<Props>();
const emit = defineEmits<{ (e: 'update:ddl', value: string): void }>();

const formattedDdl = ref('');
const displayDdl = computed(() => formattedDdl.value || props.ddl);
// DDL 随表单变化：清掉旧的手动格式化结果，避免继续显示过期的格式化文本
watch(() => props.ddl, () => { formattedDdl.value = ''; });

async function handleCopy() {
    // 剪贴板兜底（HTTP 环境降级 execCommand）与成功/失败提示统一由公共工具负责
    await copyToClipboard(displayDdl.value);
}

function handleFormat() {
    const keywords = [
        'SELECT',
        'FROM',
        'WHERE',
        'CREATE',
        'TABLE',
        'ALTER',
        'DROP',
        'INDEX',
        'PRIMARY KEY',
        'FOREIGN KEY',
        'NOT NULL',
        'DEFAULT',
        'AUTO_INCREMENT',
        'COMMENT',
        'ENGINE',
        'CHARSET',
        'ORDER BY',
    ];
    let formatted = props.ddl;
    keywords.forEach((kw) => {
        formatted = formatted.replace(new RegExp(`\\b${kw}\\b`, 'gi'), `\n${kw}`);
    });
    formatted = formatted.replace(/^\n/, '').trim();
    formattedDdl.value = formatted;
    emit('update:ddl', formatted);
    Msg.success(t('db.teDdlFormatSuccess'));
}
</script>

<style scoped>
.ddl-preview {
  display: flex;
  flex-direction: column;
  height: 100%;
  border: 1px solid var(--el-border-color-light);
  border-radius: 4px;
}
.ddl-preview__header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 8px 12px;
  background: var(--el-fill-color-light);
  border-bottom: 1px solid var(--el-border-color-light);
}
.ddl-preview__title {
  font-weight: 600;
  font-size: var(--font-size-base);
}
.ddl-preview__actions {
  display: flex;
  gap: 8px;
}
.ddl-preview__content {
  flex: 1;
  overflow: auto;
  padding: 12px;
}
.ddl-preview__empty {
  display: flex;
  justify-content: center;
  align-items: center;
  height: 200px;
}
.ddl-preview__code pre {
  margin: 0;
  padding: 12px;
  background: var(--el-fill-color-darker);
  border-radius: 4px;
  overflow: auto;
  font-family: "Monaco", "Menlo", "Courier New", monospace;
  font-size: var(--font-size-sm);
  line-height: 1.6;
}
.ddl-preview__code pre code {
  color: var(--el-text-color-primary);
  white-space: pre-wrap;
  word-break: break-all;
}
</style>
