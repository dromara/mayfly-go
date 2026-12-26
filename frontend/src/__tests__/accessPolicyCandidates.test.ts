/**
 * 对象名候选的作用域解析：选中节点的「自身 + 整棵子树」都要展开成目标类型资源。
 *
 * 作用域语义是勾父节点即覆盖其下全部资源（与后端 scopeCovers 的路径前缀覆盖同口径），
 * 因此勾了「标签/实例/凭证」这类祖先节点时，候选清单必须先从标签树把后代目标类型节点
 * （库名 type=22、Mongo 实例 type=4）展开出来；只从选中路径里截目标段会得到空清单，
 * 表现为下拉永远「该资源下没有可选项」。
 */
import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
    getTagTrees: vi.fn(),
    dbs: vi.fn(),
    tableInfos: vi.fn(),
    columnMetadata: vi.fn(),
    getDbNames: vi.fn(),
    mongoList: vi.fn(),
    databases: vi.fn(),
    collections: vi.fn(),
    listResourcesByTag: vi.fn(),
    hasPerm: vi.fn(),
}));

vi.mock('@/components/auth/auth', () => ({
    hasPerm: (code: string) => mocks.hasPerm(code),
}));
vi.mock('@/views/ops/tag/api', () => ({
    tagApi: { getTagTrees: { request: (params: unknown) => mocks.getTagTrees(params) } },
}));
vi.mock('@/views/ops/db/api', () => ({
    dbApi: {
        dbs: { request: (params: unknown) => mocks.dbs(params) },
        tableInfos: { request: (params: unknown) => mocks.tableInfos(params) },
        columnMetadata: { request: (params: unknown) => mocks.columnMetadata(params) },
    },
}));
vi.mock('@/views/ops/db/db', () => ({
    DbInst: { getDbNames: (db: unknown) => mocks.getDbNames(db) },
}));
vi.mock('@/views/ops/resource', () => ({
    listResourcesByTag: (type: number, tagPath: string) => mocks.listResourcesByTag(type, tagPath),
}));
vi.mock('@/views/ops/mongo/api', () => ({
    mongoApi: {
        mongoList: { request: (params: unknown) => mocks.mongoList(params) },
        databases: { request: (params: unknown) => mocks.databases(params) },
        collections: { request: (params: unknown) => mocks.collections(params) },
    },
}));

import { CANDIDATE_FETCHERS, clearCandidateCaches, type DbTarget } from '@/views/ops/tag/access-policy/candidates';
import { clearScopeTreeCache } from '@/views/ops/tag/access-policy/scopeTree';

const DEV_CERT_PATH = 'default/2|oOxhft886V/5|bmCATH1xcm/';
const DB_PATH = `${DEV_CERT_PATH}22|RCAGmePZAg/`;

/** 与真实标签树同形：default → 实例(2) → 凭证(5) → 库名(22) */
const dbTree = [
    {
        id: 1,
        type: -1,
        code: 'default',
        codePath: 'default/',
        name: '默认',
        children: [
            {
                id: 2,
                type: 2,
                code: 'oOxhft886V',
                codePath: 'default/2|oOxhft886V/',
                name: 'ds-mayfly-go',
                children: [
                    {
                        id: 3,
                        type: 5,
                        code: 'bmCATH1xcm',
                        codePath: DEV_CERT_PATH,
                        name: 'dev_mayfly_go',
                        children: [
                            { id: 4, type: 22, code: 'RCAGmePZAg', codePath: DB_PATH, name: 'mayfly-go', children: [] },
                            {
                                id: 5,
                                type: 22,
                                code: 'LOCALDB',
                                codePath: `${DEV_CERT_PATH}22|LOCALDB/`,
                                name: 'local-db',
                                children: [],
                            },
                        ],
                    },
                    {
                        id: 6,
                        type: 5,
                        code: 'otherCert',
                        codePath: 'default/2|oOxhft886V/5|otherCert/',
                        name: 'other',
                        children: [
                            {
                                id: 7,
                                type: 22,
                                code: 'OTHERDB',
                                codePath: 'default/2|oOxhft886V/5|otherCert/22|OTHERDB/',
                                name: 'other-db',
                                children: [],
                            },
                        ],
                    },
                ],
            },
        ],
    },
];

const mongoTree = [
    {
        id: 1,
        type: -1,
        code: 'default',
        codePath: 'default/',
        name: '默认',
        children: [
            {
                id: 10,
                type: 2,
                code: 'mongoInst',
                codePath: 'default/2|mongoInst/',
                name: 'local-mongo',
                children: [
                    {
                        id: 11,
                        type: 4,
                        code: 'MONGOCODE1',
                        codePath: 'default/2|mongoInst/4|MONGOCODE1/',
                        name: 'mongo-dev',
                        children: [],
                    },
                ],
            },
        ],
    },
];

const dbRecords: Record<string, { code: string; name: string }> = {
    RCAGmePZAg: { code: 'RCAGmePZAg', name: 'ds-mayfly-go' },
    LOCALDB: { code: 'LOCALDB', name: 'local-db' },
    OTHERDB: { code: 'OTHERDB', name: 'other-db' },
};

beforeEach(() => {
    clearScopeTreeCache();
    clearCandidateCaches();
    for (const fn of Object.values(mocks)) {
        fn.mockReset();
    }
    mocks.hasPerm.mockReturnValue(true);
    mocks.getTagTrees.mockImplementation(async (params: { type: unknown }) =>
        String(params.type) === '4' ? mongoTree : dbTree
    );
    mocks.dbs.mockImplementation(async (params: { code?: string }) => {
        const record = params.code ? dbRecords[params.code] : undefined;
        return { list: record ? [record] : [] };
    });
    mocks.getDbNames.mockImplementation(async (db: { code: string }) =>
        db.code === 'LOCALDB' ? ['local_a', 'local_b'] : db.code === 'OTHERDB' ? ['other'] : ['mayfly_go']
    );
    mocks.tableInfos.mockImplementation(async (params: { dbCode: string }) =>
        params.dbCode === 'RCAGmePZAg'
            ? [
                  { tableName: 't_user', tableComment: '用户表' },
                  { tableName: 't_order', tableComment: '  ' },
              ]
            : params.dbCode === 'LOCALDB'
              ? [{ tableName: 't_local', tableComment: '' }]
              : [{ tableName: 't_other', tableComment: '' }]
    );
    mocks.columnMetadata.mockResolvedValue([{ columnName: 'id' }, { columnName: 'name' }]);
    mocks.mongoList.mockResolvedValue({ list: [{ code: 'MONGOCODE1', name: 'mongo-dev' }] });
    mocks.listResourcesByTag.mockResolvedValue([{ code: 'MONGOCODE1', name: 'mongo-dev' }]);
    mocks.databases.mockResolvedValue([{ name: 'app' }, { name: 'report' }]);
    mocks.collections.mockResolvedValue([{ name: 'users' }]);
});

describe('作用域 → 目标资源解析（祖先节点展开子树）', () => {
    it('勾父节点 dev_mayfly_go：展开到其下全部库节点，且不带上兄弟分支的库', async () => {
        const targets = (await CANDIDATE_FETCHERS['db.tables'].targets([DEV_CERT_PATH])) as DbTarget[];
        expect(targets.map((target) => target.key).sort()).toEqual(['LOCALDB:local_a', 'LOCALDB:local_b', 'RCAGmePZAg:mayfly_go']);
        expect(targets.find((target) => target.key === 'RCAGmePZAg:mayfly_go')?.label).toBe('ds-mayfly-go.mayfly_go');
        // 兄弟凭证下的 OTHERDB 不在选中子树里，不能被解析出来
        expect(mocks.dbs.mock.calls.map(([params]) => params.code)).not.toContain('OTHERDB');
        // 解析到目标后能直接取表清单
        const target = targets.find((item) => item.key === 'RCAGmePZAg:mayfly_go')!;
        // 表备注作为候选的展示说明返回，空白备注不占 comment 字段
        expect(await CANDIDATE_FETCHERS['db.tables'].list(target)).toEqual([
            { value: 't_user', comment: '用户表' },
            { value: 't_order' },
        ]);
        expect(mocks.tableInfos).toHaveBeenCalledWith({ dbCode: 'RCAGmePZAg', db: 'mayfly_go', limit: 500, offset: 0 });
        // 返回行数未达限量：表清单完整
        expect(CANDIDATE_FETCHERS['db.tables'].complete(target)).toBe(true);
    });

    it('表清单达到候选限量时标记为不完整，避免 0 命中被误判为拼错', async () => {
        const target = { key: 'RCAGmePZAg:mayfly_go', label: 'ds-mayfly-go.mayfly_go', dbCode: 'RCAGmePZAg', db: 'mayfly_go' };
        mocks.tableInfos.mockResolvedValueOnce(Array.from({ length: 500 }, (_, i) => ({ tableName: `t_${i}`, tableComment: '' })));
        await CANDIDATE_FETCHERS['db.tables'].list(target);
        expect(CANDIDATE_FETCHERS['db.tables'].complete(target)).toBe(false);
        mocks.tableInfos.mockResolvedValueOnce([{ tableName: 't_1', tableComment: '' }]);
        await CANDIDATE_FETCHERS['db.tables'].list(target);
        expect(CANDIDATE_FETCHERS['db.tables'].complete(target)).toBe(true);
    });

    it('mongo 目标解析失败不缓存失败结果，重试可恢复', async () => {
        mocks.listResourcesByTag.mockRejectedValueOnce(new Error('mongo list down'));
        await expect(CANDIDATE_FETCHERS['mongo.databases'].targets(['default/2|mongoInst/'])).rejects.toThrow('mongo list down');
        const retry = await CANDIDATE_FETCHERS['mongo.databases'].targets(['default/2|mongoInst/']);
        expect(retry).toEqual([{ key: 'MONGOCODE1', label: 'mongo-dev', mongoCode: 'MONGOCODE1' }]);
    });

    it('勾叶节点库路径：直接段命中，不与树展开重复取数', async () => {
        const targets = (await CANDIDATE_FETCHERS['db.tables'].targets([DB_PATH])) as DbTarget[];
        expect(targets.map((target) => target.key)).toEqual(['RCAGmePZAg:mayfly_go']);
        expect(mocks.dbs).toHaveBeenCalledTimes(1);
        expect(mocks.dbs).toHaveBeenCalledWith({ code: 'RCAGmePZAg', pageNum: 1, pageSize: 10 });
    });

    it('路径不带尾斜杠也能命中节点自身', async () => {
        const targets = (await CANDIDATE_FETCHERS['db.tables'].targets([DB_PATH.replace(/\/$/, '')])) as DbTarget[];
        expect(targets.map((target) => target.key)).toEqual(['RCAGmePZAg:mayfly_go']);
    });

    it('纯编码引用（不含 "/"）按节点 code 命中', async () => {
        const targets = (await CANDIDATE_FETCHERS['db.tables'].targets(['RCAGmePZAg'])) as DbTarget[];
        expect(targets.map((target) => target.key)).toEqual(['RCAGmePZAg:mayfly_go']);
    });

    it('多选父节点 + 子节点：目标按 key 去重，同一库只反查一次', async () => {
        const targets = (await CANDIDATE_FETCHERS['db.tables'].targets([DEV_CERT_PATH, DB_PATH])) as DbTarget[];
        expect(targets.map((target) => target.key).sort()).toEqual(['LOCALDB:local_a', 'LOCALDB:local_b', 'RCAGmePZAg:mayfly_go']);
        expect(mocks.dbs.mock.calls.length).toBe(2);
    });

    it('不在树里的无关路径解析不到目标：空清单且不发库反查', async () => {
        const targets = await CANDIDATE_FETCHERS['db.tables'].targets(['default/unknown/', 'unrelatedCode']);
        expect(targets).toEqual([]);
        expect(mocks.dbs).not.toHaveBeenCalled();
    });

    it('标签树拉取失败时保留直接段解析兜底（路径里已含库段仍可用）', async () => {
        mocks.getTagTrees.mockRejectedValue(new Error('tag down'));
        const targets = (await CANDIDATE_FETCHERS['db.tables'].targets([DB_PATH])) as DbTarget[];
        expect(targets.map((target) => target.key)).toEqual(['RCAGmePZAg:mayfly_go']);
    });

    it('db.columns 按上一层表名取列清单', async () => {
        const targets = (await CANDIDATE_FETCHERS['db.columns'].targets([DEV_CERT_PATH])) as DbTarget[];
        const target = targets.find((item) => item.key === 'RCAGmePZAg:mayfly_go')!;
        expect(await CANDIDATE_FETCHERS['db.columns'].list(target, 't_user')).toEqual([{ value: 'id' }, { value: 'name' }]);
        expect(mocks.columnMetadata).toHaveBeenCalledWith({ dbCode: 'RCAGmePZAg', db: 'mayfly_go', tableName: 't_user' });
    });

    it('mongo 祖先实例节点展开到其下 Mongo 实例目标，可取库与集合清单', async () => {
        const targets = await CANDIDATE_FETCHERS['mongo.databases'].targets(['default/2|mongoInst/']);
        expect(targets).toEqual([{ key: 'MONGOCODE1', label: 'mongo-dev', mongoCode: 'MONGOCODE1' }]);
        expect(mocks.getTagTrees).toHaveBeenCalledWith({ type: 4 });
        expect(await CANDIDATE_FETCHERS['mongo.databases'].list(targets[0])).toEqual([{ value: 'app' }, { value: 'report' }]);
        expect(await CANDIDATE_FETCHERS['mongo.collections'].list(targets[0], 'app')).toEqual([{ value: 'users' }]);
        expect(mocks.collections).toHaveBeenCalledWith({ code: 'MONGOCODE1', database: 'app' });
    });

    it('多目标中单个库连不上：保留其余可用库的目标，不拖垮整份候选', async () => {
        mocks.getDbNames.mockImplementation(async (db: { code: string }) => {
            if (db.code === 'LOCALDB') {
                throw new Error('db connection failed: access denied');
            }
            return db.code === 'OTHERDB' ? ['other'] : ['mayfly_go'];
        });
        // 实例节点（其下含 RCAGmePZAg / LOCALDB / OTHERDB 三个库）
        const targets = (await CANDIDATE_FETCHERS['db.tables'].targets(['default/2|oOxhft886V/'])) as DbTarget[];
        expect(targets.map((target) => target.key).sort()).toEqual(['OTHERDB:other', 'RCAGmePZAg:mayfly_go']);
    });

    it('作用域内全部目标都连不上时抛出错误（由编辑器给失败重试入口）', async () => {
        mocks.getDbNames.mockRejectedValue(new Error('db connection failed'));
        await expect(CANDIDATE_FETCHERS['db.tables'].targets([DB_PATH])).rejects.toThrow('db connection failed');
    });

    it('无 db:base 权限时实时库名不请求，DB 候选降级为空（不触发 501 跳 401）', async () => {
        mocks.hasPerm.mockReturnValue(false);
        const targets = await CANDIDATE_FETCHERS['db.tables'].targets([DB_PATH]);
        expect(targets).toEqual([]);
        expect(mocks.getDbNames).not.toHaveBeenCalled();
        expect(mocks.hasPerm).toHaveBeenCalledWith('db:base');
    });

    it('作用域为空时返回空目标且不请求标签树', async () => {
        expect(await CANDIDATE_FETCHERS['db.tables'].targets([])).toEqual([]);
        expect(mocks.getTagTrees).not.toHaveBeenCalled();
    });
});
