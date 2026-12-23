<template>
    <div class="terminal-wrapper h-full min-h-0">
        <TerminalPanes :socket-url="socketUrl" />
    </div>
</template>

<script lang="ts" setup>
import { computed } from 'vue';
import { useRoute } from 'vue-router';
import TerminalPanes from '@/components/terminal/TerminalPanes.vue';
import { getMachineTerminalSocketUrl } from './api';

const route = useRoute();

// query 参数可能是数组/空值，收敛为字符串再入 URL 拼接
const socketUrl = computed(() => {
    const ac = route.query.ac;
    return getMachineTerminalSocketUrl(typeof ac === 'string' ? ac : '');
});
</script>
