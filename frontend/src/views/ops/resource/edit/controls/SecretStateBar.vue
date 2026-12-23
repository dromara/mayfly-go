<template>
    <!-- 敏感值状态条：已配置/待清空徽标 + 清空/撤销按钮（password / tlsMaterial 共用） -->
    <el-tag v-if="cleared" type="warning" size="small" class="shrink-0">{{ $t('resource.secretWillClear') }}</el-tag>
    <el-tag v-else-if="configured && !filled" type="success" size="small" class="shrink-0">{{ $t('resource.secretConfigured') }}</el-tag>
    <el-button v-if="configured && !cleared" link type="danger" size="small" class="shrink-0" @click="emit('clear')">
        {{ $t('resource.clearSecret') }}
    </el-button>
    <el-button v-if="cleared" link type="primary" size="small" class="shrink-0" @click="emit('undo')">
        {{ $t('resource.undoClear') }}
    </el-button>
</template>

<script lang="ts" setup>
/**
 * 敏感值状态条（共享控件，两处消费：SecretFieldControl 行内 / TlsMaterialControl 底部）
 * 只负责状态展示与动作上抛，值/清空状态的写入由 useSecretControl 统一维护。
 */
defineProps<{
    configured?: boolean;
    cleared?: boolean;
    /** 当前输入框是否有新输入（有则已配置徽标让位） */
    filled?: boolean;
}>();

const emit = defineEmits<{
    clear: [];
    undo: [];
}>();
</script>
