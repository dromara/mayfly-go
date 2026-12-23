import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import {
    buildTerminalSocketUrl,
    DefaultTerminalCharset,
    resolveTerminalDownloadPath,
    shouldActivateTerminalConnection,
    shouldSendInitialCommand,
    TerminalCharsetOptions,
} from '../common';

describe('终端字符集契约', () => {
    it('支持集与后端编解码器一致且无重复值', () => {
        expect(TerminalCharsetOptions.map((option) => option.value)).toEqual(['utf-8', 'gbk', 'gb18030', 'big5', 'shift-jis', 'latin-1', 'windows-1252']);
        expect(new Set(TerminalCharsetOptions.map((option) => option.value)).size).toBe(TerminalCharsetOptions.length);
    });

    it('WebSocket 连接必须携带 charset', () => {
        expect(buildTerminalSocketUrl('/api/machines/terminal/root', 24, 80, 'gbk')).toBe('/api/machines/terminal/root?rows=24&cols=80&charset=gbk');
    });

    it('已有查询参数时使用 & 拼接，空值回落 UTF-8', () => {
        expect(buildTerminalSocketUrl('/api/machines/terminal/root?token=abc', 30, 100, '')).toBe(
            '/api/machines/terminal/root?token=abc&rows=30&cols=100&charset=utf-8'
        );
        expect(DefaultTerminalCharset).toBe('utf-8');
    });

    it('字符集重连不重复初始命令，但首次连接失败后必须补发', () => {
        expect(shouldSendInitialCommand('uptime', false, true)).toBe(true);
        expect(shouldSendInitialCommand('uptime', true, true)).toBe(false);
        expect(shouldSendInitialCommand('uptime', true, false)).toBe(true);
        expect(shouldSendInitialCommand('', true, false)).toBe(false);
    });

    it('旧 WebSocket 的关闭与消息事件不得覆盖新会话', () => {
        const source = readFileSync(join(import.meta.dirname, '../TerminalBody.vue'), 'utf8');
        expect(source).toContain('currentSocket.onclose');
        expect(source).toContain('currentSocket.onmessage');
        expect(source.match(/if \(socket !== currentSocket\)/g)).toHaveLength(2);
    });

    it('旧握手晚到时必须按连接代际与终端实例双重拒绝', () => {
        const currentTerm = {};
        expect(shouldActivateTerminalConnection(2, 2, currentTerm, currentTerm)).toBe(true);
        expect(shouldActivateTerminalConnection(1, 2, currentTerm, currentTerm)).toBe(false);
        expect(shouldActivateTerminalConnection(2, 2, {}, currentTerm)).toBe(false);

        const source = readFileSync(join(import.meta.dirname, '../TerminalBody.vue'), 'utf8');
        expect(source).toContain('connectionGeneration');
        expect(source).toContain('shouldActivateTerminalConnection');
    });
});

describe('终端文件路径契约', () => {
    it('绝对路径与 ~ 路径不得被当前目录再次拼接', () => {
        expect(resolveTerminalDownloadPath('/var/log/app.log', '/home/deploy')).toBe('/var/log/app.log');
        expect(resolveTerminalDownloadPath('~/downloads/app.log', '/home/deploy')).toBe('~/downloads/app.log');
    });

    it('相对路径基于当前目录解析且空选择回落当前目录', () => {
        expect(resolveTerminalDownloadPath('logs/app.log', '/home/deploy/')).toBe('/home/deploy/logs/app.log');
        expect(resolveTerminalDownloadPath('logs/app.log', '/home/deploy')).toBe('/home/deploy/logs/app.log');
        expect(resolveTerminalDownloadPath('', '/home/deploy')).toBe('/home/deploy');
    });

    it('多文件选择必须逐个上传，下载权限与上传权限分离', () => {
        const body = readFileSync(join(import.meta.dirname, '../TerminalBody.vue'), 'utf8');
        const transfer = readFileSync(join(import.meta.dirname, '../useTerminalFileTransfer.ts'), 'utf8');
        expect(transfer).toContain('for (const file of Array.from(files))');
        expect(transfer).not.toContain('const file = files[0]');
        expect(body).toContain("new ContextmenuItem('download'");
        expect(body).toContain(".withPermission('machine:file'),");
        expect(transfer).toContain('buildFileDownloadUrl');
    });
});
