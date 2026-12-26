import { describe, expect, it } from 'vitest';
import {
    allPrefixCodePaths,
    buildCodePath,
    matchTagTreeNode,
    parseCodePath,
    parseCodePathNodes,
    toAncestorTagPaths,
    toParentTagPaths,
} from '../codePath';

describe('tag codePath 协议解析与构造', () => {
    it('拆分标签路径与有序资源段', () => {
        expect(parseCodePath('a/b/1|m1/5|root/')).toEqual({
            tagPath: 'a/b/',
            resources: [
                { type: 1, code: 'm1' },
                { type: 5, code: 'root' },
            ],
        });
    });

    it('纯标签路径无资源段；畸形资源段跳过', () => {
        expect(parseCodePath('a/b/')).toEqual({ tagPath: 'a/b/', resources: [] });
        expect(parseCodePath('a/x|bad/2|db/')).toEqual({ tagPath: 'a/', resources: [{ type: 2, code: 'db' }] });
    });

    it('逐段输出节点与累积路径，供展示层逐个渲染', () => {
        expect(parseCodePathNodes('a/b/1|m1/5|root/')).toEqual([
            { type: -1, code: 'a', codePath: 'a/' },
            { type: -1, code: 'b', codePath: 'a/b/' },
            { type: 1, code: 'm1', codePath: 'a/b/1|m1/' },
            { type: 5, code: 'root', codePath: 'a/b/1|m1/5|root/' },
        ]);
        expect(parseCodePathNodes('a/x|bad/2|db/')).toEqual([
            { type: -1, code: 'a', codePath: 'a/' },
            { type: 2, code: 'db', codePath: 'a/2|db/' },
        ]);
        expect(parseCodePathNodes('')).toEqual([]);
        expect(parseCodePathNodes('/')).toEqual([]);
    });

    it('反向构造路径并过滤空 code', () => {
        expect(buildCodePath('a/b/', [{ type: 1, code: 'm1' }, { type: 5, code: 'root' }])).toBe('a/b/1|m1/5|root/');
        expect(buildCodePath('a/', [{ type: 2, code: '' }, { type: 2, code: 'db' }])).toBe('a/2|db/');
        expect(buildCodePath('', [{ type: 2, code: 'db' }])).toBe('');
    });

    it('枚举各层级前缀路径', () => {
        expect(allPrefixCodePaths('a/b/1|m1/')).toEqual(['a/', 'a/b/', 'a/b/1|m1/']);
        expect(allPrefixCodePaths('//a//b/')).toEqual(['a/', 'a/b/']);
        expect(allPrefixCodePaths('')).toEqual([]);
    });
});

/**
 * 资源分组路径两形态转换：接口返回完整路径（末段是资源自身 `type|code`），
 * 表单/保存只认父标签路径。混用会让后端把资源节点再追加一次（历史 aliyun 重复路径事故）。
 */
describe('resource 分组父标签路径转换', () => {
    it('剥离资源自身段，只留标签层级', () => {
        expect(toParentTagPaths(['default/1|UMaq3B2KHkKg/'])).toEqual(['default/']);
        expect(toParentTagPaths(['default/sub/2|abc123/'])).toEqual(['default/sub/']);
    });

    it('历史脏数据（资源段重复多段）也能收敛到标签段', () => {
        expect(toParentTagPaths(['default/1|UMaq3B2KHkKg/1|UMaq3B2KHkKg/'])).toEqual(['default/']);
    });

    it('多分组去重；纯资源段/空值丢弃', () => {
        expect(toParentTagPaths(['default/1|a/', 'test/1|a/', 'default/2|b/', '1|c/', '', null, 3])).toEqual([
            'default/',
            'test/',
        ]);
    });

    it('非数组入参安全返回空', () => {
        expect(toParentTagPaths(undefined)).toEqual([]);
        expect(toParentTagPaths('default/')).toEqual([]);
    });
});

/**
 * 分组下拉默认展开的祖先路径：选中深层标签时自动展开各级父标签，
 * 顶层标签无需额外展开；多个分组按首次出现序合并去重。
 */
describe('resource 分组下拉祖先展开路径', () => {
    it('顶层分组无祖先；选中子分组返回父路径', () => {
        expect(toAncestorTagPaths(['default/'])).toEqual([]);
        expect(toAncestorTagPaths(['test/test-child/'])).toEqual(['test/']);
        expect(toAncestorTagPaths(['test/test-child/222/'])).toEqual(['test/', 'test/test-child/']);
    });

    it('多分组合并去重且保持首次出现序；非法值安全', () => {
        expect(toAncestorTagPaths(['test/a/', 'test/b/', 'other/a/', 'test/a/'])).toEqual(['test/', 'other/']);
        expect(toAncestorTagPaths(undefined)).toEqual([]);
        expect(toAncestorTagPaths('test/a/')).toEqual([]);
        expect(toAncestorTagPaths(['', null, 3, 'test/a/'])).toEqual(['test/']);
    });
});

describe('tag 树节点关键字匹配', () => {
    it('空关键字全匹配；命中 codePath 或名称', () => {
        const node = { codePath: 'default/sub/', name: '子组' };
        expect(matchTagTreeNode('', node)).toBe(true);
        expect(matchTagTreeNode('def/', node)).toBe(true);
        expect(matchTagTreeNode('子', node)).toBe(true);
        expect(matchTagTreeNode('other', node)).toBe(false);
        expect(matchTagTreeNode(null, node)).toBe(true);
    });
});
