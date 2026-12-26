import type { LocateChild } from './types';

/**
 * 节点路径协议：非标签业务节点的身份真源。
 *
 * 段编码 `${kind}:${encodeURIComponent(code)}`，段间 `/`；code 内的 `/`、`:`、`%` 经转义后
 * 解码可逆。kind 受 NodeKind 约定约束（kebab-case，不含 `/` 与 `:`），因此无需转义。
 */
export function encodeNodePath(path: readonly LocateChild[]): string {
    return path.map((seg) => `${seg.kind}:${encodeURIComponent(seg.code)}`).join('/');
}

/**
 * 标签分支作用域内的节点 key：标签 codePath 以 `/` 结尾，直接拼接 path 编码得到 `<tagPath><pathKey>`。
 *
 * path 仍是资源身份真源（类型筛选、子层路径连续性校验、定位匹配都只看 path）；
 * key 额外带分支前缀，使同一资源挂多个标签时各分支副本在树索引/展开态/选中态中互不冲突。
 * 无标签作用域（根外/单测夹具）时等价于 encodeNodePath(path)。
 */
export function encodeScopedNodeKey(scope: string | undefined, path: readonly LocateChild[]): string {
    const pathKey = encodeNodePath(path);
    return scope ? `${scope}${pathKey}` : pathKey;
}

function decodeCode(raw: string): string {
    try {
        return decodeURIComponent(raw);
    } catch {
        return raw;
    }
}

/** 路径 key 解码（与 encodeNodePath 互逆；畸形段回落为空 kind / 原样 code，不抛错） */
export function decodeNodePath(key: string): LocateChild[] {
    if (!key) {
        return [];
    }
    return key.split('/').map((part) => {
        const sep = part.indexOf(':');
        if (sep <= 0) {
            return { kind: '', code: decodeCode(part) };
        }
        return { kind: part.slice(0, sep), code: decodeCode(part.slice(sep + 1)) };
    });
}

/**
 * 在已编码的父 key 后追加一段（仅用于非标签业务节点）。
 *
 * 等价于 encodeNodePath([...decodeNodePath(parentKey), seg])，但免去解码/重编码开销，
 * 且保证与 encodeNodePath 逐字一致（子节点 key 与 path 同源）。不得用于标签 codePath（以 `/` 结尾）。
 */
export function appendNodePathKey(parentKey: string, seg: LocateChild): string {
    const tail = `${seg.kind}:${encodeURIComponent(seg.code)}`;
    return parentKey ? `${parentKey}/${tail}` : tail;
}

/** 路径首段 kind（资源根类型筛选依据） */
export function pathRootKind(path: readonly LocateChild[]): string | undefined {
    return path[0]?.kind;
}

/**
 * path 编码 key 的逐层前缀（含自身）：`a:x/b:y/c:z` → [`a:x`, `a:x/b:y`, `a:x/b:y/c:z`]。
 *
 * 用于懒加载树按 key 逐层展开定位；非 path 编码 key（存在无 kind 段，如裸 key `db0`）
 * 不臆造前缀，原样作为单段返回。
 */
export function pathKeyPrefixes(key: string): string[] {
    if (!key) {
        return [];
    }
    const path = decodeNodePath(key);
    if (path.some((seg) => !seg.kind)) {
        return [key];
    }
    return path.map((_, index) => encodeNodePath(path.slice(0, index + 1)));
}

/** 路径末段是否等于给定段（外部定位精确匹配） */
export function pathEndsWith(path: readonly LocateChild[], seg: LocateChild): boolean {
    const last = path[path.length - 1];
    return !!last && last.kind === seg.kind && last.code === seg.code;
}
