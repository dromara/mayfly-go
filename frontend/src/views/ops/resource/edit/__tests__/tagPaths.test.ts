import { describe, expect, it } from 'vitest';
import { toParentTagPaths } from '../tagPaths';

/**
 * 资源分组路径两形态转换：接口返回完整路径（末段是资源自身 `type|code`），
 * 表单/保存只认父标签路径。混用会让后端把资源节点再追加一次（历史 aliyun 重复路径事故）。
 */
describe('resource/edit tagPaths 父标签路径转换', () => {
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
