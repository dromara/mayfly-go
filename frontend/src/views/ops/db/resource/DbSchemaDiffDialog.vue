<template>
    <el-dialog
        v-model="visible"
        width="80%"
        :title="$t('db.schemaDiff')"
        :close-on-click-modal="false"
        :destroy-on-close="true"
        body-class="h-[70vh]"
        append-to-body
    >
        <!--
            面板等库名候选取完（无论成败）再挂载：srcDb 是从 srcDbs[0] 初始化出来的，
            先挂载再回填会让面板带着空库名跑一轮按库取数（后端 db 必填→「db cannot be empty」），
            用户看到的是刚打开就弹一条莫名报错。取完再挂，中间给 loading 占位。
        -->
        <DbSchemaDiff v-if="visible && ready" :src-db-code="dbCode" :src-dbs="dbs" />
        <div v-else-if="visible" v-loading="true" class="min-h-[240px] h-full" />
    </el-dialog>
</template>

<script lang="ts" setup>
import { ref, watch } from 'vue';
import DbSchemaDiff from '../pages/DbSchemaDiff.vue';
import { getDbNames } from '../core/dbCache';
import type { DbRecordOpParams } from './dbManage';

/** 库记录的「库表结构对比」浮层（源库=当前库记录，目标库在面板里选） */
const visible = defineModel<boolean>('visible', { default: false });

const props = defineProps<DbRecordOpParams>();

const dbs = ref<string[]>([]);

// 候选取数是否结束（成功或失败都算）：失败时 dbs 为空，面板仍要能挂载展示源库路径
const ready = ref(false);

// 请求序号：快速关/开时丢弃旧响应，避免旧候选覆盖重开后的取数
let namesSeq = 0;

watch(
    visible,
    async (val) => {
        const seq = ++namesSeq;
        if (!val) {
            dbs.value = [];
            ready.value = false;
            return;
        }
        ready.value = false;
        try {
            const names = (await getDbNames({ getDatabaseMode: props.getDatabaseMode, database: props.database, authCertName: props.authCertName })) ?? [];
            if (seq === namesSeq) {
                dbs.value = names;
            }
        } catch {
            // 拿不到库名时面板自己会提示需要选择源库，不在这里吞成异常态
            if (seq === namesSeq) {
                dbs.value = [];
            }
        } finally {
            if (seq === namesSeq) {
                ready.value = true;
            }
        }
    },
    { immediate: true }
);
</script>
