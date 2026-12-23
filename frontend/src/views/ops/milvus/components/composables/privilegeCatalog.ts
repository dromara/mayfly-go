/**
 * Milvus 权限目录（按对象域分组）。
 *
 * 权限组编辑弹窗（自定义权限组勾选项）与角色授权弹窗（逐项授权）共用同一份清单：
 * 权限名拼错或两边各改一处都会造成「保存成功但授权无效」，必须单点维护。
 */
export interface MilvusPrivilegeCatalogGroup {
    /** 分组标识（角色授权弹窗作为列表 key） */
    name: string;
    /** 分组展示标题的 i18n key */
    labelKey: string;
    /** 该分组包含的权限名 */
    privileges: string[];
}

export const MILVUS_PRIVILEGE_CATALOG: MilvusPrivilegeCatalogGroup[] = [
    {
        name: 'collection',
        labelKey: 'milvus.privilegeCategory.collection',
        privileges: [
            'CreateCollection',
            'DescribeCollection',
            'ShowCollections',
            'DropCollection',
            'RenameCollection',
            'CreateAlias',
            'DescribeAlias',
            'DropAlias',
            'ListAliases',
            'Load',
            'GetLoadingProgress',
            'GetLoadState',
            'Release',
            'Flush',
            'GetFlushState',
            'GetStatistics',
            'Compaction',
            'FlushAll',
        ],
    },
    {
        name: 'partition',
        labelKey: 'milvus.privilegeCategory.partition',
        privileges: ['CreatePartition', 'DropPartition', 'ShowPartitions', 'HasPartition'],
    },
    {
        name: 'index',
        labelKey: 'milvus.privilegeCategory.index',
        privileges: ['CreateIndex', 'DropIndex', 'IndexDetail'],
    },
    {
        name: 'entity',
        labelKey: 'milvus.privilegeCategory.entity',
        privileges: ['Query', 'Insert', 'Upsert', 'Delete', 'Search', 'Import'],
    },
    {
        name: 'user',
        labelKey: 'milvus.privilegeCategory.user',
        privileges: ['CreateUser', 'DropUser', 'UpdateUser', 'SelectUser'],
    },
    {
        name: 'database',
        labelKey: 'milvus.privilegeCategory.database',
        privileges: ['CreateDatabase', 'DropDatabase', 'ListDatabase', 'DescribeDatabase'],
    },
    {
        name: 'resourceGroup',
        labelKey: 'milvus.privilegeCategory.resourceGroup',
        privileges: ['DescribeResourceGroup', 'ListResourceGroup', 'UpdateResourceGroups', 'CreateResourceGroup', 'DropResourceGroup'],
    },
];
