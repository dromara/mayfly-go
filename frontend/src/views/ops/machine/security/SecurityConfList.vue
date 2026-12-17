<template>
    <div class="card h-full">
        <!--
            命令管控规则已并入「授权策略」（machine.command，作用域 = 资源树任意层级），
            本页只剩主机公钥信任列表。机器列表的「主机密钥」入口携带的 ?tab=hostKey
            参数因此不再需要（无标签页可切换），保留兼容不报错即可。
        -->
        <HostKeyList />
    </div>
</template>

<script lang="ts" setup>
import { defineAsyncComponent } from 'vue';

const HostKeyList = defineAsyncComponent(() => import('./HostKeyList.vue'));
</script>
