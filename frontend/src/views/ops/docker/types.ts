/**
 * Docker 模块类型定义
 * 对应后端: docker/domain/entity/contrainer.go
 */
import type { BaseModel, PageParam } from '@/types/common';

/** Docker 容器配置实体 (对应 entity.Container) */
export interface Container extends BaseModel {
    id: number;
    code: string;
    name: string;
    addr: string;
    remark: string;
    extra?: Record<string, unknown>;
}

/** Docker 容器配置列表查询参数 */
export interface ContainerListParam extends PageParam {
    tagPath?: string;
}

/** 容器配置保存表单 (对应 form.ContainerSave) */
export interface ContainerConfForm {
    id?: number | null;
    code?: string;
    name?: string | null;
    addr: string;
    remark?: string;
    tagCodePaths: string[];
}

/** Docker 容器信息 */
export interface DockerContainer {
    id: string;
    name: string;
    image: string;
    imageId: string;
    command: string;
    created: string;
    state: string;
    status: string;
    ports: DockerPort[];
    labels: Record<string, string>;
}

/** Docker 端口映射 */
export interface DockerPort {
    privatePort: number;
    publicPort?: number;
    type: string;
    ip?: string;
}

/** Docker 容器统计信息（字段与后端 vo.ContainerStats 同源） */
export interface DockerContainerStats {
    containerId: string;
    cpuPercent: number;
    cpuTotalUsage: number;
    systemUsage: number;
    percpuUsage: number;
    memoryCache: number;
    memoryUsage: number;
    memoryLimit: number;
    memoryPercent: number;
}

/** Docker 容器列表项 (包含统计信息，对应后端 vo.Container) */
export interface ContainerListItem {
    containerId: string;
    name: string;
    imageId: string;
    imageName: string;
    state: string;
    status: string;
    ports: string[];
    networks: string[];
    createTime: string;
    stats?: DockerContainerStats;
}

/** Docker 镜像列表项 */
export interface DockerImageItem {
    id: string;
    tags: string[];
    size: number;
    createTime: string;
    /** 后端 vo.Image.IsUse 为 bool：已被容器使用 */
    isUse: boolean;
    containerId?: string;
    name?: string;
}

/** Docker 镜像信息 */
export interface DockerImage {
    id: string;
    repository: string;
    tag: string;
    size: number;
    created: string;
}

/** Docker 容器详情 */
export interface DockerContainerInfo {
    id: string;
    name: string;
    image: string;
    state: Record<string, unknown>;
    config: Record<string, unknown>;
    networkSettings: Record<string, unknown>;
    mounts: Record<string, unknown>[];
}
