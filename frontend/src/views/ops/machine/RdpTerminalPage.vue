<template>
    <div class="terminal-wrapper h-full min-h-0" ref="terminalWrapperRef">
        <machine-rdp ref="rdpRef" :auth-cert="state.authCert" :machine-code="state.machineCode" />
    </div>
</template>

<script lang="ts" setup>
import { useRoute } from 'vue-router';
import MachineRdp from '@/components/terminal-rdp/MachineRdp.vue';
import { computed, onMounted, ref } from 'vue';
const route = useRoute();

const rdpRef = ref<InstanceType<typeof MachineRdp> | null>(null);
const terminalWrapperRef = ref<HTMLElement | null>(null);

const state = computed(() => {
    return {
        authCert: route.query.ac as string,
        machineCode: (route.query.machineCode as string) ?? '',
    };
});

onMounted(() => {
    const width = terminalWrapperRef.value?.clientWidth ?? 0;
    const height = terminalWrapperRef.value?.clientHeight ?? 0;
    rdpRef.value?.init(width, height, false);
});
</script>
