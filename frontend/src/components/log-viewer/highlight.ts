/**
 * 日志查看器搜索匹配与高亮（过滤与高亮共用同一归一化口径）
 */

/** 归一化文本：转小写并移除常见分隔符（_、-、空白），使 "syslog" 能匹配 "sys_log" */
export function normalizeLogText(text: string): string {
    return text.toLowerCase().replace(/[_\-\s]/g, '');
}

/** 转义正则特殊字符，防止用户输入导致 RegExp 构造崩溃 */
export function escapeRegex(str: string): string {
    return str.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

export function escapeHtml(text: string): string {
    return text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
}

/**
 * 搜索关键词高亮
 *
 * - 匹配在原始文本上进行：先转义 HTML 再匹配会把 `&amp;` 等实体拆断，原文字符再也匹配不到
 * - 与过滤同口径：忽略大小写与分隔符，关键词逐字符之间允许出现任意个分隔符
 *   （"syslog" 能高亮 "sys_log"、"dbtransfer" 能高亮 "db_transfer"）
 * - 输出前对每段原文转义，只注入受控的 <mark> 标签；避免按字符拆分转义后的正则串导致转义符被拆坏
 */
export function highlightLogText(text: string, keyword: string): string {
    const normalized = normalizeLogText(keyword);
    if (!normalized) {
        return escapeHtml(text);
    }
    const pattern = Array.from(normalized)
        .map((ch) => escapeRegex(ch))
        .join('[\\s_-]*');
    const regex = new RegExp(pattern, 'gi');
    let result = '';
    let lastIndex = 0;
    for (const match of text.matchAll(regex)) {
        const matched = match[0];
        const start = match.index ?? 0;
        if (!matched) continue;
        result += escapeHtml(text.slice(lastIndex, start));
        result += `<mark class="log-viewer__highlight">${escapeHtml(matched)}</mark>`;
        lastIndex = start + matched.length;
    }
    result += escapeHtml(text.slice(lastIndex));
    return result;
}
