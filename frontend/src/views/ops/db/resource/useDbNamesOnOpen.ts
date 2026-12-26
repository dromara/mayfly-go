import { ref, watch, type Ref } from 'vue';
import { getDbNames } from '../core/dbCache';

/** 取库名候选所需字段（库记录的 DbRecordOpParams 天然满足） */
export interface DbNamesSource {
    getDatabaseMode?: number;
    database?: string;
    authCertCode?: string;
}

/**
 * 浮层打开时取库名候选（筛选 / 目标库选择用），关闭即清空。
 *
 * - 每次打开重新取：库名列表可能因凭证/实例配置变化而不同，缓存会让筛选下拉漏项；
 * - 请求序号：快速关/开时丢弃旧响应，避免旧候选覆盖重开后的取数；
 * - ready 标记取数是否结束（成功或失败都算）：依赖候选的面板等它为真再挂载，
 *   避免带着空库名先跑一轮按库取数（后端 db 必填 → 刚打开就弹「db cannot be empty」）。
 */
export function useDbNamesOnOpen(source: DbNamesSource, visible: Ref<boolean>) {
    const dbs = ref<string[]>([]);
    const ready = ref(false);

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
                const names = (await getDbNames(source)) ?? [];
                if (seq === namesSeq) {
                    dbs.value = names;
                }
            } catch {
                // 拿不到库名时保持空列表：调用方按「候选为空」降级展示（提示选择源库 / 筛选留空），
                // 不在这里吞成异常态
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

    return { dbs, ready };
}
