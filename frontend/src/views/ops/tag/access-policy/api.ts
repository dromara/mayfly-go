import Api, { PageRes } from '@/common/Api';
import type {
    AccessExplainForm,
    AccessExplainResult,
    AccessKind,
    AccessPolicy,
    AccessPolicyQuery,
    AccessPolicySave,
    AccessProbeForm,
    AccessProbeResult,
} from './types';

export const accessPolicyApi = {
    list: Api.newGet<PageRes<AccessPolicy>, AccessPolicyQuery>('/access-policies'),
    kinds: Api.newGet<AccessKind[]>('/access-policies/kinds'),
    // 保存返回本次落库的组代表行 id（新增场景据此回写表单 id，供失败重试再次更新同一组）
    save: Api.newPost<number, AccessPolicySave>('/access-policies'),
    remove: Api.newDelete<void, { id: number }>('/access-policies/{id}'),
    // 整组启停走独立接口（与其它列表的启用/禁用同形）：状态不在规则表单里，
    // 搭在 save 上会让「改个备注」顺带把禁用中的规则启用
    changeStatus: Api.newPut<void, { id: number; status: number }>('/access-policies/{id}/{status}'),
    explain: Api.newPost<AccessExplainResult, AccessExplainForm>('/access-policies/explain'),
    // 模式试算：命中数预览与正则试算都走它，匹配语义（归一化 + 匹配器）只留在后端一处
    probe: Api.newPost<AccessProbeResult, AccessProbeForm>('/access-policies/probe'),
};
