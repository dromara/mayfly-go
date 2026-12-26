/**
 * DB 实例缓存管理
 * 负责 DbInst 实例的全局缓存、表/列信息本地存储
 */
import { type RemovableRef, useLocalStorage } from '@vueuse/core';
import type { DbTableInfo, DbInstInfo, DbNamesParam } from '../types';
import { dbApi } from '../api';
import { DbGetDbNamesMode } from '../enums';

// ==================== 本地存储缓存 ====================

// 一次性清理已废弃的 hints 本地缓存键：列补全改走按表 c-metadata 后不再读取该键（无迁移脚本，停止读取 + 清除）。
localStorage.removeItem('db-table-hints');

const tableStorage: RemovableRef<Map<string, DbTableInfo[]>> = useLocalStorage('db-tables', new Map());

// ==================== 实例缓存 ====================

/**
 * 实例缓存的最小结构契约。
 *
 * 本文件属 core 层，不能反向 import DbInst（会成环），故按「缓存实际读写的字段」定义契约：
 * `code` 作缓存键（t_db.code）、`tagPath` 因一库可关联多标签需回填、`databases` 用于取首库查兼容版本、
 * `version` 由兼容版本接口异步补齐。其余字段沿用 DbInstInfo。
 *
 * 泛型 `T extends CachedDbInst` 让调用方（DbInst.getOrNewInst / getInst）取回自己的具体类型，
 * 不必在调用点断言；契约里没写的字段一律不可访问，写错字段名会直接编译报错。
 */
export interface CachedDbInst extends DbInstInfo {
    /** 兼容版本，首次建实例后由 getCompatibleDbVersion 异步回填 */
    version?: string;
}

const dbInstCache: Map<string, CachedDbInst> = new Map();

/**
 * 缓存边界上唯一的类型转换点。
 *
 * 缓存按契约类型存放，调用方要的是自己的具体实例类型，二者本就是同一个对象，
 * 故这里是「视图转换」而非「形状猜测」——与改造前散落在各字段的
 * `(dbInst as { tagPath: string }).tagPath` 有本质区别：那种写法编译器无从校验字段是否存在。
 */
function takeCached<T extends CachedDbInst>(dbCode: string): T | undefined {
    return dbInstCache.get(dbCode) as T | undefined;
}

/**
 * 获取或新建 DbInst 实例：命中缓存则回填标签路径后直接返回，否则交由 createFn 建实例并缓存。
 *
 * @param inst 实例信息（后端列表接口下发）
 * @param createFn 实例工厂，其返回类型即本函数的返回类型
 */
export function getOrNewDbInst<T extends CachedDbInst>(inst: DbInstInfo, createFn: (inst: DbInstInfo) => T): T {
    if (!inst) {
        throw new Error('inst不能为空');
    }
    const cached = takeCached<T>(inst.code);
    if (cached) {
        // 可能同一个库关联多个标签，展示需要
        if (inst.tagPath) {
            cached.tagPath = inst.tagPath;
        }
        return cached;
    }
    const dbInst = createFn(inst);
    // 以契约类型持有引用：对泛型 T 的属性写入会被判为不安全，而缓存要做的正是「按契约回填」
    const cachedView: CachedDbInst = dbInst;
    const firstDb = cachedView.databases?.[0];
    if (firstDb) {
        // 版本仅用于命中方言版本特化，取不到不阻断建实例，也避免未处理的 Promise rejection
        dbApi
            .getCompatibleDbVersion.request({ dbCode: inst.code, db: firstDb })
            .then((version: string) => {
                cachedView.version = version;
            })
            .catch(() => undefined);
    }
    dbInstCache.set(cachedView.code, cachedView);
    return dbInst;
}

/** 获取缓存中的实例；未缓存时为 undefined */
export function getCachedDbInst<T extends CachedDbInst = CachedDbInst>(dbCode: string): T | undefined {
    return takeCached<T>(dbCode);
}

/** 缓存实例（由 createFn 内部登记，避免调用方拿到实例后忘记入缓存） */
export function cacheDbInst(code: string, inst: CachedDbInst): void {
    dbInstCache.set(code, inst);
}

/** 清空所有实例缓存 */
export function clearAllDbInstCache(): void {
    dbInstCache.clear();
}

// ==================== 表信息缓存 ====================

export function getCachedTables(key: string): DbTableInfo[] | undefined {
    return tableStorage.value.get(key);
}

export function setCachedTables(key: string, tables: DbTableInfo[]): void {
    tableStorage.value.set(key, tables);
}

/** 删除表列表缓存：表结构变更（建表/改表/删表/执行 DDL）后失效，使下次读取重新拉取 */
export function removeCachedTables(key: string): void {
    tableStorage.value.delete(key);
}

// ==================== 库名获取 ====================

export async function getDbNames(db: DbNamesParam): Promise<string[]> {
    if (db.getDatabaseMode == DbGetDbNamesMode.Assign.value) {
        // 指定库名空格分隔；未配置时返回空列表（避免 undefined 崩溃或产出 ['']）
        return (db.database ?? '').split(' ').filter(Boolean);
    }
    return await dbApi.getDbNamesByAc.request({ authCertCode: db.authCertCode ?? '' });
}
