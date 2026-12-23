import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';

/**
 * 资源变更后的列表/标签树联动回归：
 * 1. 资源列表保存/删除后 emit('changed')，宿主标签树必须监听并重拉数量角标（曾漏监听导致角标一直显示旧值）；
 * 2. 属性定义变更使类型元数据缓存失效后，列表页在页签缓存再次激活时需重新拉取（onActivated），
 *    否则自定义属性列/筛选项要等整页刷新才出现。
 */
const root = join(process.cwd(), 'src');
const read = (p: string) => readFileSync(join(root, p), 'utf-8');

describe('资源列表与标签树联动', () => {
    it('TagTreeList 监听列表 changed 并刷新树计数且保持选中', () => {
        const src = read('views/ops/tag/TagTreeList.vue');
        expect(src).toMatch(/<ResourceListPage[^>]*@changed="onResourcesChanged"/);
        const fn = src.match(/const onResourcesChanged = async \(\) => \{([\s\S]*?)\n\};/);
        expect(fn, '应定义 onResourcesChanged').not.toBeNull();
        expect(fn![1]).toMatch(/await search\(\)/);
        expect(fn![1]).toMatch(/setCurrentKey\(currentId\)/);
    });

    it('ResourceListPage 在 keep-alive 激活时刷新已失效的类型元数据', () => {
        const src = read('views/ops/resource/manage/ResourceListPage.vue');
        expect(src).toMatch(/import \{[^}]*onActivated[^}]*\} from 'vue'/);
        const hook = src.match(/onActivated\(async \(\) => \{([\s\S]*?)\n\}\);/);
        expect(hook, '应注册 onActivated').not.toBeNull();
        expect(hook![1]).toMatch(/await load\(\)/);
    });

    // 类型计数缓存改由 treeEvents.resource:changed 自动失效，不再靠列表页 reload(true) 手动强刷
    it('资源变更后发布 resource:changed 事件，列表页 reload 不再强制重取类型计数', () => {
        // 启停/删除/批量删除编排已抽到 useResourceListCrud：按页面 + composable 整体扫描
        const src =
            read('views/ops/resource/manage/ResourceListPage.vue') + '\n' + read('views/ops/resource/manage/useResourceListCrud.ts');
        expect(src).not.toMatch(/loadTypeCounts\(true\)/);
        // 启停 / 单条删除 / 批量删除三处变更都要发布事件
        expect(src.match(/treeEvents\.emit\('resource:changed'/g)?.length ?? 0).toBeGreaterThanOrEqual(3);
        const drawer = read('views/ops/resource/edit/ResourceEditDrawer.vue');
        expect(drawer).toMatch(/treeEvents\.emit\('resource:changed'/);
        // 订阅方收口在 model/typeCounts（列表切换条与树类型筛选共用同一份缓存失效）
        const counts = read('views/ops/resource/model/typeCounts.ts');
        expect(counts).toMatch(/treeEvents\.on\('resource:changed'/);
    });
});
