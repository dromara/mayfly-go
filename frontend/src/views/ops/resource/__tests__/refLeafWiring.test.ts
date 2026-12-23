import { describe, expect, it } from 'vitest';

/**
 * 引用叶子接线契约：AI `@` 引用面板不再硬编码「机器 + 数据库」，
 * 而是由模块登记的引用叶子决定加载哪些资源类型、选中后如何摊平成引用载荷。
 * 这里锁住现有两类叶子的登记与载荷口径，新增资源类型按同样方式登记即可。
 */
describe('资源模块引用叶子接线', () => {
    it('机器凭证与物理库叶子已由模块登记，面板据此加载根类型', async () => {
        const { ensureAllResourceModules } = await import('../resource');
        await ensureAllResourceModules();
        const { getRefLeaf, refLeafRootTypes } = await import('../refLeaves');

        expect(getRefLeaf('machine-auth-cert')).toBeDefined();
        expect(getRefLeaf('db')).toBeDefined();
        // 升序即后端类型登记序：机器(1) 在数据库(2) 之前，与历史面板顺序一致
        expect(refLeafRootTypes()).toEqual([1, 2]);
    });

    it('db 叶子把物理库节点叶子化，并携带库名与账号定位信息', async () => {
        const { ensureAllResourceModules } = await import('../resource');
        await ensureAllResourceModules();
        const { getRefLeaf } = await import('../refLeaves');

        const def = getRefLeaf('db')!;
        expect(def.transformNode?.({ key: 'k', kind: 'db', label: 'l', hasChildren: true }).hasChildren).toBe(false);
        expect(def.build({ name: 'inst', db: 'mydb', dbCode: 'dbcode', authCertName: 'ac1', username: 'u1' })).toEqual({
            resourceType: 'db',
            label: 'inst/mydb',
            description: 'dbcode',
            extra: { code: 'dbcode', db: 'mydb', authCertName: 'ac1', username: 'u1' },
        });
    });

    it('machine 凭证叶子的端点取统一资源模型的 host/port', async () => {
        const { ensureAllResourceModules } = await import('../resource');
        await ensureAllResourceModules();
        const { getRefLeaf } = await import('../refLeaves');

        const payload = getRefLeaf('machine-auth-cert')!.build({
            name: 'm1',
            host: '10.0.0.1',
            port: 22,
            code: 'c1',
            selectAuthCert: { name: 'ac1', username: 'root' },
        });

        expect(payload.description).toBe('root@10.0.0.1:22');
        expect(payload.extra).toEqual({ code: 'c1', ip: '10.0.0.1', port: '22', authCertName: 'ac1', username: 'root' });
    });
});
