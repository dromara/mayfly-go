import { nextTick } from 'vue';
import { tagApi } from '@/views/ops/tag/api';
import type { TagTree } from '@/views/ops/tag/types';

/**
 * 标签路径 / 编码信息的「同帧合批」加载器。
 *
 * 一个列表页每行都要展示资源路径（TagCodePath），逐行各自请求 `/tag-trees/query` 会把
 * 一次翻页放大成 N 次往返（10 行 = 10 个请求，且参数结构完全相同）。这里把同一帧内所有
 * 调用方要查的路径/编码收集起来，合并成一次接口调用再分发给它们。
 *
 * 只做合批、不做跨帧缓存：标签改名/删除后下一次挂载必须拿到新值，缓存会把这些变更藏到
 * TTL 之后（本模块没有可靠的失效广播点，宁少不旧）。
 */
interface Batch {
    /** 本帧待查的完整路径（Set 天然去重多个单元格的公共祖先段） */
    paths: Set<string>;
    /** 本帧待查的资源编码 */
    codes: Set<string>;
    /** 回包索引：codePath 与 code 两个维度，供不同入口的调用方取回自己的数据 */
    byPath: Map<string, TagTree>;
    byCode: Map<string, TagTree>;
    /** 本帧的批量请求（失败即 reject，调用方各自清空白态，与逐行请求失败语义一致） */
    promise: Promise<void>;
}

let current: Batch | null = null;

function newBatch(): Batch {
    const batch: Batch = { paths: new Set(), codes: new Set(), byPath: new Map(), byCode: new Map(), promise: Promise.resolve() };
    // 收单在下一帧边界：同一轮渲染里挂载的行都赶得上这一批
    batch.promise = nextTick().then(() => flush(batch));
    return batch;
}

/** 收单后立刻让出 `current`：晚于本帧到达的调用方会开新批次，不会把请求塞进已发出的批次里丢掉 */
async function flush(batch: Batch): Promise<void> {
    if (current === batch) {
        current = null;
    }
    const paths = [...batch.paths];
    const codes = [...batch.codes];
    const tasks: Promise<TagTree[]>[] = [];
    if (paths.length) {
        tasks.push(tagApi.listByQuery.request({ tagPaths: paths }));
    }
    if (codes.length) {
        tasks.push(tagApi.listByQuery.request({ codes: codes.join(',') }));
    }
    const lists = await Promise.all(tasks);
    for (const list of lists) {
        for (const info of list || []) {
            if (!info?.codePath) {
                continue;
            }
            batch.byPath.set(info.codePath, info);
            if (info.code) {
                batch.byCode.set(info.code, info);
            }
        }
    }
}

function join(): Batch {
    current ??= newBatch();
    return current;
}

/**
 * 批量查标签路径信息。
 *
 * @param paths 完整路径集合（含祖先段）
 * @returns path -> 标签信息；接口未返回的路径不在结果里（调用方按 code 兜底展示）
 */
export async function loadTagPathInfos(paths: string[]): Promise<Record<string, TagTree>> {
    if (!paths.length) {
        return {};
    }
    const batch = join();
    for (const path of paths) {
        batch.paths.add(path);
    }
    await batch.promise;
    const result: Record<string, TagTree> = {};
    for (const path of paths) {
        const info = batch.byPath.get(path);
        if (info) {
            result[path] = info;
        }
    }
    return result;
}

/** 批量按资源编码查标签信息；顺序与入参一致，查不到的编码跳过 */
export async function loadTagCodeInfos(codes: string[]): Promise<TagTree[]> {
    if (!codes.length) {
        return [];
    }
    const batch = join();
    for (const code of codes) {
        batch.codes.add(code);
    }
    await batch.promise;
    return codes.map((code) => batch.byCode.get(code)).filter((info): info is TagTree => !!info);
}
