/**
 * 表格密度与边框的统一性守卫。
 *
 * 用户口径：顶层列表页要长一样。全局 data-table 的默认形态是「默认字号 + 无纵向边框」
 * （表头底边 + 行分隔线），而 `size="small"` 会把整表字号降到 12px、`border` 会加一层纵向
 * 分隔线——两者都只在「高密度子面」（运行日志网格、抽屉/弹窗内嵌表、概览卡片内嵌表）成立。
 *
 * 因此这里不是禁止这两个属性，而是把例外钉成一份可枚举的清单：新页面想要紧凑形态时必须
 * 先在这里说明它属于哪一类子面，否则就会重演「某个列表页自己小一号、还带边框」。
 */
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';

const SRC = join(process.cwd(), 'src');

function vueFiles(dir: string): string[] {
    return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
        const full = join(dir, entry.name);
        if (entry.isDirectory()) return vueFiles(full);
        return entry.name.endsWith('.vue') ? [full] : [];
    });
}

/** 允许传 border / size 的子面形态：文件 → 它属于哪一类例外 */
const DENSE_EXCEPTIONS: Record<string, string> = {
    'views/ops/alert/overview/AlertOverview.vue': '概览卡片内嵌的事件表',
    'views/ops/machine/ProbeManage.vue': '机器详情内的探测记录表',
    'views/ops/machine/ExecTaskCenter.vue': '机器详情内的执行记录表',
    'views/ops/machine/ServiceManage.vue': '机器详情内的服务列表',
    'views/ops/machine/ProcessList.vue': '资源详情抽屉内的进程表',
    'views/ops/db/transfer/DbTransferLog.vue': '传输运行日志（行多列密的日志网格）',
    'views/ops/db/sync/SyncTaskLog.vue': '同步运行日志（同上）',
    'views/ops/milvus/components/PrivilegeGroups.vue': '抽屉内嵌的权限组表',
    'views/ops/component/ResourceAuthCertTableEdit.vue': '资源编辑抽屉内嵌的授权凭证编辑表',
    'views/ops/resource/edit/ResourceChangeTab.vue': '资源编辑抽屉内的变更记录表',
    'views/ops/resource/edit/ResourceConnTestResult.vue': '连接测试结果弹窗内的诊断项表',
};

const dataTableTag = /<data-table\b[^>]*>/gis;

/** 一个文件里所有 data-table 开标签的越界属性（border 为真值、size="small"） */
function denseProps(source: string): string[] {
    const found: string[] = [];
    for (const match of source.matchAll(dataTableTag)) {
        // 按空白拆属性名（先去标签定界符，否则末尾那个属性会带着 `>` 匹不上）：
        // 只看这两个开关，带空格的其它属性值拆碎了也不影响
        const attrs = match[0].replace(/^<data-table/gi, '').replace(/[/>]+$/, '').split(/\s+/).filter(Boolean);
        // :border="false" 只是显式写默认值，不算例外；裸 border 与 :border="true" 才是开了边框
        if (attrs.some((attr) => attr === 'border' || /^:?border(="true")?$/.test(attr))) {
            found.push('border');
        }
        if (attrs.some((attr) => /^:?size="small"$/.test(attr))) {
            found.push('size="small"');
        }
    }
    return found;
}

describe('列表页表格密度', () => {
    it('能解析到 data-table 用法（解析失效时守卫必须变红，而不是安静通过）', () => {
        const total = vueFiles(join(SRC, 'views')).reduce((count, file) => count + [...denseTagsOf(readFileSync(file, 'utf8'))].length, 0);
        expect(total, '一个 data-table 都没扫到，判据已失效').toBeGreaterThan(40);
    });

    it('越界使用 border/size 的页面恰好是登记的例外集', () => {
        const violations: string[] = [];
        for (const file of vueFiles(join(SRC, 'views'))) {
            const props = denseProps(readFileSync(file, 'utf8'));
            if (!props.length) continue;
            const relative = file.slice(SRC.length + 1).split(/[\\/]/).join('/');
            if (!(relative in DENSE_EXCEPTIONS)) {
                violations.push(`${relative}: ${props.join(', ')}`);
            }
        }
        expect(violations, `这些页面用了与列表页默认形态不同的密度/边框: ${violations.join(' | ')}`).toEqual([]);
    });

    // 顶层授权策略页必须留在默认形态：它就是本轮被投诉的那一页，回归一次就会被再投诉一次
    it('授权策略列表页既不传 size 也不传 border', () => {
        const source = readFileSync(join(SRC, 'views/ops/tag/access-policy/AccessPolicyList.vue'), 'utf8');
        expect(denseProps(source)).toEqual([]);
        // 工具条按钮同口径：带 size="small" 的按钮会比表头文字还小
        expect(source).not.toMatch(/<el-button[^>]*\ssize="small"/);
    });

    // 例外清单也不能变成僵尸登记：页面改回默认形态后要把它摘掉，否则例外会只增不减
    it('每个登记的例外仍然越界使用（防止例外清单只增不减）', () => {
        for (const [relative, reason] of Object.entries(DENSE_EXCEPTIONS)) {
            expect(denseProps(readFileSync(join(SRC, relative), 'utf8')).length, `${relative} 已不再使用紧凑形态，应从例外清单移除（登记理由: ${reason}）`).toBeGreaterThan(0);
        }
    });

    it('data-table 的默认形态就是无纵向边框', () => {
        const component = readFileSync(join(SRC, 'components/data-table/DataTable.vue'), 'utf8');
        expect(component).toMatch(/border:\s*false/);
    });
});

function denseTagsOf(source: string) {
    return source.match(dataTableTag) ?? [];
}
