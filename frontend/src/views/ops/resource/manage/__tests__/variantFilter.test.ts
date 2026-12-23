import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * 子类型筛选条（数据库引擎等）的选项契约。
 *
 * 起因（真机抓到）：数据库子类型筛选下拉的选项没有图标，而地址列/编辑表单都有——
 * 筛选条在页面里手拼 `{ label, value }` 绕开了同源选项生成器。这里把「选项经
 * variantFilterOptions 生成」「各展示点按资源类型解析图标」钉死。
 */
const SRC = join(process.cwd(), 'src');
const read = (rel: string) => readFileSync(join(SRC, rel), 'utf-8');
// 列/搜索项声明已抽到 composable：源码守卫按「页面 + composable」整体扫描
const list = `${read('views/ops/resource/manage/ResourceListPage.vue')}\n${read('views/ops/resource/manage/useResourceListColumns.ts')}`;
const detail = read('views/ops/resource/manage/ResourceDetailDrawer.vue');
const dbEntry = read('views/ops/db/resource/index.ts');

describe('子类型筛选项与图标取源', () => {
    it('子类型选项经 variantFilterOptions 生成（带同源图标），不在页面内手拼丢图标', () => {
        expect(list).toMatch(/variantFilterOptions\((?:deps\.)?desc\.value\)/);
        expect(list).not.toMatch(/variants\.map\(\(v\) => \(\{ label: v\.label, value: v\.value \}\)\)/);
        // SearchFormItem 靠选项上的 icon 字段渲染下拉项图标
        expect(list).toMatch(/SearchItem\.select\('variant'[\s\S]*?\.withOptions\(variants\)/);
    });

    // 按「资源类型 + 值」解析：别的类型同名子类型值不会串用这里的图标
    it('列表地址列、详情子类型行、db 模块注册均按资源类型解析图标', () => {
        expect(list).toMatch(/variantIconOf\(row\.type, row\.variant\)/);
        expect(detail).toMatch(/variantIconOf\(row\.type, row\.variant\)/);
        expect(dbEntry).toMatch(/registerVariantIconResolver\(ResourceTypeEnum\.Db\.value,/);
    });
});
