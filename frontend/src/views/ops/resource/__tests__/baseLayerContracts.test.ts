import { describe, expect, it } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { dirname, join, resolve, sep } from 'node:path';
import { defineResourceConfig } from '../resourceRegistry';

/**
 * 资源底座公共层的扩展契约守卫：
 * 底座的价值在于「新增一类资源只写自己的模块，公共层零改动」，一旦这些缝被绕过，
 * 开闭原则就会在后续迭代里悄悄失效，这里把它们钉住。
 */
const SRC = join(process.cwd(), 'src');
const read = (rel: string) => readFileSync(join(SRC, rel), 'utf-8');

/** 递归收集指定目录下源码文件（排除 __tests__） */
const listSources = (dir: string): string[] => {
    const out: string[] = [];
    for (const name of readdirSync(dir)) {
        if (name === '__tests__') continue;
        const full = join(dir, name);
        if (statSync(full).isDirectory()) {
            out.push(...listSources(full));
        } else if (/\.(ts|vue)$/.test(name)) {
            out.push(full);
        }
    }
    return out;
};
const RESOURCE_DIR = join(SRC, 'views/ops/resource');

describe('资源底座公共层契约', () => {
    it('defineResourceConfig 缺 resourceType 时给出可读错误（启动期 fail-fast，而非读取 undefined 属性）', () => {
        expect(() => defineResourceConfig({} as never)).toThrow(/resourceType/);
        expect(() => defineResourceConfig({ resourceType: '' })).toThrow(/resourceType/);
        expect(defineResourceConfig({ resourceType: 1 }).resourceType).toBe(1);
    });

    it('LocateChild 单一定义在 tree/types，resource.ts 只转出（避免结构类型静默分叉）', () => {
        const resource = read('views/ops/resource/resource.ts');
        expect(resource).not.toMatch(/interface LocateChild\b/);
        expect(resource).toMatch(/export type \{ LocateChild \}/);
        expect(read('views/ops/resource/tree/types.ts')).toMatch(/export interface LocateChild\b/);
    });

    it('控件入口只暴露解析函数，不具名再导出具体控件（白名单是唯一扩展缝）', () => {
        const index = read('views/ops/resource/edit/controls/index.ts');
        const exportLine = index.split('\n').find((line) => line.trim().startsWith('export {')) ?? '';
        expect(exportLine).not.toMatch(/SecretFieldControl|TlsMaterialControl|MachineSelectorControl|NestedControl/);
        expect(exportLine).toMatch(/getSimpleControl/);
        // 模块级控件注册面（WithControls / registerResourceControl）零消费者已收口：
        // 入口不再暴露任何注册函数，新控件只能在前后端白名单各加一行
        expect(index).not.toMatch(/register[A-Z]\w*Control/);
    });

    it('barrel/base 不依赖启动引导层 resource.ts（依赖图单向：base ← 模块，bootstrap → 模块）', () => {
        for (const file of ['views/ops/resource/index.ts', 'views/ops/resource/base.ts', 'views/ops/resource/contracts.ts']) {
            const content = read(file);
            expect(content, `${file} 不得运行时导入 resource.ts`).not.toMatch(/^\s*import\s+(?!type\b).*from\s+['"]\.\/resource['"]/m);
            expect(content, `${file} 不得转出 resource.ts`).not.toMatch(/export\s+(?!type\b)[^;]*from\s+['"]\.\/resource['"]/);
        }
    });

    it('底座内部非引导文件不得运行时导入 resource.ts（避免把 glob 副作用拖进纯逻辑/形成循环）', () => {
        const offenders: string[] = [];
        // 副作用导入已全部收敛到启动引导层：编辑抽屉改为按需加载（loadResourceTypes 内部确保模块已注册）
        const SIDE_EFFECT_ALLOWLIST = new Set<string>();
        for (const file of listSources(RESOURCE_DIR)) {
            if (file === join(RESOURCE_DIR, 'resource.ts')) continue;
            const content = readFileSync(file, 'utf-8');
            // 允许 `import type ... from './resource'`（编译期擦除），禁止值导入与副作用导入
            const runtimeImport = /^\s*import\s+(?!type\b)[^;]*from\s+['"](?:\.\.?\/)+resource['"]/m;
            const sideEffectImport = /^\s*import\s+['"](?:\.\.?\/)+resource['"]/m;
            if ((runtimeImport.test(content) || sideEffectImport.test(content)) && !SIDE_EFFECT_ALLOWLIST.has(file)) {
                offenders.push(file.slice(SRC.length + 1));
            }
        }
        expect(offenders).toEqual([]);
    });

    it('外部模块统一从公共 barrel 导入底座逻辑（不再散落深路径）', () => {
        const offenders: string[] = [];
        const deepBaseImport =
            /from\s+['"]@\/views\/ops\/resource\/(?:resource|resourceRegistry|resourceOp|api|types|refLeaves|locateResource|tagResources|model\/|edit\/controls|manage\/(?:rowScope|liveColumns|toolbarGroups)|tree\/(?:index|registry|commands|filter|types|context|events|useLazyTree|useNodeActions|nodePath|nodeNormalize|childRegistry|childLoader|pagedChildren))['"]/;
        for (const file of listSources(SRC)) {
            if (file.startsWith(RESOURCE_DIR)) continue;
            const content = readFileSync(file, 'utf-8');
            if (deepBaseImport.test(content)) {
                offenders.push(file.slice(SRC.length + 1));
            }
        }
        expect(offenders).toEqual([]);
    });

    it('外部模块导入资源组件统一经 ui 入口（不再深路径 import .vue）', () => {
        const offenders: string[] = [];
        const deepVueImport = /from\s+['"]@\/views\/ops\/resource\/(?:[^'"]*\/)?[A-Z][A-Za-z]*\.vue['"]/;
        for (const file of listSources(SRC)) {
            if (file.startsWith(RESOURCE_DIR)) continue;
            if (/\.(test|spec)\.ts$/.test(file)) continue;
            if (deepVueImport.test(readFileSync(file, 'utf-8'))) {
                offenders.push(file.slice(SRC.length + 1));
            }
        }
        expect(offenders).toEqual([]);
    });

    it('ui 入口只导出 SFC 组件，纯逻辑入口不依赖 ui（避免把 SFC 依赖拖进逻辑消费者）', () => {
        const ui = read('views/ops/resource/ui.ts');
        const exportLines = ui.split('\n').filter((line) => /^\s*export\b/.test(line));
        expect(exportLines.length).toBeGreaterThan(0);
        for (const line of exportLines) {
            expect(line, `ui.ts 只能导出 .vue 组件：${line}`).toMatch(/from '\.\/.*\.vue';$/);
        }
        for (const file of [
            'views/ops/resource/index.ts',
            'views/ops/resource/base.ts',
            'views/ops/resource/contracts.ts',
            'views/ops/resource/types.ts',
        ]) {
            expect(read(file), `${file} 不得依赖 ui 入口`).not.toMatch(/from\s+['"]\.\/ui['"]/);
        }
    });

    it('纯逻辑 barrel 不导出含 SFC 的控件注册表（控件入口独立为 controls.ts）', () => {
        const base = read('views/ops/resource/base.ts');
        expect(base, 'base.ts 不得转出 edit/controls（会静态拖入 4 个 SFC 控件）').not.toMatch(/from\s+['"]\.\/edit\/controls['"]/);
        const controls = read('views/ops/resource/controls.ts');
        expect(controls).toMatch(/export\s*\{[^}]*getSimpleControl[^}]*\}\s*from\s*['"]\.\/edit\/controls['"]/);
        expect(controls, '不得再暴露模块级控件注册函数').not.toMatch(/register[A-Z]\w*Control/);
        // 命令注册表只需要纯 ContextmenuItem 类，不得从会导入 SFC 的 contextmenu 聚合入口取
        const commands = read('views/ops/resource/tree/commands.ts');
        expect(commands).toMatch(/from\s+['"]@\/components\/contextmenu\/item['"]/);
        expect(commands).not.toMatch(/from\s+['"]@\/components\/contextmenu['"]/);
        // 纯逻辑底座不得静态依赖 @/router：router → syssocket → 消息组件 → ops 公共组件 → 资源引导层，
        // 会把整条应用图拖进 barrel 并形成「barrel 求值中 → 引导层 glob → 资源模块反向 import barrel」的环
        const resourceOp = read('views/ops/resource/op/resourceOp.ts');
        expect(resourceOp, 'resourceOp 不得静态 import @/router（应调用时动态 import）').not.toMatch(/from\s+['"]@\/router['"]/);
        expect(resourceOp).toMatch(/import\(['"]@\/router['"]\)/);
    });

    it('ops 公共组件同样逻辑/UI 分入口，资源底座不再深路径 import 公共 SFC', () => {
        const compIndex = read('views/ops/component/index.ts');
        expect(compIndex, 'component/index.ts 是纯逻辑入口，不得静态导入 .vue').not.toMatch(/from\s+['"]\.\/.*\.vue['"]/);
        const compUi = read('views/ops/component/ui.ts');
        const exportLines = compUi.split('\n').filter((line) => /^\s*export\b/.test(line));
        expect(exportLines.length).toBeGreaterThan(0);
        for (const line of exportLines) {
            expect(line, `component/ui.ts 只能导出 .vue 组件：${line}`).toMatch(/from '\.\/.*\.vue';$/);
        }
        // 资源底座内部禁止深路径 import 公共组件目录里的 .vue / 实现文件
        const deepComponentImport = /from\s+['"]@\/views\/ops\/component\/(?!ui['"]|index['"])[^'"]+['"]/;
        const offenders = listSources(RESOURCE_DIR)
            .filter((file) => deepComponentImport.test(readFileSync(file, 'utf-8')))
            .map((file) => file.slice(SRC.length + 1));
        expect(offenders, `资源底座应经 @/views/ops/component（纯逻辑）或 /ui（SFC）导入: ${offenders.join(', ')}`).toEqual([]);
        // 外部页面导入公共 SFC 统一经 ui 入口；相对路径先解析到真实位置，避免把各资源模块自己的
        // component/ 目录（如 machine/component/MachineDetail.vue）误判为公共组件
        const deepVue = /from\s+['"]((?:@\/views\/ops\/component|\.{1,2}\/[^'"]+)\/[A-Z][A-Za-z]*\.vue)['"]/g;
        const publicCompDir = join(SRC, 'views/ops/component');
        const isPublicVue = (file: string, spec: string) => {
            if (spec.startsWith('@/')) {
                return spec.startsWith('@/views/ops/component/');
            }
            return resolve(dirname(file), spec).startsWith(publicCompDir + sep);
        };
        const externalOffenders = listSources(SRC)
            .filter((file) => !file.startsWith(RESOURCE_DIR))
            .filter((file) => !file.startsWith(publicCompDir + sep))
            .filter((file) => !/\.(test|spec)\.ts$/.test(file))
            .filter((file) => {
                const src = readFileSync(file, 'utf-8');
                return Array.from(src.matchAll(deepVue)).some((m) => isPublicVue(file, m[1]));
            })
            .map((file) => file.slice(SRC.length + 1));
        expect(externalOffenders, `公共 SFC 应经 @/views/ops/component/ui 导入: ${externalOffenders.join(', ')}`).toEqual([]);
    });

    it('底座对具体资源类型零知识（不出现类型键字面量 / 数值分支 / 具体面板类选择器）', () => {
        const stripComments = (src: string) =>
            src
                .replace(/\/\*[\s\S]*?\*\//g, '')
                .replace(/<!--[\s\S]*?-->/g, '')
                .replace(/(^|[^:])\/\/.*$/gm, '$1');
        const concreteKey = /['"](machine|db|redis|mongo|mongodb|kafka|milvus|elasticsearch|docker|container)['"]/i;
        const numericBranch = /(?:resourceType|\.type)\s*===?\s*\d/;
        const caseBranch = /case\s+[1-9]\s*:/;
        const panelSelector = /\.(?:terminal-container|rdpDialog)\b/;
        const offenders: string[] = [];
        for (const file of listSources(RESOURCE_DIR)) {
            if (file.includes(`${join(RESOURCE_DIR, 'generated')}`)) continue;
            const src = stripComments(readFileSync(file, 'utf-8'));
            for (const [rule, re] of [
                ['具体资源类型键字面量', concreteKey],
                ['具体类型数值分支', numericBranch],
                ['switch/case 具体类型数值', caseBranch],
                ['具体面板类选择器', panelSelector],
            ] as const) {
                const hit = src.match(re);
                if (hit) {
                    offenders.push(`${file.slice(SRC.length + 1)} 命中「${rule}」: ${hit[0]}`);
                }
            }
        }
        expect(offenders).toEqual([]);
        // 自带键盘语义的面板通过通用属性声明，公共层不认识具体面板实现
        expect(read('views/ops/resource/op/ResourceOp.vue')).toMatch(/\[data-shortcut-local\]/);
        expect(read('components/terminal/TerminalBody.vue')).toMatch(/data-shortcut-local/);
        expect(read('components/terminal-rdp/MachineRdp.vue')).toMatch(/data-shortcut-local/);
    });

    it('资源模块入口按需加载：引导层不再 eager glob 全量入口，加载映射由中心元数据派生', () => {
        const bootstrap = read('views/ops/resource/resource.ts');
        expect(bootstrap, '引导层不得再 eager glob 全部资源模块').not.toMatch(/eager:\s*true/);
        expect(bootstrap).toMatch(/export\s*\{[\s\S]*ensureAllResourceModules[\s\S]*\}\s*from\s*['"]\.\/resourceModules['"]/);
        const loader = read('views/ops/resource/resourceModules.ts');
        expect(loader).toMatch(/import\.meta\.glob/);
        expect(loader, '模块加载器不得 eager 加载').not.toMatch(/eager:\s*true/);
        expect(loader, '类型 → 模块路径映射必须来自中心元数据生成物').toMatch(/RESOURCE_TYPE_META/);
        expect(loader).toMatch(/ensureResourceModulesLoaded/);
        // provider 入口由独立非 eager glob 收集，两个分支都经 ensureChildProvidersLoaded 加载
        expect(loader).toMatch(/import\.meta\.glob\(\[['"]\.\.\/\*\*\/resource\/childProviders\.ts['"]\]\)/);
        expect(loader).toMatch(/export async function ensureChildProvidersLoaded/);
        expect(loader, 'ensureResourceModulesLoaded 两个分支都必须加载 provider 入口').toMatch(
            /ensureChildProvidersLoaded\(\)\]\)/g
        );
        // 消费方：类型元数据拉取后按返回类型按需加载模块；工作区树按全量加载
        expect(read('views/ops/resource/model/useResourceTypes.ts')).toMatch(/ensureResourceModulesLoaded\(/);
        expect(read('views/ops/resource/op/ResourceOp.vue')).toMatch(/ensureAllResourceModules\(/);
        // 选择器可直达未访问过工作区树的页面，根节点加载前必须自行确保对应资源模块注册
        expect(read('views/ops/resource/op/ResourceSelect.vue')).toMatch(/ensureResourceModulesLoaded\(/);
        // 编辑抽屉不得再靠副作用导入触发全量模块注册
        expect(read('views/ops/resource/edit/ResourceEditDrawer.vue')).not.toMatch(/^\s*import\s+['"]\.\.\/resource['"]/m);
    });

    it('编辑抽屉页签内容区只纵向滚动：表单栅格负边距不得顶出横向滚动条', () => {
        const drawer = read('views/ops/resource/edit/ResourceEditDrawer.vue');
        const raw = drawer.match(/\.resource-edit-tabs\s*:deep\(\.el-tabs__content\)\s*\{([^}]*)\}/)?.[1] ?? '';
        // 剔除注释再断言，避免说明文字里的 overflow 写法干扰判据
        const block = raw.replace(/\/\*[\s\S]*?\*\//g, '');
        expect(block).toMatch(/overflow-y:\s*auto/);
        expect(block).toMatch(/overflow-x:\s*hidden/);
        // 简写的 overflow: auto 会同时放行横向滚动，复现「底部横向滚动条 + 左侧文案被裁」
        expect(block).not.toMatch(/overflow:\s*auto/);
    });

    it('类型元数据契约由 contractgen 生成，types.ts 不再手写副本', () => {
        const types = read('views/ops/resource/types.ts');
        for (const name of [
            'ResourceTypeDesc',
            'ResourceSchemaField',
            'ResourceFormSchema',
            'ResourceCapabilities',
            'ResourceVariantDef',
            'AttrDefSpec',
            'AttrDataTypeCaps',
            'ResourceTypeState',
            'ResourceAttrDef',
            'ResourceConnTestResult',
        ]) {
            expect(types, `types.ts 不应再手写 interface ${name}（应来自 generated/api-types.ts）`).not.toMatch(
                new RegExp(`interface ${name}\\b`)
            );
        }
        const generated = read('views/ops/resource/generated/api-types.ts');
        for (const name of [
            'ResourceTypeDesc',
            'ResourceSchemaField',
            'ResourceFormSchema',
            'AttrDefSpec',
            'AttrDataTypeCaps',
            'ResourceTypeState',
            'ResourceAttrDef',
        ]) {
            expect(generated, `generated/api-types.ts 缺少 ${name}`).toMatch(new RegExp(`export interface ${name}\\b`));
        }
    });
});
