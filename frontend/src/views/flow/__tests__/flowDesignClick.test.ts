/**
 * 流程设计画布的节点/连线属性入口是单击，不是双击。
 *
 * 历史：initEvent 只监听 node:dbclick / edge:dbclick，用户在画布上单击节点毫无反应，
 * 属性入口没有可发现性。这里按源码接线守住「单击打开 + 位移防拖拽误触」
 */
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';

describe('流程设计画布属性入口', () => {
    const source = readFileSync(join(import.meta.dirname, '../components/flowdesign/FlowDesign.vue'), 'utf-8');

    it('单击节点和连线即打开属性抽屉', () => {
        expect(source).toMatch(/eventCenter\.on\('node:click'/);
        expect(source).toMatch(/eventCenter\.on\('edge:click'/);
        expect(source).not.toMatch(/eventCenter\.on\('node:dbclick'/);
        expect(source).not.toMatch(/eventCenter\.on\('edge:dbclick'/);
    });

    it('快速拖动（短于 300ms 仍会补发 click）不得误开抽屉', () => {
        expect(source).toMatch(/addEventListener\('pointerdown'/);
        expect(source).toMatch(/Math\.hypot\(args\.e\.clientX - start\.x, args\.e\.clientY - start\.y\) > 4/);
    });

    it('点画布空白关闭属性抽屉', () => {
        expect(source).toMatch(/eventCenter\.on\('blank:click'/);
    });
});

// 单击即开属性后，若抽屉仍带模态遮罩，每次选中节点都会把画布锁住；
// 非模态 + 可穿透才能让抽屉打开时继续点选其他节点/操作画布
describe('节点属性抽屉不抢画布操作', () => {
    const drawer = readFileSync(join(import.meta.dirname, '../components/flowdesign/node/PropSettingDrawer.vue'), 'utf-8');

    it('抽屉非模态且外层可点击穿透', () => {
        expect(drawer).toMatch(/:modal="false"/);
        expect(drawer).toMatch(/modal-penetrable/);
    });
});
