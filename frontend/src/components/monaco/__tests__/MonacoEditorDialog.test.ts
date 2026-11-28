import { flushPromises, mount } from '@vue/test-utils';
import ElementPlus from 'element-plus';
import { defineComponent } from 'vue';
import { describe, expect, it } from 'vitest';

import MonacoEditorDialog from '../MonacoEditorDialog.vue';

const MonacoEditorStub = defineComponent({
    name: 'MonacoEditorStub',
    props: ['height', 'language', 'modelValue', 'options'],
    template: '<div class="monaco-editor-stub" />',
});

const mountDialog = (useDrawer = false) =>
    mount(MonacoEditorDialog, {
        attachTo: document.body,
        props: { visible: true, content: '', title: 'editor', language: 'json', useDrawer },
        global: { plugins: [ElementPlus], stubs: { MonacoEditor: MonacoEditorStub } },
    });

describe('MonacoEditorDialog 布局契约', () => {
    it('dialog 与 drawer 都使用 fill-body，编辑器和底部操作区使用原子类', async () => {
        const dialog = mountDialog();
        await flushPromises();
        expect(Array.from(document.querySelector('.el-dialog__body')?.classList ?? [])).toEqual(
            expect.arrayContaining(['flex', 'min-h-0', 'flex-1', 'flex-col', 'overflow-hidden!'])
        );
        expect(Array.from(document.querySelector('.el-dialog__body .editor')?.classList ?? [])).toEqual(
            expect.arrayContaining(['min-h-0', 'flex-1', 'text-[9pt]', 'font-semibold'])
        );
        expect(document.querySelector('.el-dialog__footer .dialog-footer')).not.toBeNull();
        dialog.unmount();

        const drawer = mountDialog(true);
        await flushPromises();
        expect(Array.from(document.querySelector('.monaco-editor-drawer .el-drawer__body')?.classList ?? [])).toEqual(
            expect.arrayContaining(['flex', 'min-h-0', 'flex-1', 'flex-col', 'overflow-hidden!'])
        );
        expect(Array.from(document.querySelector('.monaco-editor-drawer .editor')?.classList ?? [])).toEqual(
            expect.arrayContaining(['min-h-0', 'flex-1', 'text-[9pt]', 'font-semibold'])
        );
        expect(Array.from(document.querySelector('.monaco-editor-drawer .el-drawer__footer > div')?.classList ?? [])).toEqual(
            expect.arrayContaining(['flex', 'justify-end', 'gap-[10px]', 'py-[10px]'])
        );
        drawer.unmount();
    });
});
