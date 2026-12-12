import { flushPromises, mount } from '@vue/test-utils';
import ElementPlus from 'element-plus';
import { defineComponent } from 'vue';
import { describe, expect, it, vi } from 'vitest';

import TerminalDialog from '../TerminalDialog.vue';

const TerminalPanesStub = defineComponent({
    name: 'TerminalPanesStub',
    methods: {
        getStatus: () => 0,
        close: vi.fn(),
        fitTerminal: vi.fn(),
        focus: vi.fn(),
    },
    template: '<div class="terminal-panes-stub" />',
});

const mountDialog = () =>
    mount(TerminalDialog, {
        attachTo: document.body,
        global: {
            plugins: [ElementPlus],
            mocks: { $t: (key: string) => key },
            stubs: { TerminalPanes: TerminalPanesStub, SvgIcon: true },
        },
    });

describe('TerminalDialog 布局契约', () => {
    it('open 后建立 fill-body、标题与最小化容器的原子类结构', async () => {
        const wrapper = mountDialog();
        wrapper.vm.open({ terminalId: 1, socketUrl: '', minTitle: 'terminal-01', minDesc: 'test' });
        await flushPromises();

        expect(Array.from(document.querySelector('.terminal-dialog')?.classList ?? [])).toEqual(expect.arrayContaining(['flex', 'flex-col', 'h-[72vh]']));
        expect(Array.from(document.querySelector('.terminal-dialog .el-dialog__body')?.classList ?? [])).toEqual(
            expect.arrayContaining(['flex', 'min-h-0', 'flex-1', 'flex-col', 'overflow-hidden!'])
        );
        expect(document.querySelector('.terminal-title-wrapper')?.classList.contains('text-lg')).toBe(true);
        expect(document.querySelector('.title-right-fixed')?.classList.contains('text-dense')).toBe(true);

        wrapper.vm.minimize(1);
        await flushPromises();
        expect(Array.from(document.querySelector('.terminal-minimize-container')?.classList ?? [])).toEqual(
            expect.arrayContaining(['absolute', 'bottom-4', 'right-4', 'z-10', 'flex', 'flex-wrap-reverse', 'justify-end'])
        );
        expect(Array.from(document.querySelector('.terminal-minimize-item')?.classList ?? [])).toEqual(
            expect.arrayContaining(['m-px', 'min-w-[120px]', 'rounded-[var(--el-border-radius-base)]', 'terminal-status-no-connect'])
        );

        wrapper.vm.close(1);
        await flushPromises();
        wrapper.unmount();
    });
});
