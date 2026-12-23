/**
 * 命令目录缓存。
 *
 * 缓存必须挂在模块作用域而不是组件实例上：控制台弹窗会在同一实例上反复开关，
 * 放在 setup 顶层等于「每次打开都重新拉取、关掉就丢」，还让同实例的并发打开各自发一跳。
 *
 * 目录的唯一真源是后端（级别、要求的权限码、是否需要确认、模板都在那里），
 * 前端不再另立一份命令名单，否则鉴权口径与确认口径迟早分叉。
 */
import { mongoApi } from '../api';
import type { MongoCommandSpec } from '../types';

const catalogCache = new Map<string, MongoCommandSpec[]>();
const inflight = new Map<string, Promise<MongoCommandSpec[]>>();
/** 清理代际：清理前发出的在途请求回来时不得再把旧目录写回缓存 */
let clearEpoch = 0;
const codeVersions = new Map<string, number>();

function versionOf(code: string): string {
    return `${clearEpoch}:${codeVersions.get(code) ?? 0}`;
}

export async function loadCommandCatalog(code: string): Promise<MongoCommandSpec[]> {
    const cached = catalogCache.get(code);
    if (cached) {
        return cached;
    }

    // 同一实例的并发请求合流，避免多次打开弹窗打出多跳相同请求
    const pending = inflight.get(code);
    if (pending) {
        return pending;
    }

    const version = versionOf(code);
    const request = mongoApi.commands
        // 失败提示由调用方给出更贴合场景的文案（目录失败仍可手工输入），这里不再重复 toast 服务端原文
        .request({ code }, { silentError: true })
        .then((specs) => {
            // 只在成功且期间没被清理时写缓存，失败保留可重试的语义
            const list = specs ?? [];
            if (versionOf(code) === version) {
                catalogCache.set(code, list);
            }
            return list;
        })
        .finally(() => {
            // 只清自己这一跳：清理后新发的请求可能已经占住 inflight
            if (inflight.get(code) === request) {
                inflight.delete(code);
            }
        });

    inflight.set(code, request);
    return request;
}

/** 清缓存：实例配置变更后需要重新拉取，测试也用它隔离状态 */
export function clearCommandCatalog(code?: string) {
    if (code === undefined) {
        catalogCache.clear();
        inflight.clear();
        clearEpoch += 1;
        return;
    }
    catalogCache.delete(code);
    inflight.delete(code);
    codeVersions.set(code, (codeVersions.get(code) ?? 0) + 1);
}
