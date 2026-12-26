/**
 * 上传入口的「整行热区」契约测试。
 *
 * 历史缺陷：单文件上传把动作包在 `el-upload > el-link` 里，文件夹上传把动作包在 `el-link` 里，
 * 于是下拉项里只有「文件」「文件夹」那几个字能点，行的其余空白点了没反应
 * （用户反馈「得点文件才能触发上传，点旁边就不行」）。
 *
 * 因此这里的断言必须打在**行元素自身**上：点 `.el-dropdown-menu__item` 就要唤起原生选择器，
 * 且行内不得再出现 el-upload / 链接这类「把热区缩回文字」的控件。
 * 只测源码里有没有 @click 是无效的——模板接线会被后续改动静默拆掉，必须走真实 DOM。
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils';
import ElementPlus from 'element-plus';
import type { Mock } from 'vitest';

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }));
vi.mock('@/i18n', () => ({ i18n: { global: { t: (key: string) => key } } }));
vi.mock('@/hooks/useI18n', () => ({
    Msg: { success: vi.fn(), error: vi.fn(), warning: vi.fn(), deleteSuccess: vi.fn(), saveSuccess: vi.fn() },
    useI18nDeleteConfirm: vi.fn().mockResolvedValue(undefined),
}));
vi.mock('@/components/auth/auth', () => ({ hasPerm: () => true }));
// 上传体积上限取机器配置，测试里压到 1KB，便于构造「超限」样本而不必造真实大文件
vi.mock('@/common/sysconfig', () => ({ getMachineConfig: vi.fn().mockResolvedValue({ uploadMaxFileSize: '1KB' }) }));
vi.mock('@/common/utils/file', () => ({ downloadFile: vi.fn() }));
vi.mock('../../api', async () => {
    const request = vi.fn().mockResolvedValue([]);
    return {
        machineApi: new Proxy({}, { get: () => ({ request }) }),
        uploadFile: vi.fn(),
        uploadFolder: vi.fn(),
        buildFileDownloadUrl: vi.fn(() => 'built-url'),
    };
});

import { Msg } from '@/hooks/useI18n';
import { Document, Folder } from '@element-plus/icons-vue';
import { uploadFile, uploadFolder } from '../../api';
import MachineFile from '../MachineFile.vue';

// 表格与面包屑与本用例无关，桩掉以免真实表格布局拖慢挂载；下拉必须用 Element Plus 真组件
const stubs = { ElTable: true, ElTableColumn: true, ElBreadcrumb: true, ElBreadcrumbItem: true, MachineFileContent: true, SvgIcon: true };

// v-auth 依赖 pinia 里的权限码，本用例只关心热区，指令按放行处理
const directives = { auth: {} };

// 主应用由 registElSvgIcon 全局注册 EP 图标，测试里显式注册同样两个名字：
// 图标名写错时 resolveDynamicComponent 会落到未注册分支，下面的 svg 断言就会红
const components = { Document, Folder };

/** 记录「哪个 input 被程序化点击」，用于判定热区归属 */
function trackInputClicks() {
    const clicked: HTMLInputElement[] = [];
    const original = HTMLInputElement.prototype.click;
    HTMLInputElement.prototype.click = function (this: HTMLInputElement) {
        clicked.push(this);
    };
    return { clicked, restore: () => (HTMLInputElement.prototype.click = original) };
}

async function mountFilePage() {
    const wrapper = mount(MachineFile, {
        props: { machineCode: 'machine_1', authCertCode: 'root', variant: 'ssh', path: '/srv', fileId: 0 },
        global: { plugins: [ElementPlus], stubs, directives, components, mocks: { $t: (key: string) => key } },
    });
    await flushPromises();
    return wrapper;
}

/** 展开上传下拉，返回渲染出的菜单项（弹层被 teleport 到 body，只能从 document 取） */
async function openUploadMenu(wrapper: VueWrapper) {
    await wrapper.find('.el-dropdown').trigger('click');
    await flushPromises();
    return Array.from(document.querySelectorAll<HTMLLIElement>('.el-dropdown-menu__item'));
}

/** 给隐藏 input 塞入样本文件并触发 change，模拟用户在选择器里选完文件 */
async function pickFiles(input: HTMLInputElement, files: File[]) {
    Object.defineProperty(input, 'files', { value: files, configurable: true });
    input.dispatchEvent(new Event('change'));
    await flushPromises();
}

let wrapper: VueWrapper | null = null;
let tracker: ReturnType<typeof trackInputClicks> | null = null;

beforeEach(() => {
    vi.clearAllMocks();
});

afterEach(() => {
    wrapper?.unmount();
    wrapper = null;
    tracker?.restore();
    tracker = null;
    document.body.replaceChildren();
});

describe('上传下拉项的点击热区', () => {
    it('点行本身即唤起选择器，行内不再嵌套只让文字可点的控件', async () => {
        wrapper = await mountFilePage();
        tracker = trackInputClicks();
        const items = await openUploadMenu(wrapper);

        expect(items).toHaveLength(2);
        for (const item of items) {
            // el-upload / el-link / button 都会把热区缩回控件自身，正是本次要消灭的形态
            expect(item.querySelector('.el-upload, a, button')).toBeNull();
            // EP 菜单项的 16px 左内边距是给图标预留的，两项都必须真渲染出图标（名字写错则渲染为空）
            expect(item.querySelector('.el-icon svg')).not.toBeNull();
        }

        items[0].click();
        items[1].click();

        expect(tracker.clicked).toHaveLength(2);
        const [fileInput, folderInput] = tracker.clicked;
        expect(fileInput.type).toBe('file');
        expect(fileInput.hasAttribute('webkitdirectory')).toBe(false);
        expect(folderInput.type).toBe('file');
        expect(folderInput.hasAttribute('webkitdirectory')).toBe(true);

        // 触发目标挂在组件根上而非弹层内：弹层收起后其 DOM 归属不由本页控制，
        // 放在弹层里等于依赖「点击处理早于隐藏」这一实现细节
        for (const item of items) {
            expect(item.contains(fileInput)).toBe(false);
            expect(item.contains(folderInput)).toBe(false);
        }
    });

    it('菜单走默认字号档，不得被 size="small" 连带压成 12px', async () => {
        wrapper = await mountFilePage();
        await openUploadMenu(wrapper);

        const menu = document.querySelector('.el-dropdown-menu');
        expect(menu).not.toBeNull();
        // EP 的 size 不只约束触发按钮，还会给菜单挂上 --small 修饰（12px / 2px 内边距），
        // 两行动作菜单在这种密度下不好读；按钮尺寸由 .ops-tool-btn 自己钉定，不依赖该 size
        expect(menu!.classList.contains('el-dropdown-menu--small')).toBe(false);
    });
});

describe('上传下拉的触发器结构', () => {
    it('触发器是 dropdown 的直接子元素且只有一个，tooltip 不得回到插槽里', async () => {
        wrapper = await mountFilePage();
        const dd = wrapper.find('.el-dropdown').element as HTMLElement;

        // EP 的 ElOnlyChild 把开关属性合到默认插槽的单个元素子上；插槽里套 tooltip/span
        // 会让属性落到包裹层，形成 span[role=button] 套 button 的双焦点停靠点
        // （真机实测：键盘一次 Enter 同时触发动作与相邻的「新建文件或目录」）
        expect(dd.querySelectorAll('button')).toHaveLength(1);
        expect(dd.firstElementChild?.classList.contains('el-button')).toBe(true);
    });
});

describe('选择器到上传链路的接线', () => {
    it('选中单文件后走真实上传，并释放选择记录以便重复选同一文件', async () => {
        wrapper = await mountFilePage();
        await openUploadMenu(wrapper);

        const input = wrapper.find<HTMLInputElement>('input[type="file"]:not([webkitdirectory])').element;
        const file = new File(['tiny'], 'a.txt');
        await pickFiles(input, [file]);

        expect(uploadFile).toHaveBeenCalledTimes(1);
        expect((uploadFile as Mock).mock.calls[0][0]).toBe(file);
        // 不清 value 的话，同一文件再选一次不会触发 change，表现为「第二次点了没反应」
        expect(input.value).toBe('');
    });

    it('超出体积上限则中止上传并提示，不静默发请求', async () => {
        wrapper = await mountFilePage();
        await openUploadMenu(wrapper);

        const input = wrapper.find<HTMLInputElement>('input[type="file"]:not([webkitdirectory])').element;
        await pickFiles(input, [new File(['x'.repeat(2048)], 'big.txt')]);

        expect(uploadFile).not.toHaveBeenCalled();
        expect(Msg.error).toHaveBeenCalledWith('machine.fileExceedsSysConf', expect.anything());
    });

    it('选中文件夹后走文件夹上传', async () => {
        wrapper = await mountFilePage();
        await openUploadMenu(wrapper);

        const input = wrapper.find<HTMLInputElement>('input[webkitdirectory]').element;
        const files = [new File(['a'], 'a.txt'), new File(['b'], 'b.txt')];
        await pickFiles(input, files);

        expect(uploadFolder).toHaveBeenCalledTimes(1);
        expect((uploadFolder as Mock).mock.calls[0][0]).toBe(files);
    });
});
