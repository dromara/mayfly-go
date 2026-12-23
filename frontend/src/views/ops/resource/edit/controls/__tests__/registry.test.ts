import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { getResourceControl, getSimpleControl } from '../index';

describe('resource 控件注册表（平台级共享白名单）', () => {
    // 未注册控件名在开发期会告警一次（防「后端下发、前端没实现」静默回落），用例里静音以免刷屏
    let warnSpy: ReturnType<typeof vi.spyOn>;

    beforeEach(() => {
        warnSpy = vi.spyOn(console, 'warn').mockImplementation(() => {});
    });

    afterEach(() => {
        warnSpy.mockRestore();
    });

    it('平台级控件可直接解析（顶层与嵌套子字段同一入口）', () => {
        for (const name of ['password', 'tlsMaterial', 'machineSelector']) {
            const hit = getSimpleControl(name);
            expect(hit, `平台控件 ${name} 必须可解析`).toBeTruthy();
            expect(getResourceControl(name)).toBe(hit);
        }
    });

    it('嵌套控件 object / array 解析为同一个 NestedControl', () => {
        expect(getResourceControl('object')).toBeTruthy();
        expect(getResourceControl('object')).toBe(getResourceControl('array'));
    });

    // 模块级控件注册通道（WithControls / registerResourceControl）生产零消费者已收口：
    // 白名单外的控件名一律解析不到，调用方回落默认控件（后端注册期也会 panic 拦住）
    it('白名单外的控件名解析不到（不再有模块级注册通道）', () => {
        expect(getSimpleControl('kubeconfig')).toBeUndefined();
        expect(getResourceControl('kubeconfig')).toBeUndefined();
    });

    it('未注册与空控件名返回 undefined（调用方回落默认控件）', () => {
        expect(getResourceControl('never-registered')).toBeUndefined();
        expect(getResourceControl('')).toBeUndefined();
        expect(getResourceControl()).toBeUndefined();
        expect(getSimpleControl()).toBeUndefined();
    });
});
