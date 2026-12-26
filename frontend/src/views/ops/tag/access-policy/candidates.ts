import { hasPerm } from '@/components/auth/auth';
import { dbApi } from '@/views/ops/db/api';
import { DbInst } from '@/views/ops/db/db';
import { DbGetDbNamesMode } from '@/views/ops/db/enums';
import { mongoApi } from '@/views/ops/mongo/api';
import { TagResourceTypeEnum } from '@/common/commonEnum';
import { listResourcesByTag } from '@/views/ops/resource';
import { parseCodePath } from '@/views/ops/tag/codePath';
import { fetchScopeTree, scopeTreeType, type ScopeTreeNode } from './scopeTree';

/**
 * 对象名候选清单的来源实现。
 *
 * 种类声明的是「候选来自哪个源键」（后端注册表），这里登记「该源键怎么取数」：两者按源键解耦，
 * 新增一层可枚举对象 = 后端加一个源键 + 这里加一个 fetcher，种类声明与控件渲染都不改。
 * 未在此登记的源键一律按「无候选」降级为手输（配置面的体验降级，不影响任何授权判定）。
 */

/** 一个可取元数据的具体资源目标（作用域节点解析到不了具体资源时为空） */
export interface CandidateTarget {
    /** 去重键 */
    key: string;
    /** 展示名（含层级，避免多个库/实例下同名目标无法区分） */
    label: string;
}

export interface DbTarget extends CandidateTarget {
    /** 库资源编码（t_db.code） */
    dbCode: string;
    /** 物理库名：t-infos / c-metadata 的 db 参数必须是真实库名，不是资源展示名 */
    db: string;
}

export interface MongoTarget extends CandidateTarget {
    mongoCode: string;
}

/** 一条候选对象：value 是落库/试算的规范对象名，comment 只用于下拉里的次要说明（如表备注） */
export interface CandidateOption {
    value: string;
    comment?: string;
}

export interface CandidateFetcher {
    /** 从勾选的作用域节点解析出可取数的具体资源目标；返回空数组表示作用域解析不到具体资源 */
    targets(scopeRefs: string[]): Promise<CandidateTarget[]>;
    /**
     * 本层的对象名清单。
     *
     * qualifier 是上一层已选中的限定符（如取列时的表名）；无上一层时为 undefined。
     */
    list(target: CandidateTarget, qualifier?: string): Promise<CandidateOption[]>;
    /**
     * 清单是否覆盖了该模式可能命中的全部对象。
     *
     * 决定「命中 0 个」能不能被判成「大概拼错了」：表/集合清单是完整的（0 命中即真不命中），
     * 而列清单只覆盖已打开的那些表（0 命中可能只是那张表还没展开），不能报警。
     * 表清单达到限量被截断时也不是完整清单，此时不能把 0 命中当成拼错。
     */
    complete(target?: CandidateTarget, qualifier?: string): boolean;
}

/** 库名段（22|dbCode）：数据库对象的定位锚点 */
const DB_NODE_TYPE = TagResourceTypeEnum.Db.value;
/** mongo 实例段（4|mongoCode） */
const MONGO_NODE_TYPE = TagResourceTypeEnum.Mongo.value;

/**
 * 取 codePath 里某类资源段的编码（`type|code` 中的 code）。
 *
 * 一条 codePath 可能带多段同类（深层嵌套），返回全部去重段：规则挂在目录节点时取不到任何编码，
 * 这正是「解析不到具体资源」的信号，调用方据此退化为手输而不是发一个必然失败的元数据请求。
 */
function scopeCodesForType(codePaths: string[], type: number): string[] {
    const codes = new Set<string>();
    for (const path of codePaths || []) {
        if (!path || !path.includes('/')) {
            // 纯编码型引用（数据面 ACL 写的 scopeRef）不含路径，无法据此定位资源
            continue;
        }
        for (const section of parseCodePath(path).resources) {
            if (section.code && section.type === type) {
                codes.add(section.code);
            }
        }
    }
    return [...codes];
}

/**
 * 作用域引用 → 目标类型资源编码（targetType：22=库名、4=Mongo 实例）。
 *
 * 作用域语义是「选中节点自身 + 整棵子树」：勾上层标签/实例/凭证节点时，具体资源节点在它下面，
 * 只从引用路径里截 targetType 段会得到空清单（勾父节点后清单永远显示「该资源下没有可选项」）。
 * 因此先用路径里直接含目标段的引用（快路径，也兼容不在当前树里的路径），再用标签树把每个
 * 选中节点展开成其下全部目标类型节点；纯编码引用（不含 "/"）按节点 code 命中。
 */
async function resourceCodesUnderScopes(scopeRefs: string[], targetType: number): Promise<string[]> {
    const codes = new Set(scopeCodesForType(scopeRefs, targetType));
    const refs = (scopeRefs || []).filter((ref) => !!ref);
    if (!refs.length) {
        return [];
    }
    const tree = await fetchScopeTree(scopeTreeType(targetType));
    if (!tree.length) {
        return [...codes];
    }
    const bareCodes = new Set(refs.filter((ref) => !ref.includes('/')));
    // 节点自身与后代都算命中：统一去掉尾部 "/" 再比，避免选中节点的 codePath 写法差异（带/不带尾斜杠）漏掉自身
    const trimSlash = (value: string) => value.replace(/\/+$/, '');
    const pathRefs = refs.filter((ref) => ref.includes('/')).map(trimSlash).filter(Boolean);
    const matchesPath = (codePath: string, ref: string) => {
        const path = trimSlash(codePath || '');
        return path === ref || path.startsWith(`${ref}/`);
    };
    const walk = (nodes: ScopeTreeNode[]) => {
        for (const node of nodes) {
            if (Number(node.type) === targetType && (bareCodes.has(node.code) || pathRefs.some((ref) => matchesPath(node.codePath, ref)))) {
                codes.add(node.code);
            }
            if (node.children?.length) {
                walk(node.children);
            }
        }
    };
    walk(tree);
    return [...codes];
}

// 元数据是低频变更数据，但跨弹窗/多次切换种类要复用：按资源编码在会话内缓存（与 shared.ts 的
// 资源树缓存同口径，失败不写缓存，避免一次连不上就永久拿不到清单）。
const dbTargetsCache = new Map<string, DbTarget[]>();
const dbTargetsPending = new Map<string, Promise<DbTarget[]>>();
const mongoTargetsCache = new Map<string, MongoTarget[]>();
const mongoTargetsPending = new Map<string, Promise<MongoTarget[]>>();

/** 库资源编码 → 可取数的目标（一个库资源可能配置了多个物理库，各自一个目标） */
async function resolveDbTargets(dbCode: string): Promise<DbTarget[]> {
    const cached = dbTargetsCache.get(dbCode);
    if (cached) {
        return cached;
    }
    const pending = dbTargetsPending.get(dbCode);
    if (pending) {
        return pending;
    }
    let task: Promise<DbTarget[]>;
    task = (async () => {
        // 库记录 id 是内部主键，不允许让运维手填：由稳定 code 反查（/dbs 支持 code 过滤）
        const page = await dbApi.dbs.request({ code: dbCode, pageNum: 1, pageSize: 10 });
        const db = (page.list || []).find((item) => item.code === dbCode);
        if (!db) {
            return [];
        }
        // 「实时获取库名」走 /instances/databases/:ac（受 db:base 权限码保护）：只被授予授权策略
        // 权限（无 db:base）的账号不能发这个请求，否则 501 会被全局请求层当作未授权跳 401，把
        // 编辑策略弹窗踢走。候选取数只是编辑增强，缺码时该目标降级为不可取数（仍可手输）。
        if (db.getDatabaseMode !== DbGetDbNamesMode.Assign.value && !hasPerm('db:base')) {
            return [];
        }
        const names = await DbInst.getDbNames(db);
        const targets: DbTarget[] = (names || []).map((name) => ({ key: `${db.code}:${name}`, label: `${db.name}.${name}`, dbCode: db.code, db: name }));
        return targets.sort((a, b) => a.db.localeCompare(b.db));
    })()
        .then((targets) => {
            if (targets.length) {
                dbTargetsCache.set(dbCode, targets);
            }
            return targets;
        })
        .finally(() => {
            // clearCandidateCaches 后同编码可能已发起新请求：只清自己的 pending，避免旧请求误删新占位
            if (dbTargetsPending.get(dbCode) === task) {
                dbTargetsPending.delete(dbCode);
            }
        });
    dbTargetsPending.set(dbCode, task);
    return task;
}

/** mongo 实例编码 → 目标（统一资源模型：code 即稳定身份） */
async function resolveMongoTargets(mongoCode: string): Promise<MongoTarget[]> {
    const cached = mongoTargetsCache.get(mongoCode);
    if (cached) {
        return cached;
    }
    const pending = mongoTargetsPending.get(mongoCode);
    if (pending) {
        return pending;
    }
    let task: Promise<MongoTarget[]>;
    task = (async () => {
        const list = await listResourcesByTag(MONGO_NODE_TYPE, '');
        const instance = list.find((item) => item.code === mongoCode);
        if (!instance) {
            return [];
        }
        const targets: MongoTarget[] = [{ key: instance.code, label: instance.name || '-', mongoCode: instance.code }];
        mongoTargetsCache.set(mongoCode, targets);
        return targets;
    })().finally(() => {
        if (mongoTargetsPending.get(mongoCode) === task) {
            mongoTargetsPending.delete(mongoCode);
        }
    });
    mongoTargetsPending.set(mongoCode, task);
    return task;
}

async function targetsByType(scopeRefs: string[], type: number, resolve: (code: string) => Promise<CandidateTarget[]>): Promise<CandidateTarget[]> {
    const codes = await resourceCodesUnderScopes(scopeRefs, type);
    if (!codes.length) {
        return [];
    }
    // 粗粒度作用域（如勾根/目录/实例）会展开出多个库：单个目标连不上不能拖垮整份候选，
    // 保留可用目标继续给清单；只有全部目标都失败才报错让用户重试。
    const settled = await Promise.allSettled(codes.map((code) => resolve(code)));
    let firstError: unknown;
    let hasFailure = false;
    const groups: CandidateTarget[][] = [];
    for (const result of settled) {
        if (result.status === 'fulfilled') {
            groups.push(result.value);
        } else {
            hasFailure = true;
            if (firstError === undefined) {
                firstError = result.reason;
            }
        }
    }
    if (hasFailure && !groups.some((group) => group.length > 0)) {
        throw firstError;
    }
    const seen = new Set<string>();
    const out: CandidateTarget[] = [];
    for (const group of groups) {
        for (const target of group) {
            if (!seen.has(target.key)) {
                seen.add(target.key);
                out.push(target);
            }
        }
    }
    return out;
}

/** 表清单限量：超大 schema 的库一次全量拉会拖住抽屉，且预览只需要前若干张（口径与资源树阈值一致） */
const CANDIDATE_LIMIT = 500;
/** 最近一次表清单是否完整（返回行数 < 限量才完整；达到限量为截断） */
const tableListComplete = new Map<string, boolean>();

/** 取库下的表名与表备注（备注仅作下拉展示，不进入保存的模式字段） */
async function listTables(target: DbTarget): Promise<CandidateOption[]> {
    const tables = await dbApi.tableInfos.request({ dbCode: target.dbCode, db: target.db, limit: CANDIDATE_LIMIT, offset: 0 });
    const rows = tables || [];
    tableListComplete.set(target.key, rows.length < CANDIDATE_LIMIT);
    return rows.map((table) => {
        const comment = (table.tableComment || '').trim();
        return comment ? { value: table.tableName, comment } : { value: table.tableName };
    });
}

/** 取表下的列名（c-metadata 已按当前账号过滤无权列，与数据面口径一致） */
async function listColumns(target: DbTarget, table?: string): Promise<CandidateOption[]> {
    if (!table) {
        return [];
    }
    const columns = await dbApi.columnMetadata.request({ dbCode: target.dbCode, db: target.db, tableName: table });
    return (columns || []).map((column) => ({ value: column.columnName }));
}

async function listDatabases(target: MongoTarget): Promise<CandidateOption[]> {
    const databases = await mongoApi.databases.request({ code: target.mongoCode });
    return (databases || []).map((database) => ({ value: database.name }));
}

async function listCollections(target: MongoTarget, database?: string): Promise<CandidateOption[]> {
    if (!database) {
        return [];
    }
    const collections = await mongoApi.collections.request({ code: target.mongoCode, database });
    return (collections || []).map((collection) => ({ value: collection.name }));
}

export const CANDIDATE_FETCHERS: Record<string, CandidateFetcher> = {
    'db.tables': {
        targets: (scopeRefs) => targetsByType(scopeRefs, DB_NODE_TYPE, resolveDbTargets),
        list: (target) => listTables(target as DbTarget),
        // 达到限量时清单可能被截断，不能把「0 命中」判成拼错；未取过数也按不完整保守处理
        complete: (target) => (target ? tableListComplete.get(target.key) ?? false : false),
    },
    'db.columns': {
        targets: (scopeRefs) => targetsByType(scopeRefs, DB_NODE_TYPE, resolveDbTargets),
        // 限定符就是上一层选中的表名
        list: (target, qualifier) => listColumns(target as DbTarget, qualifier),
        // 列清单只覆盖已打开的那些表：命中 0 不能当成拼错
        complete: () => false,
    },
    'mongo.databases': {
        targets: (scopeRefs) => targetsByType(scopeRefs, MONGO_NODE_TYPE, resolveMongoTargets),
        list: (target) => listDatabases(target as MongoTarget),
        complete: () => true,
    },
    'mongo.collections': {
        targets: (scopeRefs) => targetsByType(scopeRefs, MONGO_NODE_TYPE, resolveMongoTargets),
        list: (target, qualifier) => listCollections(target as MongoTarget, qualifier),
        complete: () => true,
    },
};

/** 该源键是否有取数实现（未登记的源退化为手输） */
export function hasCandidateFetcher(source?: string) {
    return !!source && !!CANDIDATE_FETCHERS[source];
}

/** 作废会话内元数据缓存（进入策略页时调用，与 clearAccessPolicyCaches 同一时机） */
export function clearCandidateCaches() {
    dbTargetsCache.clear();
    dbTargetsPending.clear();
    mongoTargetsCache.clear();
    mongoTargetsPending.clear();
    tableListComplete.clear();
}
