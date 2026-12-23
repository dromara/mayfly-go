import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * mongo 实例级入口的接线守卫。
 *
 * 背景：`MongoDbs.vue`（库/集合管理）与 `MongoRunCommand.vue`（命令控制台）原本只被已下线的
 * MongoList.vue 引用，统一资源建模后两个面板失去入口（后端接口与降级提示都还在）。这里钉住
 * 「面板有入口、且树命令与列表行内共用同一工厂」，防止再次漂成孤儿组件。
 */
const SRC = readFileSync(join(import.meta.dirname, '../resource/index.ts'), 'utf-8');

describe('mongo 实例级入口接线', () => {
    it('库/集合管理与命令控制台都注册成树命令并挂实例节点', () => {
        expect(SRC).toMatch(/id: 'mongo\.db\.list'/);
        expect(SRC).toMatch(/id: 'mongo\.command\.console'/);
        expect(SRC).toMatch(/registerMenu\(\{ command: 'mongo\.db\.list', kinds: \[MongoKind\]/);
        expect(SRC).toMatch(/registerMenu\(\{ command: 'mongo\.command\.console', kinds: \[MongoKind\]/);
    });

    it('列表行内也给出同一对入口（不能只靠右键手势发现）', () => {
        expect(SRC).toMatch(/key: 'mongoDbs'[\s\S]{0,160}openMongoDbsPanel\(row\.code, row\.name\)/);
        expect(SRC).toMatch(/key: 'mongoCommand'[\s\S]{0,160}openMongoCommandPanel\(row\.code\)/);
    });

    it('两个面板经统一浮层通道打开，且是懒加载（不进首屏依赖图）', () => {
        expect(SRC).toMatch(/const MongoDbsPanel = defineAsyncComponent\(\(\) => import\('\.\.\/MongoDbs\.vue'\)\)/);
        expect(SRC).toMatch(/const MongoRunCommandPanel = defineAsyncComponent\(\(\) => import\('\.\.\/MongoRunCommand\.vue'\)\)/);
        expect(SRC).toMatch(/showResourceOpOverlay\(`mongo_dbs_\$\{code\}`/);
        expect(SRC).toMatch(/showResourceOpOverlay\(`mongo_cmd_\$\{code\}`/);
        // 入口必须走公共 barrel，不留深路径分叉（含斜杠的路径用 toContain，写成正则字面量会被斜杠截断）
        expect(SRC).not.toContain("from '@/views/ops/resource/resourceOp'");
    });

    // 真机抓过的失效形态：overlay 通道是「以可见态直接挂载」，visible 不经历 false→true，
    // 不带 immediate 的 watch 永不触发，弹窗打开就是一片空（@open 同理不派发）
    it('两个面板的取数必须能在「挂载即可见」下触发', () => {
        for (const file of ['../MongoDbs.vue', '../MongoRunCommand.vue']) {
            const src = readFileSync(join(import.meta.dirname, file), 'utf-8');
            const at = src.indexOf('watch(\n    visible,');
            expect(at, `${file} 没扫到 visible watch，判据已失效`).toBeGreaterThan(-1);
            expect(src.slice(at, at + 900), `${file} 的 visible watch 缺 immediate，浮层入口首次打开不取数`).toMatch(/immediate:\s*true/);
        }
    });
});
