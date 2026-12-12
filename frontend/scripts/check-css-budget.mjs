import { readFileSync, readdirSync } from 'node:fs';
import { basename, join } from 'node:path';
import { gzipSync } from 'node:zlib';

/**
 * CSS bundle 预算：先量化再决定是否把 Element Plus 改成按需导入。
 * 当前主包包含 EP 全量 CSS，预算给未来增长留出明确边界；超限时优先拆路由样式，再评估按需接入。
 *
 * 同时把「产物零外部资源」作为构建门禁：平台大量部署在内网/离线环境，任何指向公网的
 * stylesheet / font / script 都会变成首屏白等到连接超时（入口 CSS 曾 @import Google Fonts 的 Geist，
 * 且该字体系零消费），源码层守卫看不到依赖被升级后注入的外链，只有产物层能兜住。
 */
const DIST = join(process.cwd(), 'dist');
// XML/SVG 命名空间声明不是网络请求，白名单只放这类常量主机。
const EXTERNAL_HOST_ALLOWED = /^(?:[\w.-]+\.)?w3\.org|purl\.org|schemas\.[\w.-]+$/i;

const LIMITS = {
    mainRaw: 600_000,
    mainGzip: 90_000,
    totalRaw: 1_200_000,
    totalGzip: 220_000,
};

function walk(dir) {
    return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
        const full = join(dir, entry.name);
        return entry.isDirectory() ? walk(full) : [full];
    });
}

const refHost = (ref) => (ref.replace(/^(?:https?:)?\/\//i, '').split(/[/?#]/)[0] || '').toLowerCase();

/** 取出会被浏览器发起网络请求的外部引用：样式内的 url()/@import，HTML 里的 link/script */
function externalRefs(content, isHtml) {
    const refs = [];
    for (const match of content.matchAll(/url\(\s*["']?([^"')]+)/gi)) refs.push(match[1]);
    for (const match of content.matchAll(/@import\s+(?:url\(\s*)?["']([^"']+)["']/gi)) refs.push(match[1]);
    if (isHtml) {
        for (const match of content.matchAll(/<(?:link|script)\b[^>]*?\b(?:href|src)=["']([^"']+)["']/gi)) refs.push(match[1]);
    }
    return [...new Set(refs)].filter(
        (ref) => /^(?:https?:)?\/\//i.test(ref) && !EXTERNAL_HOST_ALLOWED.test(refHost(ref))
    );
}

if (!readdirSync(DIST, { withFileTypes: true }).some((entry) => entry.name === 'assets')) {
    console.error('未找到 dist/assets，请先执行 pnpm build。');
    process.exit(1);
}

const cssFiles = walk(DIST)
    .filter((file) => file.endsWith('.css'))
    .map((file) => {
        const content = readFileSync(file);
        return { file, raw: content.length, gzip: gzipSync(content).length };
    })
    .sort((a, b) => b.raw - a.raw);

// 入口 CSS 必须从 HTML 解析，不能把「最大的异步分片」误认成首屏主包。
const html = readFileSync(join(DIST, 'index.html'), 'utf8');
const layerAnchorIndex = html.search(/@layer\s+theme\s*,\s*base\s*,\s*components\s*,\s*utilities\s*;/);
const firstStylesheetIndex = html.search(/<link\b[^>]*rel=["']stylesheet["']/i);
if (layerAnchorIndex < 0 || firstStylesheetIndex < 0 || layerAnchorIndex > firstStylesheetIndex) {
    console.error('dist/index.html 的全局 layer 锚点缺失或晚于首个 stylesheet。');
    process.exit(1);
}
const entryHrefs = [...html.matchAll(/<link\b[^>]*>/gi)]
    .map((match) => match[0])
    .filter((tag) => /\brel=["']stylesheet["']/i.test(tag))
    .map((tag) => tag.match(/\bhref=["']([^"']+)["']/i)?.[1])
    .filter((href) => href && !/^(?:https?:)?\/\//i.test(href));
const entryFiles = [...new Set(entryHrefs)].map((href) => join(DIST, href.replace(/^\.?\//, '')));
if (!entryFiles.length) {
    console.error('dist/index.html 未引用入口 CSS，请检查构建产物。');
    process.exit(1);
}
const entryCss = entryFiles.map((file) => {
    const content = readFileSync(file);
    return { file, raw: content.length, gzip: gzipSync(content).length };
});
const main = entryCss.reduce(
    (acc, file) => ({ raw: acc.raw + file.raw, gzip: acc.gzip + file.gzip }),
    { raw: 0, gzip: 0 }
);
const total = cssFiles.reduce(
    (acc, file) => ({ raw: acc.raw + file.raw, gzip: acc.gzip + file.gzip }),
    { raw: 0, gzip: 0 }
);

const epPath = join(process.cwd(), 'node_modules/element-plus/dist/index.css');
const ep = readFileSync(epPath);

const rows = [
    ['入口 CSS', entryFiles.map((file) => basename(file)).join(', '), main.raw, main.gzip, LIMITS.mainRaw, LIMITS.mainGzip],
    ['全部 CSS', `${cssFiles.length} 个文件`, total.raw, total.gzip, LIMITS.totalRaw, LIMITS.totalGzip],
];

console.table(
    rows.map(([label, file, raw, gzip, rawLimit, gzipLimit]) => ({
        项目: label,
        文件: file,
        'raw bytes': raw,
        'gzip bytes': gzip,
        'raw 上限': rawLimit,
        'gzip 上限': gzipLimit,
    }))
);
console.log(`Element Plus 全量 CSS：raw ${ep.length} bytes，gzip ${gzipSync(ep).length} bytes。`);

const failures = [];
if (main.raw > LIMITS.mainRaw) failures.push(`入口 CSS raw 超限 ${main.raw - LIMITS.mainRaw} bytes`);
if (main.gzip > LIMITS.mainGzip) failures.push(`入口 CSS gzip 超限 ${main.gzip - LIMITS.mainGzip} bytes`);
if (total.raw > LIMITS.totalRaw) failures.push(`全部 CSS raw 超限 ${total.raw - LIMITS.totalRaw} bytes`);
if (total.gzip > LIMITS.totalGzip) failures.push(`全部 CSS gzip 超限 ${total.gzip - LIMITS.totalGzip} bytes`);

const externalHits = walk(DIST).flatMap((file) => {
    const isHtml = file.endsWith('.html');
    if (!isHtml && !file.endsWith('.css') && !file.endsWith('.js')) return [];
    const refs = externalRefs(readFileSync(file, 'utf8'), isHtml);
    return refs.length ? [`${file.slice(DIST.length + 1)} -> ${refs.join(', ')}`] : [];
});
if (externalHits.length) {
    failures.push(`产物引用外部资源，内网/离线部署会白等超时：\n  - ${externalHits.join('\n  - ')}`);
}

if (failures.length) {
    console.error(`CSS budget 未通过：\n- ${failures.join('\n- ')}`);
    process.exit(1);
}
console.log('CSS budget 通过。');
