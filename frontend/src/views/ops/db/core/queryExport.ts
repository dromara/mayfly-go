import { baseUrl, joinClientParams } from '@/common/request';
import { downloadBlob } from '@/common/utils/file';
import { i18n } from '@/i18n';
import { Msg } from '@/hooks/useI18n';

/** 导出入参：与后端 form.QueryExportForm 一致 */
export interface QueryExportParam {
    /** 库资源编码（t_db.code） */
    dbCode: string;
    db: string;
    sql: string;
    format: string;
}

/**
 * 查询结果导出可选格式（单一真源）：与后端 export 注册表里的非脚本类格式对齐。
 * SQL 编辑器工具条的「导出查询结果」与结果页签的「导出全量」都从这里渲染菜单，
 * 避免两处各写一份格式清单后在新增格式时漂移
 */
export const QUERY_EXPORT_FORMATS = [
    { format: 'xlsx', labelKey: 'db.exportExcel' },
    { format: 'csv', labelKey: 'db.exportCsv' },
    { format: 'json', labelKey: 'db.exportJson' },
] as const;

/**
 * 全量导出一次查询的结果集。
 *
 * 不导出页面上已有的行：页面结果被行数上限截断过，拿它导出的是一份缺尾巴的 CSV，
 * 而文件看起来完全正常。这里让服务端重跑同一条语句并把全部行写进文件。
 *
 * 走原生 fetch 而不是 Api 封装：产物是文件流，而统一封装会把响应当 JSON 解析。
 * 失败时后端返回的是 JSON 业务错误（下载头还没写出），因此必须按 content-type 分流，
 * 否则用户会把一份错误 JSON 当数据文件存下来。
 */
export async function exportQueryResult(param: QueryExportParam): Promise<boolean> {
    const url = `${baseUrl}/dbs/${param.dbCode}/export-query?${joinClientParams()}`;

    let res: Response;
    try {
        res = await fetch(url, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ db: param.db, sql: param.sql, format: param.format }),
        });
    } catch (e: unknown) {
        // 浏览器给的原因串本身不是文案键，作为参数嵌进自己的话术里：只报原因会让中文界面
        // 弹出一整句英文，只报「导出失败」又把唯一可定位的信息丢了
        Msg.error('db.exportSendFailed', { detail: e instanceof Error ? e.message : String(e) });
        return false;
    }

    if (!res.ok) {
        Msg.error('db.exportHttpFailed', { status: res.status });
        return false;
    }

    try {
        const contentType = res.headers.get('content-type') ?? '';
        if (contentType.includes('application/json')) {
            // 校验没过（非只读语句、格式不支持、被策略拦下）：把服务端的原话给出，不落成文件
            const body = (await res.json()) as { msg?: string };
            Msg.error(body?.msg || 'db.exportFailed');
            return false;
        }

        const filename = resolveFilename(res.headers.get('content-disposition'), param);
        const blob = await res.blob();
        if (param.format === 'xlsx') {
            // xlsx 自身是 zip，但下载流统一套了一层 gzip：直接存 .xlsx.gz 时 Excel 打不开。
            // 有解压能力就解出一份真正的 .xlsx（解压到结尾同时证明流是完整的，残缺流会抛错）；
            // 老环境没有 DecompressionStream 时退回统一 gzip 校验 + 原样保存，不让人连导出都用不了
            const unpacked = await gunzipBlob(blob);
            if (unpacked) {
                downloadBlob(unpacked, stripGzipSuffix(filename));
                return true;
            }
        }
        if (!(await isCompleteGzip(blob))) {
            // 下载头已经写出，服务端在这之后的失败（脱敏计划不可用、中途断连等）只能混进已开始的
            // 流里：响应仍是 200 且 content-type 不是 JSON。此时流尾是服务端的原话，摘出来给操作者
            Msg.error('db.exportIncomplete', { detail: await tailText(blob) });
            return false;
        }
        downloadBlob(blob, filename);
        return true;
    } catch {
        // 响应体读取/落盘阶段的意外异常（连接中断、响应体已损坏）同样不向上抛：
        // 调用方按 boolean 约定收尾，保证导出按钮不会卡在 loading 或产生未处理的 Promise 拒绝
        Msg.error('db.exportFailed');
        return false;
    }
}

/**
 * 产物必须是**能被完整解压**的 gzip，而不是只看魔术号。
 *
 * 服务端中途失败时写进流尾的是一段错误文本，文件开头仍是合法的 gzip 魔术号：只校验魔术号会把
 * 一份少了尾巴的内容存成数据文件，用户拿它做判断甚至导出去，而文件看起来完全正常。解压到结尾
 * 才能把「少了尾巴」这件事在下载当场变成一条错误。
 *
 * 完整解压不额外增加内存峰值：调用前整个响应已经被 res.blob() 取进内存，这里逐块丢弃解码结果。
 * 老环境没有 DecompressionStream 时退回魔术号判定——不能因为校验能力缺失就让人连导出都用不了
 */
async function isCompleteGzip(blob: Blob): Promise<boolean> {
    if (blob.size < 2 || typeof blob.stream !== 'function' || typeof DecompressionStream === 'undefined') {
        return blob.size >= 2 && isGzipHead(blob);
    }
    if (!(await isGzipHead(blob))) {
        return false;
    }
    try {
        const reader = blob.stream().pipeThrough(new DecompressionStream('gzip')).getReader();
        for (;;) {
            const { done } = await reader.read();
            if (done) {
                return true;
            }
        }
    } catch {
        return false;
    }
}

// isGzipHead 前两字节是否为 gzip 魔术号（1f 8b）：不靠文件名推格式
async function isGzipHead(blob: Blob): Promise<boolean> {
    if (blob.size < 2) {
        return false;
    }
    const head = new Uint8Array(await blob.slice(0, 2).arrayBuffer());
    return head[0] === 0x1f && head[1] === 0x8b;
}

/**
 * 完整解压一份 gzip 响应；失败或当前环境没有解压能力时返回 null。
 * 只用于 xlsx 落盘前的去壳：其它格式保持「原样保存 .gz」的既有契约
 */
async function gunzipBlob(blob: Blob): Promise<Blob | null> {
    if (typeof DecompressionStream === 'undefined' || typeof blob.stream !== 'function') {
        return null;
    }
    if (!(await isGzipHead(blob))) {
        return null;
    }
    const parts: Uint8Array<ArrayBuffer>[] = [];
    try {
        const reader = blob.stream().pipeThrough(new DecompressionStream('gzip')).getReader();
        for (;;) {
            const { done, value } = await reader.read();
            if (done) {
                break;
            }
            // 复制成独立 ArrayBuffer 的视图：流读出的 Uint8Array 泛型是 ArrayBufferLike，不能直接当 BlobPart
            parts.push(new Uint8Array(value));
        }
    } catch {
        return null;
    }
    return new Blob(parts);
}

/** 去掉服务端文件名末尾的 .gz（仅在已成功解压后调用） */
export function stripGzipSuffix(filename: string): string {
    return filename.replace(/\.gz$/i, '');
}

// tailText 取流尾可读文本作为错误详情：只取末尾若干字节，gzip 二进制前缀对排查无意义
async function tailText(blob: Blob): Promise<string> {
    const slice = await blob.slice(Math.max(0, blob.size - 400)).text();
    const plain = slice.replace(/[^\u0020-\u007e\u4e00-\u9fff]+/g, ' ').trim();
    return plain || i18n.global.t('db.exportFailed');
}

/** 从响应头取文件名；拿不到就按库名+时间自己给一个，不能出现无文件名下载 */
export function resolveFilename(contentDisposition: string | null, param: QueryExportParam): string {
    const matched = contentDisposition?.match(/filename\*?=(?:UTF-8'')?"?([^";]+)"?/i);
    const name = matched?.[1]?.trim();
    if (name) {
        return decodeURIComponent(name);
    }
    const stamp = new Date().toISOString().slice(0, 19).replace(/[-:T]/g, '');
    return `${param.db || 'query'}-${stamp}.${param.format}.gz`;
}


