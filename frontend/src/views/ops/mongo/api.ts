import Api from '@/common/Api';
import type {
    AggParam,
    BatchDeleteParam,
    BatchUpdateParam,
    ConfirmNameParam,
    DeleteDocsParam,
    ExportParam,
    InsertDocsParam,
    MongoCollection,
    MongoCollectionMeta,
    MongoCommandSpec,
    MongoDatabase,
    MongoDocPage,
    MongoExportResult,
    MongoWriteResult,
    QueryDocsParam,
    RunCommandParam,
    UpdateDocParam,
} from './types';

/**
 * Mongo 模块 API（统一资源模型：实例身份统一使用 code）。
 *
 * 数据面入口与后端一一对应：文档读写走 /query、/docs、/doc、/docs/delete，
 * 结构变更走集合与库的专用端点（不再借 run-command 执行 drop），命令控制台走 /run-command + /commands。
 */
export const mongoApi = {
    // ---- 拓扑 ----
    databases: Api.newGet<MongoDatabase[], { code: string }>('/mongos/{code}/databases'),
    collections: Api.newGet<MongoCollection[], { code: string; database: string }>('/mongos/{code}/databases/{database}/collections'),
    createCollection: Api.newPost<void, { code: string; database: string; collection: string }>('/mongos/{code}/databases/{database}/collections'),
    dropCollection: Api.newDelete<void, ConfirmNameParam>('/mongos/{code}/databases/{database}/collections/{collection}'),
    dropDatabase: Api.newDelete<void, { code: string; database: string; confirmName: string }>('/mongos/{code}/databases/{database}'),
    collectionMeta: Api.newGet<MongoCollectionMeta, { code: string; database: string; collection: string }>(
        '/mongos/{code}/databases/{database}/collections/{collection}/meta'
    ),
    createIndexes: Api.newPost<void, { code: string; database: string; collection: string; indexes: unknown }>(
        '/mongos/{code}/databases/{database}/collections/{collection}/indexes'
    ),
    dropIndex: Api.newDelete<void, ConfirmNameParam & { index: string }>('/mongos/{code}/databases/{database}/collections/{collection}/indexes/{index}'),

    // ---- 文档数据面 ----
    queryDocs: Api.newPost<MongoDocPage, QueryDocsParam>('/mongos/{code}/query'),
    insertDocs: Api.newPost<MongoWriteResult, InsertDocsParam>('/mongos/{code}/docs'),
    updateDoc: Api.newPut<MongoWriteResult, UpdateDocParam>('/mongos/{code}/doc'),
    deleteDocs: Api.newPost<MongoWriteResult, DeleteDocsParam>('/mongos/{code}/docs/delete'),
    aggregate: Api.newPost<MongoDocPage, AggParam>('/mongos/{code}/aggregate'),
    updateByFilter: Api.newPost<MongoWriteResult, BatchUpdateParam>('/mongos/{code}/docs/update'),
    deleteByFilter: Api.newPost<MongoWriteResult, BatchDeleteParam>('/mongos/{code}/docs/delete-by-filter'),
    exportDocs: Api.newPost<MongoExportResult, ExportParam>('/mongos/{code}/export'),

    // ---- 命令控制台 ----
    commands: Api.newGet<MongoCommandSpec[], { code: string }>('/mongos/{code}/commands'),
    runCommand: Api.newPost<Record<string, unknown>, RunCommandParam>('/mongos/{code}/run-command'),
};
