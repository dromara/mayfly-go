<template>
    <el-container class="layout-container">
        <Aside />
        <el-container class="flex-center layout-backtop">
            <Header />
            <Main />
        </el-container>
    </el-container>
</template>

<script lang="ts" setup name="layoutDefaults">
import { defineAsyncComponent } from 'vue';

const Aside = defineAsyncComponent(() => import('@/layout/component/aside.vue'));
const Header = defineAsyncComponent(() => import('@/layout/component/header.vue'));
const Main = defineAsyncComponent(() => import('@/layout/component/main.vue'));
</script>
