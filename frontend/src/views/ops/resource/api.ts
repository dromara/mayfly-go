import Api from '@/common/Api';
import { fetchAllPages } from '@/common/utils/pageFetch';
import type {
    BigIntLike,
    ResourceAttrDef, AttrDefSpec,
    ResourceAttrDefSaveReq,
    ResourceChangePage,
    ResourceConnTestResult,
    ResourcePageResult,
    ResourceQuery,
    ResourceTypeState,
    ResourceSaveReq,
    ResourceTestConnReq,
    ResourceTypeDesc,
    ResourceVO,
} from './types';

/** 统一资源管理 API（/api/resources） */
export const resourceApi = {
    /** 已注册资源类型清单（含 schema） */
    types: Api.newGet<ResourceTypeDesc[]>('/resources/types'),
    /** 各类型可达资源计数（key 为类型 key，如 machine/db/redis...；tagPath 限定标签路径） */
    counts: Api.newGet<Record<string, number>, { types?: string; tagPath?: string }>('/resources/counts'),
    /** 分页列表（type 缺省 / 0 = 全部类型跨类型分页） */
    page: Api.newGet<ResourcePageResult, ResourceQuery>('/resources'),
    /** 资源详情 */
    detail: Api.newGet<ResourceVO, { code: string }>('/resources/{code}'),
    /** 新增资源（code 由服务端生成） */
    create: Api.newPost<ResourceVO, ResourceSaveReq>('/resources'),
    /** 修改资源（按 code 定位） */
    update: Api.newPut<ResourceVO, ResourceSaveReq>('/resources/{code}'),
    /** 删除资源 */
    del: Api.newDelete<void, { code: string }>('/resources/{code}'),
    /** 启停资源 */
    changeStatus: Api.newPut<void, { code: string; status: number }>('/resources/{code}/status/{status}'),
    /** 测试连接（dry-run，不落库） */
    testConn: Api.newPost<ResourceConnTestResult, ResourceTestConnReq>('/resources/test-conn'),
    /** 变更记录 */
    changes: Api.newGet<ResourceChangePage, { code: string; pageNum?: number; pageSize?: number }>('/resources/{code}/changes'),
};

/**
 * 按标签路径分页拉取某类型全部资源（资源树根节点加载用）。
 * 统一资源接口单页上限有限，循环翻页直到取全，避免大标签下资源被静默截断。
 */
export function listResourcesByTag(type: number, tagPath: string): Promise<ResourceVO[]> {
    return fetchAllPages<ResourceVO>(
        (pageNum, pageSize) => resourceApi.page.request({ type, tagPath, pageNum, pageSize }),
        200,
    );
}

/**
 * 按标签路径取某类型全部资源并按名称升序（资源树根节点加载的统一口径）。
 *
 * 取全与排序只保留这一份实现：各类型的根贡献者各自写一遍时，排序口径一旦分叉，
 * 同一标签下不同类型的资源就会随机漂移。
 */
export async function listSortedResourcesByTag(type: number, tagPath: string): Promise<ResourceVO[]> {
    const list = await listResourcesByTag(type, tagPath);
    return list.sort((a, b) => a.name.localeCompare(b.name));
}

/** 自定义属性定义管理 API（/api/resource-attrs） */
export const resourceAttrApi = {
    list: Api.newGet<ResourceAttrDef[], { type?: number }>('/resource-attrs'),
    /** 各已注册类型的属性维护状态（索引重建中禁止并发修改） */
    state: Api.newGet<ResourceTypeState[]>('/resource-attrs/state'),
    /** 数据类型能力声明 + attrKey 格式（录入界面判据真源） */
    spec: Api.newGet<AttrDefSpec>('/resource-attrs/datatypes'),
    save: Api.newPost<ResourceAttrDef, ResourceAttrDefSaveReq>('/resource-attrs'),
    del: Api.newDelete<void, { id: BigIntLike }>('/resource-attrs/{id}'),
};

