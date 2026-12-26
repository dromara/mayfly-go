<template>
    <div class="machine-terminal-tab h-full flex flex-col">
        <!-- Terminal body -->
        <div class="terminal-body flex-1 min-h-0">
            <!-- SSH 用默认窗格内容；RDP 等非 SSH 协议通过作用域插槽接入多窗格容器 -->
            <TerminalPanes
                ref="terminalRef"
                :mount-init="false"
                @status-change="onStatusChange"
                :socket-url="socketUrl"
                :machine-code="machineCode"
                :auth-cert-code="authCertCode"
                :file-id="0"
                :variant="variant"
            >
                <template v-if="variant != MachineProtocolEnum.Ssh.value" #pane="{ register, setStatus }">
                    <MachineRdp
                        :ref="register"
                        :machine-code="machineCode"
                        :auth-cert="authCertCode"
                        :variant="variant"
                        class="h-full w-full"
                        @status-change="(status: TerminalStatus) => setStatus(status)"
                    />
                </template>
            </TerminalPanes>
        </div>
    </div>
</template>

<script lang="ts" setup>
import MachineRdp from '@/components/terminal-rdp/MachineRdp.vue';
import TerminalPanes from '@/components/terminal/TerminalPanes.vue';
import { TerminalStatus, TerminalStatusEnum } from '@/components/terminal/common';
import { getMachineTerminalSocketUrl } from '@/views/ops/machine/api';
import { MachineProtocolEnum } from '@/views/ops/machine/enums';
import { updateTabComponentProps } from '@/views/ops/resource';
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';

const props = defineProps<{
    tabKey?: string;
    machineCode: string;
    authCertCode: string;
    variant: string; // Machine variant
}>();

const terminalRef = ref();
const status = ref<TerminalStatus>(TerminalStatusEnum.Disconnected.value);
let fitTimer: ReturnType<typeof setTimeout> | null = null;

// 映射终端状态到 tab 标签状态
const getTabStatus = (terminalStatus: number): string => {
    switch (terminalStatus) {
        case TerminalStatusEnum.Connected.value:
            return 'connected';
        case TerminalStatusEnum.NoConnected.value:
            return 'disconnected';
        case TerminalStatusEnum.Error.value:
            return 'error';
        case TerminalStatusEnum.Disconnected.value:
        default:
            return 'disconnected';
    }
};

// Watch status changes and update tab component props
watch(status, (newStatus: number) => {
    if (props.tabKey) {
        updateTabComponentProps(props.tabKey, {
            status: getTabStatus(newStatus),
        });
    }
});

// Compute socket URL
const socketUrl = computed(() => {
    return getMachineTerminalSocketUrl(props.authCertCode);
});

onMounted(() => {
    // Auto-connect terminal on mount
    nextTick(() => {
        handleReconnect();
        fitTimer = setTimeout(() => {
            fitTimer = null;
            fitTerminal();
        }, 300);
    });
});

onBeforeUnmount(() => {
    if (fitTimer) {
        clearTimeout(fitTimer);
        fitTimer = null;
    }
});

const onStatusChange = (statusValue: TerminalStatus) => {
    status.value = statusValue;
};

const handleReconnect = () => {
    terminalRef.value?.init?.();
};

const fitTerminal = () => {
    terminalRef.value?.fitTerminal?.();
};

const close = () => {
    terminalRef.value?.close?.();
};

const focus = () => {
    terminalRef.value?.focus?.();
};

const blur = () => {
    terminalRef.value?.blur?.();
};

defineExpose({
    onRefresh: handleReconnect,
    onActivate: focus,
    onResize: fitTerminal,
    close,
    fitTerminal,
    focus,
    blur,
});
</script>

<style scoped>
.machine-terminal-tab {
    height: 100%;
    display: flex;
    flex-direction: column;
}

.terminal-body {
    overflow: hidden;
}
</style>
