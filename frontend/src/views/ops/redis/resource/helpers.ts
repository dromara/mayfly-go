import { encodeNodePath } from '@/views/ops/resource';

/**
 * redis 资源树节点 kind 常量与路径编码 helper（纯声明文件：不依赖资源模块入口）。
 */
export const RedisKind = 'redis';
export const RedisDbKind = 'redis-db';

/** redis 实例根节点 path 段（唯一编码真源） */
export const redisNodePath = (code: string) => [{ kind: RedisKind, code }];

/** redis 实例根节点 key（path 编码，供树刷新事件/定位复用） */
export const redisNodeKey = (code: string) => encodeNodePath(redisNodePath(code));

/** redis 库节点 path：实例段后追加库号段（code=String(db)，与外部 ResourceTarget.path 同源） */
export const redisDbNodePath = (instCode: string, db: number | string) => [
    ...redisNodePath(instCode),
    { kind: RedisDbKind, code: String(db) },
];

/** redis 库节点 key（path 编码） */
export const redisDbNodeKey = (instCode: string, db: number | string) => encodeNodePath(redisDbNodePath(instCode, db));
