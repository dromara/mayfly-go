import Api from '@/common/Api';
import config from '@/common/config';
import { joinClientParams } from '@/common/request';
import type { ContainerListItem, DockerContainerStats, DockerImageItem } from './types';

/** 容器查询参数（统一资源模型：实例身份统一使用 code） */
export interface DockerContainerQuery {
    code: string;
    name?: string;
    state?: string | null;
}

/** 镜像查询参数 */
export interface DockerImageQuery {
    code: string;
    name?: string;
    state?: number | null;
}

/** Docker 模块 API（统一资源模型：实例身份统一使用 code） */
export const dockerApi = {
    info: Api.newGet<Record<string, unknown>, { code: string }>('/docker/{code}/info'),

    containers: Api.newGet<ContainerListItem[], DockerContainerQuery>('/docker/{code}/containers'),
    containersStats: Api.newGet<DockerContainerStats[], DockerContainerQuery>('/docker/{code}/containers/stats'),
    containerStop: Api.newPost<void, { code: string; containerId: string }>('/docker/{code}/containers/stop'),
    containerRemove: Api.newPost<void, { code: string; containerId: string }>('/docker/{code}/containers/remove'),
    containerRestart: Api.newPost<void, { code: string; containerId: string }>('/docker/{code}/containers/restart'),
    containerCreate: Api.newPost<void, Record<string, unknown>>('/docker/{code}/containers/create'),

    images: Api.newGet<DockerImageItem[], DockerImageQuery>('/docker/{code}/images'),
    imageRemove: Api.newPost<void, { code: string; imageId: string }>('/docker/{code}/images/remove'),
    imageUpload: Api.newPost<void>('/docker/{code}/images/load'),
};

export function getDockerExecSocketUrl(code: string, containerId: string) {
    return `/docker/${code}/containers/exec?containerId=${containerId}`;
}

export function getContainerLogSocketUrl(code: string, containerId: string) {
    return `${config.baseWsUrl}/docker/${code}/containers/logs?${joinClientParams()}&containerId=${containerId}`;
}
