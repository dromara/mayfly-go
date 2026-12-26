/**
 * 标签 codePath 协议（与后端 server/internal/tag/domain/entity/tag_tree.go 对齐）的纯函数入口：
 * 格式 `tag1/tag2/type|code/5|cert/`，普通标签段不含 `|`，资源段为 `type|code`。
 *
 * 解析、反向构造、父/祖先标签路径推导与关键字过滤统一收口于此，
 * 避免各组件各自 split('/')/split('|') 造成边界（尾斜杠、空段、畸形类型段）处理漂移。
 */
import { isPrefixSubsequence } from '@/common/utils/string';

export const CODE_PATH_SEPARATOR = '/';
export const RESOURCE_SEPARATOR = '|';
/** 普通标签段的类型值（与后端 TagTypeTag 对齐） */
export const TAG_NODE_TYPE = -1;

/** 资源段：codePath 中的 `type|code` */
export interface CodePathSection {
    type: number;
    code: string;
}

/** codePath 解析结果：标签路径 + 自顶向下的有序资源段 */
export interface CodePathSections {
    /** 标签路径段拼合结果，形如 `tag1/tag2/`；纯资源根下为空串 */
    tagPath: string;
    resources: CodePathSection[];
}

/** codePath 单个节点段：类型、编码与该段对应的累积路径 */
export interface CodePathNodeSection extends CodePathSection {
    /** 该段对应的累积路径，如 `a/b/5|cert/` */
    codePath: string;
}

/** 解析单个非空段：普通标签段类型为 TAG_NODE_TYPE，畸形资源段（type 非数字）返回 null */
function parseSection(section: string): (CodePathSection & { resource: boolean }) | null {
    const sepIndex = section.indexOf(RESOURCE_SEPARATOR);
    if (sepIndex < 0) {
        return { type: TAG_NODE_TYPE, code: section, resource: false };
    }
    const rawType = section.slice(0, sepIndex);
    const type = Number(rawType);
    // 畸形资源段（type 非数字或为空）跳过：避免把 NaN 交给根贡献者映射后跨类型误匹配
    if (rawType.trim() === '' || !Number.isFinite(type)) {
        return null;
    }
    return { type, code: section.slice(sepIndex + 1), resource: true };
}

/**
 * 逐段解析 codePath 为节点列表（保留每段累积路径），供面包屑等展示层逐个渲染节点。
 * 空段与畸形资源段跳过。
 */
export function parseCodePathNodes(codePath: string): CodePathNodeSection[] {
    const result: CodePathNodeSection[] = [];
    let prefix = '';
    for (const section of (codePath || '').split(CODE_PATH_SEPARATOR)) {
        if (!section) {
            continue;
        }
        const parsed = parseSection(section);
        if (!parsed) {
            continue;
        }
        prefix += section + CODE_PATH_SEPARATOR;
        result.push({ type: parsed.type, code: parsed.code, codePath: prefix });
    }
    return result;
}

/**
 * 解析 codePath 为标签路径与有序资源段。
 * 标签段不含 `|`；资源段为 `类型|code`；畸形资源段（type 非数字）跳过。
 */
export function parseCodePath(codePath: string): CodePathSections {
    let tagPath = '';
    const resources: CodePathSection[] = [];
    for (const section of (codePath || '').split(CODE_PATH_SEPARATOR)) {
        if (!section) {
            continue;
        }
        const parsed = parseSection(section);
        if (!parsed) {
            continue;
        }
        if (parsed.resource) {
            resources.push({ type: parsed.type, code: parsed.code });
        } else {
            tagPath += parsed.code + CODE_PATH_SEPARATOR;
        }
    }
    return { tagPath, resources };
}

/**
 * codePath 的反向构造（与 parseCodePath 共用同一对分隔符常量，两侧格式不可能漂移）。
 *
 * 模块要给「资源的子层」拼跳转路径时一律走这里，不要手写 `${type}|${code}/`：
 * 段顺序、尾部分隔符、空标签路径这三处细节写错只会表现为「跳过去没定位」，静默且难查。
 */
export function buildCodePath(tagPath: string, sections: Array<{ type: number; code: string | number }>): string {
    if (!tagPath) {
        return '';
    }
    const tail = sections
        .filter((s) => s.code !== '' && s.code !== undefined && s.code !== null)
        .map((s) => `${s.type}${RESOURCE_SEPARATOR}${s.code}`)
        .join(CODE_PATH_SEPARATOR);
    return tail ? `${tagPath}${tail}${CODE_PATH_SEPARATOR}` : tagPath;
}

/** 拆分 codePath 的前导标签段（遇首个资源段或空段截止） */
export function splitTagSegments(codePath: string): string[] {
    const segs: string[] = [];
    for (const seg of codePath.split(CODE_PATH_SEPARATOR)) {
        // 资源段带 `|`（type|code），遇到即截止：父路径只由标签段组成，
        // 历史脏数据里资源段可能重复多段，逐段 pop 仍会残留
        if (!seg || seg.includes(RESOURCE_SEPARATOR)) {
            break;
        }
        segs.push(seg);
    }
    return segs;
}

/** 返回 codePath 每个层级前缀（跳过空段），用于批量加载各层级标签信息 */
export function allPrefixCodePaths(codePath: string): string[] {
    if (!codePath) {
        return [];
    }
    const result: string[] = [];
    let current = '';
    for (const part of codePath.split(CODE_PATH_SEPARATOR)) {
        if (!part) {
            continue;
        }
        current += part + CODE_PATH_SEPARATOR;
        result.push(current);
    }
    return result;
}

/**
 * 接口返回的 tags 是完整路径（含资源自身节点段，如 `default/1|code/`），
 * 表单保存/标签树选择器只认父标签路径（如 `default/`）：剥离资源段及之后内容。
 */
export function toParentTagPaths(list: unknown): string[] {
    if (!Array.isArray(list)) {
        return [];
    }
    const out: string[] = [];
    const seen = new Set<string>();
    for (const item of list) {
        // 非字符串元素（null/数字）不参与路径拼接：String(null) 会产出 'null/' 伪路径
        if (typeof item !== 'string') {
            continue;
        }
        const segs = splitTagSegments(item);
        if (!segs.length) {
            continue;
        }
        const parent = `${segs.join(CODE_PATH_SEPARATOR)}${CODE_PATH_SEPARATOR}`;
        if (!seen.has(parent)) {
            seen.add(parent);
            out.push(parent);
        }
    }
    return out;
}

/**
 * 分组下拉默认展开的祖先标签路径：选中任意层级分组时给出其全部祖先路径（不含自身）。
 * 只按路径段推导，不依赖标签选项是否已异步加载；按首次出现序去重。
 */
export function toAncestorTagPaths(list: unknown): string[] {
    if (!Array.isArray(list)) {
        return [];
    }
    const out: string[] = [];
    const seen = new Set<string>();
    for (const item of list) {
        if (typeof item !== 'string') {
            continue;
        }
        const segs = splitTagSegments(item);
        // 末段是选中分组自身，仅展开它之前的全部层级
        let acc = '';
        for (let i = 0; i < segs.length - 1; i++) {
            acc += segs[i] + CODE_PATH_SEPARATOR;
            if (!seen.has(acc)) {
                seen.add(acc);
                out.push(acc);
            }
        }
    }
    return out;
}

/** 标签树节点关键字过滤：空关键字全匹配，否则按 codePath 或名称做前缀子序列匹配 */
export function matchTagTreeNode(keyword: unknown, node: { codePath?: string; name?: string }): boolean {
    const value = String(keyword ?? '');
    return !value || isPrefixSubsequence(value, node.codePath || '') || isPrefixSubsequence(value, node.name || '');
}
