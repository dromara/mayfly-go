import { defineStore } from 'pinia';
import { milvusApi } from '@/views/ops/milvus/api';
import { setCurrentAcName } from './authCert';

/** 按 store id 记录数据库列表刷新代际，丢弃过期响应，避免快速切换凭证/重载时旧响应覆盖新状态 */
const refreshSeqByStore = new Map<string, number>();

/**
 * Milvus 动态 store 工厂函数，支持按 tabKey 隔离状态。
 * - 不传 id 或传 'milvusStore' 时返回全局默认 store
 * - 传自定义 id（如 tabKey）时返回独立的 per-tab store
 *
 * options 必须内联在 defineStore 里：抽成独立对象会丢掉 `this` 到 state 的类型推断
 * （actions 里访问 this.dbs 等会报错），因此不为按 id 记忆化而拆出定义对象。
 */
export const useMilvusStore = (id: string = 'milvusStore') =>
    defineStore(id, {
        state: (): MilvusState => ({
            dbs: [],
            selectedDb: 'default',
            collections: [],
            selectedCollection: '',
            authCertName: '',
        }),
        actions: {
            setDbs(dbs: MilvusDb[]) {
                this.dbs = dbs;
            },
            async refreshDbs(milvusCode: string) {
                const seq = (refreshSeqByStore.get(this.$id) ?? 0) + 1;
                refreshSeqByStore.set(this.$id, seq);
                const res = (await milvusApi.listDatabases(milvusCode)) ?? [];
                if (refreshSeqByStore.get(this.$id) !== seq) {
                    // 过期响应：已有更新的刷新在途或已完成，丢弃本次结果
                    return;
                }
                // res 通过dbid排序
                res.sort((a: import('@/views/ops/milvus/types').IDatabase, b: import('@/views/ops/milvus/types').IDatabase) => {
                    return (a.create_time || '').localeCompare(b.create_time || '');
                });
                this.dbs = res;
                // 保留仍存在的已选库；原库已不存在（或尚未选择）时回落到列表首个库，没库时回落到 default
                const prevDb = this.selectedDb;
                const nextDb = res.some((db) => db.name === prevDb) ? prevDb : res[0]?.name || 'default';
                if (prevDb !== nextDb) {
                    this.selectedDb = nextDb;
                    this.collections = [];
                    this.selectedCollection = '';
                }
                milvusApi.useDatabase(milvusCode, nextDb);
            },
            setSelectedDb(db: string) {
                if (this.selectedDb !== db) {
                    this.selectedDb = db;
                    // 切库后旧库的集合列表与选中集合不再有效
                    this.collections = [];
                    this.selectedCollection = '';
                }
            },
            setSelectedCollection(coll: string) {
                this.selectedCollection = coll;
            },
            setCollections(collections: string[]) {
                const sorted = [...collections].sort();
                this.collections = sorted;
                // 原选中集合仍存在则保留，否则回落到首个（集合被删/切库后不保留失效名称）
                if (!sorted.includes(this.selectedCollection)) {
                    this.selectedCollection = sorted[0] || '';
                }
            },
            clear() {
                this.collections = [];
                this.selectedCollection = '';
                this.selectedDb = 'default';
                this.dbs = [];
            },
            setAuthCertName(name: string) {
                this.authCertName = name;
                setCurrentAcName(name);
            },
        },
    })();
