/**
 * Tag 模块类型定义
 * 对应后端: tag/domain/entity/*
 */
import type { BaseModel, PageParam, RelateTags } from '@/types/common';

// ==================== Entity ====================

/** 标签树实体 (对应 entity.TagTree) */
export interface TagTree extends BaseModel {
    id: number;
    type: number;
    code: string;
    codePath: string;
    name: string;
    namePath: string;
    remark: string;
}

/** 资源操作日志 (对应 entity.ResourceOpLog) */
export interface ResourceOpLog {
    id: number;
    codePath: string;
    resourceCode: string;
    resourceType: number;
    createTime: string;
    creator: string;
}

/** 资源关联的标签信息 (对应 entity.ResourceTag) */
export interface ResourceTag {
    tagId: number;
    codePath: string;
}

/** 授权凭证查询参数 */
export interface AuthCertQueryParam extends PageParam {
    code?: string;
    resourceCode?: string;
    resourceType?: number;
    type?: number;
    ciphertextType?: number;
}

/** 团队实体 (对应 entity.Team) */
export interface Team extends RelateTags, BaseModel {
    id: number;
    name: string;
    /** 为空表示长期有效（后端 NULL 有效期） */
    validityStartDate?: string | null;
    validityEndDate?: string | null;
    remark: string;
}

/** 团队成员实体 (对应 entity.TeamMember) */
export interface TeamMember {
    id: number;
    teamId: number;
    accountId: number;
    username: string;
    /** 账号姓名（成员列表联表返回） */
    name?: string;
    createTime: string;
    creator: string;
}

// ==================== VO ====================

/**
 * 标签树节点（树接口 /tag-trees 实际产出形状：含 children）。
 * 审计字段仅详情接口返回，树接口不返，故均可缺省。
 */
export interface TagTreeNode {
    id: number;
    type: number;
    code: string;
    codePath: string;
    name: string;
    namePath?: string;
    remark: string;
    children?: TagTreeNode[];
    disabled?: boolean;
    creator?: string;
    createTime?: string;
    modifier?: string;
    updateTime?: string;
}

/** 资源标签路径 */
export interface ResourceTagPath {
    codePath: string;
    tagPaths: string[];
}
