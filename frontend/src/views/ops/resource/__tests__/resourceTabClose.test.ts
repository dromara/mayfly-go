import { describe, expect, it } from 'vitest';
import fs from 'node:fs';
import path from 'node:path';

/**
 * 关闭/刷新工作区时的否决接线（源码扫描守卫）
 *
 * 未保存 SQL 的确认逻辑在 DbDataOp 内部，而真正销毁编辑器的是外层资源页签的关闭/刷新：
 * 宿主若不等组件表态就清理注册表，脏标记与确认就形同虚设。这条链路跨 3 个文件、且只有跑到
 * 「关掉带未保存 SQL 的外层页签」时才可见，行为用例覆盖不到，故用源码接线断言兜住。
 *
 * 每条都配了出现次数断言：文本扫描一旦因重构失配，宁可当场报红，也不要静默空跑报绿。
 */

const SRC_ROOT = path.resolve(import.meta.dirname, '../../../..');

const read = (rel: string) =>
    fs
        .readFileSync(path.join(SRC_ROOT, rel), 'utf-8')
        // 先剥注释：解释「为什么删掉某条件」的注释里常会原样引用该条件，不剥就会误报
        .replace(/\/\*[\s\S]*?\*\//g, '')
        .replace(/(^|[^:])\/\/.*$/gm, '$1');

// 页签管理已抽到 useResourceOpTabs：源码守卫按「宿主 + composable」整体扫描
const host = `${read('views/ops/resource/op/ResourceOp.vue')}\n${read('views/ops/resource/op/useResourceOpTabs.ts')}`;
// 页签批量关闭的确认/收拢逻辑已抽到 composables/tabCloseBatch.ts：守卫按「组件 + 编排模块」整体扫描
const dbOp = `${read('views/ops/db/resource/DbDataOp.vue')}\n${read('views/ops/db/resource/composables/tabCloseBatch.ts')}`;
const contract = read('views/ops/resource/op/resourceOp.ts');

describe('资源页签关闭/刷新的否决接线', () => {
    it('契约上 onClose/onRefresh 必须能把否决传回宿主', () => {
        expect(contract).toContain('onClose?: () => boolean | void | Promise<boolean | void>;');
        expect(contract).toContain('onRefresh?: () => boolean | void | Promise<boolean | void>;');
    });

    it('宿主等组件表态后才清理注册表，被否决则保留该页签', () => {
        expect(host, 'closeTab 未等待 onClose 结果').toContain('if ((await getComponentInstance(tabKey)?.onClose?.()) === false) {');
        // 批量路径不得整体清空注册表：那会把被否决的页签也一并抹掉
        expect(host, 'closeAllTabs 仍在整体 clear 注册表').not.toContain('allResourceOpTabs.clear()');
        expect(host.match(/await closeTabs\(/g) ?? [], '四个批量关闭入口都应经 closeTabs 走否决').toHaveLength(4);
    });

    it('db 工作区把关闭与刷新都接到未保存确认上', () => {
        expect(dbOp, 'DbDataOp 未暴露 onClose，外层关闭会静默丢 SQL').toMatch(/defineExpose\(\{\s*onRefresh,\s*onClose,/);
        expect(dbOp.match(/dirtyCountOf\(\[\.\.\.tabs\.keys\(\)\]\)/g) ?? [], 'onRefresh 与 onClose 都应按全量口径确认').toHaveLength(2);
        expect(dbOp, '刷新仍无条件清空页签').not.toMatch(/const onRefresh = \(\) => \{\s*clearTabs\(\);/);
    });

    it('确认计数取本批 key，不取全工作区', () => {
        expect(dbOp, 'closeTabKeys 应按本批 key 计数').toContain('const dirtyCount = deps.dirtyCountOf(keys);');
        expect(dbOp, '残留按全量 tabs 计数的旧写法').not.toContain('keys.filter((key) => tabs.get(key)?.dirty)');
    });
});
