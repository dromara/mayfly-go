import Api from '@/common/Api';
import type {
    IDatabase,
    ICollection,
    IPartition,
    IUser,
    IPrivilegeGroup,
    IResourceGroup,
    IMilvusCollectionDetail,
    IMilvusDatabaseDetail,
    IMilvusHealthStatus,
    IMilvusInsertResult,
    IMilvusMockDataResult,
    IMilvusQueryResult,
    IMilvusRoleDetail,
} from './types';
import { currentAcCode } from './resource/authCert';

/** 当前数据库按 Milvus 实例隔离，避免多页签/多实例共享同一个全局 db 导致查错库 */
const dbByMilvusCode = new Map<string, string>();
function currentDb(milvusCode: string): string {
    return dbByMilvusCode.get(milvusCode) || '';
}

/** 路径/查询片段编码，避免库名、集合名、角色名含特殊字符时拼出错误 URL */
const seg = (value: string) => encodeURIComponent(value);
/** 拼 db 查询参数（含当前实例选中的库） */
const dbQuery = (milvusCode: string) => `db=${encodeURIComponent(currentDb(milvusCode))}`;

// 将当前选中的授权凭证名注入到请求参数中（useApiFetch 会提取 ac 并转为查询参数）
function withAc(params?: Record<string, unknown>): Record<string, unknown> | undefined {
    if (currentAcCode) {
        return { ...(params || {}), ac: currentAcCode };
    }
    return params;
}

export const milvusApi = {
    // 数据库操作
    listDatabases: (milvusCode: string) => Api.newGet<IDatabase[]>(`/milvus/${seg(milvusCode)}/databases`).request(withAc()),
    createDatabase: (milvusCode: string, data: Record<string, unknown>) =>
        Api.newPost<void>(`/milvus/${seg(milvusCode)}/databases`).request(withAc(data)),
    dropDatabase: (milvusCode: string, database: string) =>
        Api.newDelete<void>(`/milvus/${seg(milvusCode)}/databases/${seg(database)}`).request(withAc()),
    describeDatabase: (milvusCode: string, database: string) =>
        Api.newGet<IMilvusDatabaseDetail>(`/milvus/${seg(milvusCode)}/databases/${seg(database)}/describe`).request(withAc()),
    alterDatabase: (milvusCode: string, database: string, data: Record<string, unknown>) =>
        Api.newPost<void>(`/milvus/${seg(milvusCode)}/databases/${seg(database)}/properties`).request(withAc(data)),
    useDatabase: (milvusCode: string, database: string) => {
        dbByMilvusCode.set(milvusCode, database);
    },
    // Collection 操作
    listCollections: (milvusCode: string, dbName?: string) =>
        Api.newGet<ICollection[]>(`/milvus/${seg(milvusCode)}/collections?db=${encodeURIComponent(dbName || currentDb(milvusCode))}`).request(
            withAc()
        ),
    createCollection: (milvusCode: string, data: Record<string, unknown>) =>
        Api.newPost<void>(`/milvus/${seg(milvusCode)}/collections?${dbQuery(milvusCode)}`).request(withAc(data)),
    alterCollection: (milvusCode: string, collection: string, data: Record<string, unknown>) =>
        Api.newPost<void>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}/alter?${dbQuery(milvusCode)}`).request(withAc(data)),
    dropCollection: (milvusCode: string, collection: string) =>
        Api.newDelete<void>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}?${dbQuery(milvusCode)}`).request(withAc()),
    describeCollection: (milvusCode: string, collection: string) =>
        Api.newGet<IMilvusCollectionDetail>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}/describe?${dbQuery(milvusCode)}`).request(
            withAc()
        ),
    getCollectionStatistics: (milvusCode: string, collection: string) =>
        Api.newGet<Record<string, string>>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}/statistics?${dbQuery(milvusCode)}`).request(
            withAc()
        ),
    loadCollection: (milvusCode: string, collection: string) =>
        Api.newPost<void>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}/load?${dbQuery(milvusCode)}`).request(withAc({})),
    releaseCollection: (milvusCode: string, collection: string) =>
        Api.newPost<void>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}/release?${dbQuery(milvusCode)}`).request(withAc()),
    hasCollection: (milvusCode: string, collection: string) =>
        Api.newGet<boolean>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}/has?${dbQuery(milvusCode)}`).request(withAc()),
    getLoadState: (milvusCode: string, collection: string) =>
        Api.newGet<{ loaded: boolean }>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}/load-state?${dbQuery(milvusCode)}`).request(withAc()),

    // 别名操作
    listAliases: (milvusCode: string, collection: string) =>
        Api.newGet<string[]>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}/aliases?${dbQuery(milvusCode)}`).request(withAc()),
    createAlias: (milvusCode: string, collection: string, alias: string) =>
        Api.newPost<void>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}/aliases?${dbQuery(milvusCode)}`).request(withAc({ alias })),
    dropAlias: (milvusCode: string, alias: string) =>
        Api.newDelete<void>(`/milvus/${seg(milvusCode)}/aliases/${seg(alias)}?${dbQuery(milvusCode)}`).request(withAc()),

    // 分区操作
    listPartitions: (milvusCode: string, collection: string) =>
        Api.newGet<IPartition[]>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}/partitions?${dbQuery(milvusCode)}`).request(withAc()),
    createPartition: (milvusCode: string, collection: string, data: Record<string, unknown>) =>
        Api.newPost<void>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}/partitions?${dbQuery(milvusCode)}`).request(withAc(data)),
    dropPartition: (milvusCode: string, collection: string, partition: string) =>
        Api.newDelete<void>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}/partitions/${seg(partition)}?${dbQuery(milvusCode)}`).request(
            withAc()
        ),
    hasPartition: (milvusCode: string, collection: string, partition: string) =>
        Api.newGet<boolean>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}/partitions/${seg(partition)}/has?${dbQuery(milvusCode)}`).request(
            withAc()
        ),
    // 注意：后端该路由注册为 GET 但用 BindJson 读取请求体（契约缺陷，见审查报告），前端保持现状等待后端修复
    releasePartition: (milvusCode: string, collection: string, partition: string) =>
        Api.newGet<void>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}/partitions/release?${dbQuery(milvusCode)}`).request(
            withAc({ partitionNames: [partition] })
        ),

    // 数据操作
    insert: (milvusCode: string, collection: string, data: Record<string, unknown>) =>
        Api.newPost<void>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}/insert?${dbQuery(milvusCode)}`).request(withAc(data)),
    deleteData: (milvusCode: string, collection: string, data: Record<string, unknown>) =>
        Api.newPost<void>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}/delete?${dbQuery(milvusCode)}`).request(withAc(data)),
    query: (milvusCode: string, collection: string, params: Record<string, unknown>) =>
        Api.newPost<IMilvusQueryResult>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}/query?${dbQuery(milvusCode)}`).request(
            withAc(params)
        ),
    search: (milvusCode: string, collection: string, params: Record<string, unknown>) =>
        Api.newPost<IMilvusQueryResult>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}/search?${dbQuery(milvusCode)}`).request(
            withAc(params)
        ),
    generateMockData: (milvusCode: string, collection: string, data: Record<string, unknown>) =>
        Api.newPost<IMilvusMockDataResult>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}/generate-mock-data?${dbQuery(milvusCode)}`).request(
            withAc(data)
        ),
    insertSampleData: (milvusCode: string, collection: string, data: Record<string, unknown>) =>
        Api.newPost<IMilvusInsertResult>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}/insert-sample-data?${dbQuery(milvusCode)}`).request(
            withAc(data)
        ),
    importFile: (milvusCode: string, collection: string, formData: FormData) => {
        // FormData 请求不走 JSON 参数提取，ac 需自行编码拼到查询串
        const ac = currentAcCode ? `&ac=${encodeURIComponent(currentAcCode)}` : '';
        return Api.newPost<IMilvusInsertResult>(`/milvus/${seg(milvusCode)}/collections/${seg(collection)}/import-file?${dbQuery(milvusCode)}${ac}`).request(
            formData
        );
    },

    // 用户权限
    listUsers: (milvusCode: string) => Api.newGet<IUser[]>(`/milvus/${seg(milvusCode)}/users`).request(withAc()),
    createUser: (milvusCode: string, data: Record<string, unknown>) => Api.newPost<void>(`/milvus/${seg(milvusCode)}/users`).request(withAc(data)),
    deleteUser: (milvusCode: string, username: string) => Api.newDelete<void>(`/milvus/${seg(milvusCode)}/users/${seg(username)}`).request(withAc()),
    updatePassword: (milvusCode: string, username: string, data: Record<string, unknown>) =>
        Api.newPost<void>(`/milvus/${seg(milvusCode)}/users/${seg(username)}/password`).request(withAc(data)),
    grantRole: (milvusCode: string, username: string, roleName: string) =>
        Api.newPost<void>(`/milvus/${seg(milvusCode)}/users/${seg(username)}/grantRole`).request(withAc({ roleName })),
    revokeRole: (milvusCode: string, username: string, roleName: string) =>
        Api.newPost<void>(`/milvus/${seg(milvusCode)}/users/${seg(username)}/revokeRole`).request(withAc({ roleName })),

    // 角色管理
    listRoles: (milvusCode: string) => Api.newGet<string[]>(`/milvus/${seg(milvusCode)}/roles`).request(withAc()),
    createRole: (milvusCode: string, data: Record<string, unknown>) => Api.newPost<void>(`/milvus/${seg(milvusCode)}/roles`).request(withAc(data)),
    dropRole: (milvusCode: string, role: string) => Api.newDelete<void>(`/milvus/${seg(milvusCode)}/roles/${seg(role)}`).request(withAc()),
    describeRole: (milvusCode: string, role: string) => Api.newGet<IMilvusRoleDetail>(`/milvus/${seg(milvusCode)}/roles/${seg(role)}`).request(withAc()),
    updateRole: (milvusCode: string, data: Record<string, unknown>) => Api.newPost<void>(`/milvus/${seg(milvusCode)}/roles`).request(withAc(data)),
    getPrivilegeGroups: (milvusCode: string) => Api.newGet<IPrivilegeGroup[]>(`/milvus/${seg(milvusCode)}/privilege-group`).request(withAc()),
    savePrivilegeGroup: (milvusCode: string, data: Record<string, unknown>) =>
        Api.newPost<void>(`/milvus/${seg(milvusCode)}/privilege-group`).request(withAc(data)),
    dropPrivilegeGroup: (milvusCode: string, name: string) =>
        Api.newDelete<void>(`/milvus/${seg(milvusCode)}/privilege-group/${seg(name)}`).request(withAc()),

    // 资源组
    listResourceGroups: (milvusCode: string) => Api.newGet<string[]>(`/milvus/${seg(milvusCode)}/resource-groups`).request(withAc()),
    createResourceGroup: (milvusCode: string, data: Record<string, unknown>) =>
        Api.newPost<void>(`/milvus/${seg(milvusCode)}/resource-groups`).request(withAc(data)),
    dropResourceGroup: (milvusCode: string, name: string) =>
        Api.newDelete<void>(`/milvus/${seg(milvusCode)}/resource-groups/${seg(name)}`).request(withAc()),
    describeResourceGroup: (milvusCode: string, name: string) =>
        Api.newGet<IResourceGroup>(`/milvus/${seg(milvusCode)}/resource-groups/${seg(name)}/describe`).request(withAc()),

    // 系统信息
    getVersion: (milvusCode: string) => Api.newGet<string>(`/milvus/${seg(milvusCode)}/version`).request(withAc()),
    checkHealth: (milvusCode: string) => Api.newGet<IMilvusHealthStatus>(`/milvus/${seg(milvusCode)}/health`).request(withAc()),
};

export const timezones = [
    { label: 'UTC - London, Dublin, Lisbon', value: 'UTC' },
    { label: 'UTC+0/+1 - London (BST)', value: 'Europe/London' },
    { label: 'UTC+1 - Paris, Berlin, Rome, Madrid, Amsterdam, Brussels', value: 'Europe/Paris' },
    { label: 'UTC+2 - Athens, Cairo, Helsinki, Kyiv', value: 'Europe/Athens' },
    { label: 'UTC+3 - Moscow, Istanbul, Nairobi, Riyadh', value: 'Europe/Moscow' },
    { label: 'UTC+3 - Istanbul', value: 'Europe/Istanbul' },
    { label: 'UTC+4 - Dubai, Abu Dhabi, Baku', value: 'Asia/Dubai' },
    { label: 'UTC+5 - Karachi, Islamabad, Tashkent', value: 'Asia/Karachi' },
    { label: 'UTC+5:30 - New Delhi, Mumbai, Chennai, Kolkata, Colombo', value: 'Asia/Kolkata' },
    { label: 'UTC+6 - Dhaka, Almaty', value: 'Asia/Dhaka' },
    { label: 'UTC+7 - Bangkok, Jakarta, Hanoi', value: 'Asia/Bangkok' },
    { label: 'UTC+8 - Beijing, Shanghai, Singapore, Manila, Taipei, Hong Kong', value: 'Asia/Shanghai' },
    { label: 'UTC+9 - Tokyo, Seoul, Pyongyang', value: 'Asia/Tokyo' },
    { label: 'UTC+10 - Sydney, Melbourne, Guam', value: 'Australia/Sydney' },
    { label: 'UTC+11 - Noumea, Solomon Islands', value: 'Pacific/Noumea' },
    { label: 'UTC+12 - Auckland, Fiji, Marshall Islands', value: 'Pacific/Auckland' },
    { label: 'UTC-1 - Azores, Cape Verde', value: 'Atlantic/Azores' },
    { label: 'UTC-2 - South Georgia, South Sandwich Islands', value: 'Atlantic/South_Georgia' },
    { label: 'UTC-3 - Buenos Aires, Brasilia, Montevideo', value: 'America/Buenos_Aires' },
    { label: 'UTC-4 - Santiago, La Paz, Manaus', value: 'America/Santiago' },
    { label: 'UTC-5 - New York, Bogota, Lima', value: 'America/New_York' },
    { label: 'UTC-6 - Chicago, Mexico City, San Jose', value: 'America/Chicago' },
    { label: 'UTC-7 - Denver, Phoenix, Chihuahua', value: 'America/Denver' },
    { label: 'UTC-8 - Los Angeles, Tijuana, Vancouver', value: 'America/Los_Angeles' },
    { label: 'UTC-9 - Anchorage, Juneau', value: 'America/Anchorage' },
    { label: 'UTC-10 - Honolulu', value: 'Pacific/Honolulu' },
];

/**
 * Milvus 权限码常量，字面值与后端 `internal/milvus/api/perm.go` 同源。
 *
 * 不含实例增删改：那部分已迁到统一资源维护（resource:milvus:save / resource:milvus:del），
 * 旧的 milvus:save / milvus:del 已无任何强制点，不能再拿来挡按钮。
 */
export const perms = {
    base: 'milvus:base', // 入口/查看档
    dataSave: 'milvus:data:save', // 库/集合/字段/分区/别名/用户等结构变更与数据写入
    dataDel: 'milvus:data:del', // 上述对象的销毁与数据删除
};
