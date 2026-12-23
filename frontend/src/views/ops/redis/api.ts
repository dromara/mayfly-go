import Api from '@/common/Api';
import type {
    RedisKeyMeta,
    RedisKeyTargetForm,
    RedisKeysForm,
    RedisTargetParam,
    RedisKeyRenameForm,
    RedisKeyTtlForm,
    RedisMemberPage,
    RedisMemberQueryForm,
    RedisMemberWriteForm,
    RedisScanRes,
    RedisViewDescriptor,
    RedisCommandSpec,
    RedisViewOpForm,
} from './types';

export const redisApi = {
    /** INFO 按分段解析（后端 map[string]map[string]string）：{ Server: { redis_version: ... }, Keyspace: { db0: 'keys=5,...' } } */
    redisInfo: Api.newGet<Record<string, Record<string, string>>, { code: string; host?: string; section?: string }>('/redis/{code}/info'),
    clusterInfo: Api.newGet<Record<string, unknown>, { code: string }>('/redis/{code}/cluster-info'),

    /** 数据视角描述符：表格列、能力位、表单结构、操作清单的单一真源 */
    views: Api.newGet<RedisViewDescriptor[], RedisTargetParam>('/redis/{code}/{db}/views'),

    /** 实例命令目录：命令控制台的输入提示与执行前确认依据（由实例自描述，不是平台内置表） */
    commands: Api.newGet<RedisCommandSpec[], RedisTargetParam>('/redis/{code}/{db}/commands'),

    /** key 元信息（类型 / 编码 / TTL / 内存 / 成员数 / 可切换视角） */
    keyMeta: Api.newGet<RedisKeyMeta, RedisKeyTargetForm>('/redis/{code}/{db}/key-meta'),

    /** 成员分页读取 */
    keyValues: Api.newPost<RedisMemberPage, RedisMemberQueryForm>('/redis/{code}/{db}/key-values'),
    /** 成员写操作：新增 / 修改 / 删除（批量）统一由 op 表达 */
    putKeyValue: Api.newPut<unknown, RedisMemberWriteForm>('/redis/{code}/{db}/key-value'),

    /** 视角扩展操作（集合运算、位统计、GEO 检索等） */
    runKeyOp: Api.newPost<unknown, RedisViewOpForm>('/redis/{code}/{db}/key-op'),

    setKeyTtl: Api.newPut<void, RedisKeyTtlForm>('/redis/{code}/{db}/key-ttl'),
    renameKey: Api.newPut<void, RedisKeyRenameForm>('/redis/{code}/{db}/key-rename'),
    copyKey: Api.newPost<void, RedisKeyRenameForm>('/redis/{code}/{db}/key-copy'),
    delKeys: Api.newPost<{ delNum: number }, RedisKeysForm>('/redis/{code}/{db}/del-keys'),

    // 获取key列表
    scan: Api.newPost<RedisScanRes>('/redis/{code}/{db}/scan'),

    // 执行命令，返回命令原始结果（随命令变化，由调用方泛型指定）
    runCmd: Api.newPost<unknown>('/redis/{code}/{db}/run-cmd'),
};
