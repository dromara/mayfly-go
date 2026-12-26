import { describe, it, expect, vi } from 'vitest';
import { registerContributor } from '../tree/registry';
import type { LocateAccess, LocateChild, TreeNode } from '../tree/types';
import { parseCodePath } from '@/views/ops/tag/codePath';
import { resolveCodePathLocate, resolveLocateIdentity } from '../op/locateResource';

/**
 * codePath 定位解析单测（纯函数 + 依赖注入，无需挂载树/组件）：
 * 覆盖标签路径解析、单级资源、嵌套 tag + 凭证下钻、跨级跳过（数据库账号段）、以及 pending/missing 三态判定。
 * 用独立 kind 注册带 locateCode 的假贡献者，验证「解析只依赖 locateCode 契约、不依赖 key 规则」这一开闭原则要点。
 */

const KIND_MACHINE = 'ut-machine';
const KIND_MACHINE_CERT = 'ut-machine-cert';
const KIND_DB_INST = 'ut-db-inst';
const KIND_DB = 'ut-db';

// 各资源以 locateCode 声明自身对应的 codePath 资源段 code（key 规则故意各异，定位不应关心）
registerContributor({ kind: KIND_MACHINE, locateCode: (n) => n.params.code as string });
registerContributor({ kind: KIND_MACHINE_CERT, locateCode: (n) => (n.params.cert as { name: string }).name });
registerContributor({ kind: KIND_DB_INST, locateCode: (n) => n.params.code as string });
registerContributor({ kind: KIND_DB, locateCode: (n) => n.params.dbCode as string });

const node = (
    key: string,
    kind: string,
    params: Record<string, unknown> = {},
    children?: TreeNode[],
    path: LocateChild[] = []
): TreeNode => ({
    key,
    kind,
    label: key,
    path,
    params,
    hasChildren: !!children?.length,
    loaded: !!children,
    children,
});

/**
 * 假树访问器：递归铺平所有子孙节点（对齐真实水合层的扁平 nodeIndex）；
 * expandNode 按 pending 表补挂子级并置 loaded，用来模拟「标签子级是懒加载的」这条真实链路。
 */
function makeAccess(nodes: TreeNode[], rootLoaded: boolean, pending: Record<string, TreeNode[]> = {}): LocateAccess {
    const map = new Map<string, TreeNode>();
    const walk = (list: TreeNode[]) => {
        for (const n of list) {
            map.set(n.key, n);
            if (n.children) walk(n.children);
        }
    };
    walk(nodes);
    return {
        getNode: (k) => map.get(k),
        expandNode: async (k) => {
            const n = map.get(k);
            if (!n) return;
            if (pending[k]) {
                n.children = pending[k];
                // 与真实水合层一致：补挂的子级要登记进扁平索引，否则 getNode 查不到新节点
                walk(pending[k]);
            }
            n.loaded = true;
        },
        rootLoaded,
    };
}

describe('parseCodePath', () => {
    it('拆分标签路径与有序资源段', () => {
        const { tagPath, resources } = parseCodePath('a/b/1|m1/5|root/');
        expect(tagPath).toBe('a/b/');
        expect(resources).toEqual([
            { type: 1, code: 'm1' },
            { type: 5, code: 'root' },
        ]);
    });

    it('纯标签路径无资源段', () => {
        const { tagPath, resources } = parseCodePath('a/b/');
        expect(tagPath).toBe('a/b/');
        expect(resources).toEqual([]);
    });
});

describe('resolveCodePathLocate', () => {
    it('单级资源：解析到标签下的实例节点（无类型分组中间层）', async () => {
        const tag = node('t1/', 'tag', { resourceTypes: [1] }, [node('mc1', KIND_MACHINE, { code: 'mc1' })]);
        const access = makeAccess([tag], true);
        expect(await resolveCodePathLocate('t1/1|mc1/', access)).toEqual({ status: 'resolved', key: 'mc1' });
    });

    it('标签子级是懒加载的：未展开时先展开标签再匹配', async () => {
        // 资源行是懒加载的：这一步走 loadedChildren 的「未 loaded 就 expandNode」分支，
        // 不先展开标签就拿不到资源子级
        const tag = node('t1/', 'tag', { resourceTypes: [1] });
        const access = makeAccess([tag], true, { 't1/': [node('mc1', KIND_MACHINE, { code: 'mc1' })] });
        expect(await resolveCodePathLocate('t1/1|mc1/', access)).toEqual({ status: 'resolved', key: 'mc1' });
    });

    it('嵌套 tag + 凭证：逐层下钻到机器授权凭证节点', async () => {
        const cert = node('m1.root', KIND_MACHINE_CERT, { cert: { name: 'root' } });
        const machine = node('m1', KIND_MACHINE, { code: 'm1' }, [cert]);
        const tag = node('a/b/', 'tag', { resourceTypes: [1] }, [machine]);
        const access = makeAccess([tag], true);
        expect(await resolveCodePathLocate('a/b/1|m1/5|root/', access)).toEqual({ status: 'resolved', key: 'm1.root' });
    });

    it('跨级跳过：数据库 codePath 含账号段(5|)但树为 实例-库名，仍解析到库名节点', async () => {
        const db = node('inst1.db1', KIND_DB, { dbCode: 'db1' });
        const inst = node('inst1', KIND_DB_INST, { code: 'inst1' }, [db]);
        const tag = node('d/', 'tag', { resourceTypes: [2] }, [inst]);
        const access = makeAccess([tag], true);
        expect(await resolveCodePathLocate('d/2|inst1/5|acc1/22|db1/', access)).toEqual({ status: 'resolved', key: 'inst1.db1' });
    });

    it('纯标签路径：标签节点 key 即其 codePath', async () => {
        const access = makeAccess([node('a/b/', 'tag')], true);
        expect(await resolveCodePathLocate('a/b/', access)).toEqual({ status: 'resolved', key: 'a/b/' });
    });

    it('标签缺失且根已加载 -> missing（无权限/已删除，放弃挂起）', async () => {
        const access = makeAccess([], true);
        expect(await resolveCodePathLocate('x/1|mc9/', access)).toEqual({ status: 'missing' });
    });

    it('标签缺失但根未加载 -> pending（待水合后重试）', async () => {
        const access = makeAccess([], false);
        expect(await resolveCodePathLocate('x/1|mc9/', access)).toEqual({ status: 'pending' });
    });

    it('标签命中但首段资源 code 无人匹配 -> missing（资源已删除）', async () => {
        const tag = node('t1/', 'tag', { resourceTypes: [1] }, [node('other', KIND_MACHINE, { code: 'other' })]);
        const access = makeAccess([tag], true);
        expect(await resolveCodePathLocate('t1/1|mc1/', access)).toEqual({ status: 'missing' });
    });
});

describe('resolveLocateIdentity（path 末段精确匹配）', () => {
    const KIND_MACHINE_DB = 'ut-machine-db';
    const buildTree = () => {
        const db0 = node('m1.db0', KIND_MACHINE_DB, { db: 0 }, undefined, [
            { kind: KIND_MACHINE, code: 'm1' },
            { kind: KIND_MACHINE_DB, code: '0' },
        ]);
        const m1 = node('m1', KIND_MACHINE, { code: 'm1' }, [db0], [{ kind: KIND_MACHINE, code: 'm1' }]);
        const tag = node('t1/', 'tag', { resourceTypes: [1] }, [m1]);
        return { tag, access: makeAccess([tag], true) };
    };

    it('按节点 path 末段 {kind, code} 命中子层（不依赖 locateCode）', async () => {
        const { access } = buildTree();
        const outcome = await resolveLocateIdentity(
            {
                codePath: 't1/1|m1/',
                path: [{ kind: KIND_MACHINE_DB, code: '0' }],
            },
            access
        );
        expect(outcome).toEqual({ status: 'resolved', key: 'm1.db0' });
    });

    it('kind 不匹配即便 code 相同也判 missing（防止跨层同码误命中）', async () => {
        const { access } = buildTree();
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
        const outcome = await resolveLocateIdentity(
            {
                codePath: 't1/1|m1/',
                path: [{ kind: 'ut-other-kind', code: '0' }],
            },
            access
        );
        expect(outcome).toEqual({ status: 'missing' });
        warn.mockRestore();
    });
});
