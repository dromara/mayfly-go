/**
 * 统一资源模型前端类型定义
 *
 * 对应后端：internal/resource/application/dto/*.go、internal/resource/application/registry.go、
 * internal/resource/application/resource.go（TypeDesc / ResourceFormSchema）、
 * internal/resource/domain/entity/attr.go（属性定义与数据类型能力声明）。
 * 所有资源标识统一使用 code（不再有数字 id）。
 */
import type { ResourceAuthCert } from '@/types/common';
import type {
    ResourceAttrDefSaveReq as GeneratedAttrDefSaveReq,
    ResourceQuery as GeneratedQuery,
    ResourceSaveReq as GeneratedSaveReq,
    ResourceTestConnReq as GeneratedTestConnReq,
} from './generated/api-types';

// 契约类型由后端结构体自动生成（server/cmd/contractgen → generated/api-types.ts），不再手写：
// 后端改字段后执行 `go run ./cmd/contractgen` 即可同步，contractgen 测试在 CI 里守住漂移。
// 覆盖请求/响应 DTO 与类型元数据（ResourceTypeDesc / ResourceSchemaField / AttrDefSpec 等）。
// 请求类型在生成结果（字段全可选，OpenAPI 惯例）之上收窄前端调用点依赖的必填字段。
export type {
    AttrDataTypeCaps,
    AttrDefSpec,
    BigIntLike,
    ResourceAttrDef,
    ResourceCapabilities,
    ResourceChangePage,
    ResourceChangeVO,
    ResourceConnTestResult,
    ResourceDiagnosticItem,
    ResourceFormOption,
    ResourceFormRules,
    ResourceFormSchema,
    ResourcePageResult,
    ResourcePerm,
    ResourceSchemaField,
    ResourceTypeDesc,
    ResourceTypeState,
    ResourceVariantDef,
    ResourceVO,
    ResourceWhenCond,
} from './generated/api-types';
export type ResourceSaveReq = GeneratedSaveReq & { name: string };
export type ResourceTestConnReq = GeneratedTestConnReq & { type: number };
export type ResourceQuery = GeneratedQuery & { type: number };
export type ResourceAttrDefSaveReq = GeneratedAttrDefSaveReq & { resourceType: number; attrKey: string; label: string; dataType: AttrDataType };

/** 统一资源编辑表单模型（公共字段 + schema 驱动字段的扁平集合） */
export interface ResourceFormModel {
    name?: string;
    remark?: string;
    tags?: string[];
    status?: number;
    authCerts?: ResourceAuthCert[];
    [key: string]: any;
}

/**
 * 自定义属性数据类型标识。
 *
 * 取值域与「哪些类型可录入、能开哪些能力位」都由服务端声明表下发（见 `AttrDataTypeCaps`），
 * 这里不再维护联合类型清单——否则新增一个数据类型要同时改后端常量、校验、前端三份数组。
 */
export type AttrDataType = string;

