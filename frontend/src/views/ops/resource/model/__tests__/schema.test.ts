import { describe, expect, it } from 'vitest';
import { i18n } from '@/i18n';
import { addrTextOf, compileNestedItems, compileResourceSchema, controlNameOf, fieldLabelOf, fieldPropOf, formatFieldValue, groupOfField, isNestedField, isSecretField, needsSharedControl, orderGroupFields, resolveListValue, variantFilterOptions } from '../schema';
import { registerVariantIconResolver } from '../variantIcon';
import type { ResourceSchemaField, ResourceTypeDesc } from '../../types';

// 夹具不注入 secret：部分用例刻意覆盖「标志缺省（历史缓存）时回落启发式」的判定
const field = (patch: Partial<ResourceSchemaField>): ResourceSchemaField => ({ prop: 'x', label: 'x', ...patch } as ResourceSchemaField);

const descOf = (fields: ResourceSchemaField[]): ResourceTypeDesc => ({
    type: 1,
    key: 'machine',
    label: 'tag.machine',
    icon: '',
    category: '',
    schemaVersion: 1,
    variants: [],
    capabilities: { usesAuthCert: true, requireAuthCert: false, tunnelProvider: false },
    perm: { save: '', delete: '' },
    schema: { version: 1, fields },
});

describe('资源 schema 编译层', () => {
    it('按字段来源生成扁平 prop 并避免与公共列冲突', () => {
        expect(fieldPropOf(field({ prop: 'name' }))).toEqual({ prop: 'name', source: 'common', key: 'name' });
        expect(fieldPropOf(field({ prop: 'port' }))).toEqual({ prop: 'port', source: 'common', key: 'port' });
        expect(fieldPropOf(field({ prop: 'enableRecorder' }))).toEqual({ prop: 'extra_enableRecorder', source: 'extra', key: 'enableRecorder' });
        expect(fieldPropOf(field({ prop: 'env', rawLabel: true }))).toEqual({ prop: 'custom_env', source: 'custom', key: 'env' });
        expect(fieldPropOf(field({ prop: 'password', type: 'password' }))).toEqual({ prop: 'secret_password', source: 'secret', key: 'password' });
        // 自定义属性与公共列同名时仍归 custom，不能覆盖公共字段；自定义 secret 仍归 secret
        expect(fieldPropOf(field({ prop: 'name', rawLabel: true }))).toEqual({ prop: 'custom_name', source: 'custom', key: 'name' });
        expect(fieldPropOf(field({ prop: 'env', rawLabel: true, type: 'password' }))).toEqual({ prop: 'secret_env', source: 'secret', key: 'env' });
    });

    it('共享特殊控件判定：password / tlsMaterial / machineSelector', () => {
        expect(isSecretField(field({ type: 'password' }))).toBe(true);
        expect(isSecretField(field({ control: 'tlsMaterial' }))).toBe(true);
        expect(isSecretField(field({ control: 'machineSelector' }))).toBe(false);
        expect(needsSharedControl(field({ control: 'machineSelector' }))).toBe(true);
        expect(needsSharedControl(field({ type: 'input' }))).toBe(false);
    });

    it('按分组生成 group + 字段项，自定义属性统一归入 custom 且排在最后', () => {
        const compiled = compileResourceSchema(
            descOf([
                field({ prop: 'host', group: 'endpoint', listVisible: true, searchable: true }),
                field({ prop: 'tlsMode', group: 'tls' }),
                field({ prop: 'env', rawLabel: true, listVisible: true, searchable: true }),
                field({ prop: 'proxyAddr', group: 'proxy' }),
                field({ prop: 'ciphers', group: 'endpoint' }),
            ])
        );

        // fields 保留后端下发顺序；items 按 GROUP_ORDER 分组重排
        expect(compiled.fields.map((f) => f.prop)).toEqual([
            'host',
            'extra_tlsMode',
            'custom_env',
            'extra_proxyAddr',
            'extra_ciphers',
        ]);
        const groups = compiled.items.filter((i) => i.type === 'group').map((i) => i.label);
        expect(groups).toEqual(['resource.group.endpoint', 'resource.group.tls', 'resource.group.proxy', 'resource.group.custom']);
        expect(compiled.items.map((i) => i.type === 'group' ? `#${i.label}` : i.prop)).toEqual([
            '#resource.group.endpoint',
            'host',
            'extra_ciphers',
            '#resource.group.tls',
            'extra_tlsMode',
            '#resource.group.proxy',
            'extra_proxyAddr',
            '#resource.group.custom',
            'custom_env',
        ]);

        // 自定义字段列表列/检索列都能解析到 extra.custom
        expect(compiled.listFields.map((f) => f.prop)).toEqual(['host', 'custom_env']);
        // host 可检索但被列表筛选条排除（host 用关键字检索）
        expect(compiled.searchableFields.map((f) => f.prop)).toEqual(['custom_env']);

        const row = { host: '10.0.0.1', extra: { custom: { env: 'prod' } } };
        expect(resolveListValue(row, compiled.listFields[0])).toBe('10.0.0.1');
        expect(resolveListValue(row, compiled.listFields[1])).toBe('prod');
    });

    it('schema 缺省时返回空编译结果，不抛异常', () => {
        const compiled = compileResourceSchema(undefined);
        expect(compiled).toEqual({ fields: [], items: [], listFields: [], searchableFields: [] });
    });

    it('object / array 嵌套字段走共享控件且递归编译子字段', () => {
        const endpoint = field({
            prop: 'endpoint',
            type: 'object',
            label: 'endpoint',
            children: [
                field({ prop: 'addr', label: 'addr', rules: { required: true } }),
                field({ prop: 'tls', label: 'tls', type: 'switch' }),
            ],
        });
        const nodes = field({ prop: 'nodes', type: 'array', label: 'nodes', itemType: 'input', minItems: 1, maxItems: 2, rules: { required: true } });
        const compiled = compileResourceSchema(descOf([endpoint, nodes]));

        expect(isNestedField(endpoint)).toBe(true);
        expect(controlNameOf(endpoint)).toBe('object');
        expect(controlNameOf(nodes)).toBe('array');
        expect(needsSharedControl(endpoint)).toBe(true);
        expect(needsSharedControl(nodes)).toBe(true);

        const endpointCompiled = compiled.fields.find((f) => f.key === 'endpoint')!;
        expect(endpointCompiled.prop).toBe('extra_endpoint');
        expect(endpointCompiled.item.type).toBe('custom');
        expect(endpointCompiled.item.slot).toBe('extra_endpoint');
        expect(endpointCompiled.item.span).toBe(24);

        const nodesCompiled = compiled.fields.find((f) => f.key === 'nodes')!;
        expect(nodesCompiled.prop).toBe('extra_nodes');
        expect(nodesCompiled.item.type).toBe('custom');
        // 列表必填 / 最少项 / 最多项校验
        expect(nodesCompiled.item.validate?.([], {})).toBe('resource.arrayRequired');
        expect(nodesCompiled.item.validate?.(['a'], {})).toBe(true);
        expect(nodesCompiled.item.validate?.(['a', 'b'], {})).toBe(true);
        expect(nodesCompiled.item.validate?.(['a', 'b', 'c'], {})).toBe('resource.arrayTooMany');

        // 对象必填与子字段必填校验
        const requiredEndpoint = field({
            prop: 'endpoint',
            type: 'object',
            label: 'endpoint',
            rules: { required: true },
            children: [field({ prop: 'addr', label: 'addr', rules: { required: true } })],
        });
        const requiredCompiled = compileResourceSchema(descOf([requiredEndpoint])).fields[0];
        expect(requiredCompiled.item.validate?.({}, {})).toBe('resource.nestedInvalid');
        expect(requiredCompiled.item.validate?.({ addr: '1.1.1.1' }, {})).toBe(true);
        expect(requiredCompiled.item.validate?.({ addr: '' }, {})).toBe('resource.nestedInvalid');
        expect(requiredCompiled.item.validate?.({ addr: 1 }, {})).toBe(true);

        // 子字段编译：prop 不加来源前缀，规则/开关等属性完整保留
        const nested = compileNestedItems(endpoint.children ?? []);
        expect(nested.items.map((i) => i.prop)).toEqual(['addr', 'tls']);
        expect(nested.items[0].required).toBe(true);
        expect(nested.items[1].type).toBe('switch');
    });

    it('嵌套条件子字段：when 依赖顶层字段，隐藏时不参与必填校验', () => {
        const endpoint = field({
            prop: 'endpoint',
            type: 'object',
            label: 'endpoint',
            children: [
                field({ prop: 'addr', label: 'addr', rules: { required: true } }),
                field({ prop: 'clusterOnly', label: 'clusterOnly', rules: { required: true }, when: { field: 'variant', in: ['cluster'] } }),
            ],
        });
        const compiled = compileResourceSchema(descOf([endpoint])).fields[0];
        expect(compiled.item.validate?.({ addr: 'x' }, { variant: 'standalone' })).toBe(true);
        expect(compiled.item.validate?.({ addr: 'x' }, { variant: 'cluster' })).toBe('resource.nestedInvalid');
        expect(compiled.item.validate?.({ addr: 'x', clusterOnly: 'y' }, { variant: 'cluster' })).toBe(true);
    });

    it('数组套数组：item 定义递归编译并校验元素', () => {
        const matrix = field({
            prop: 'matrix',
            type: 'array',
            label: 'matrix',
            item: field({ prop: 'matrix', type: 'array', itemType: 'input', minItems: 1 }),
        });
        const compiled = compileResourceSchema(descOf([matrix])).fields[0];
        expect(compiled.item.validate?.([['a']], {})).toBe(true);
        expect(compiled.item.validate?.([[]], {})).toBe('resource.arrayRequired');
    });

    it('required/options/date 等属性映射为 AutoForm 字段配置', () => {
        const compiled = compileResourceSchema(
            descOf([
                field({
                    prop: 'mode',
                    type: 'select',
                    options: [
                        { value: 'a', label: 'A' },
                        { value: 'b', label: 'B' },
                    ],
                    rules: { required: true, maxLength: 16, pattern: '^[a-z]+$', message: 'bad' },
                }),
                field({ prop: 'created', type: 'date' }),
                field({ prop: 'tags', type: 'multiEnum', options: [{ value: 'x', label: 'X' }] }),
            ])
        );
        const mode = compiled.fields.find((f) => f.key === 'mode')!;
        expect(mode.item.required).toBe(true);
        expect(mode.item.options).toMatchObject([
            { value: 'a', label: 'A' },
            { value: 'b', label: 'B' },
        ]);
        expect(Array.isArray(mode.item.rules)).toBe(true);
        const modeRules = mode.item.rules as { message: string | (() => string) }[];
        expect(modeRules.length).toBe(2);
        // 显式 message 作为原文/i18n key 延迟翻译；未声明时默认 key 也延迟翻译而不是裸 key
        expect(modeRules.map((r) => (typeof r.message === 'function' ? r.message() : r.message))).toEqual(['bad', 'bad']);
        const noMsg = compileResourceSchema(descOf([field({ prop: 'code', rules: { maxLength: 4 } })]));
        const defaultRule = (noMsg.fields[0].item.rules as { message: () => string }[])[0];
        expect(defaultRule.message()).toBe(i18n.global.t('common.lengthRuleMsg'));
        expect(defaultRule.message()).not.toBe('common.lengthRuleMsg');

        const created = compiled.fields.find((f) => f.key === 'created')!;
        expect(created.item.props).toEqual({ valueFormat: 'YYYY-MM-DD' });

        const tags = compiled.fields.find((f) => f.key === 'tags')!;
        expect(tags.item.multiple).toBe(true);
    });

    it('tags 字段候选项透传：内置 raw 选项不被 i18n 误译；span 透传窄字段占宽', () => {
        const compiled = compileResourceSchema(
            descOf([
                field({ prop: 'ciphers', type: 'tags', group: 'ssh', options: [{ value: 'aes256-ctr', label: 'aes256-ctr', raw: true }] }),
                field({ prop: 'enableRecorder', type: 'switch', group: 'terminal', span: 12 }),
            ])
        );
        const ciphers = compiled.fields.find((f) => f.key === 'ciphers')!;
        expect(ciphers.item.options).toMatchObject([{ value: 'aes256-ctr', label: 'aes256-ctr', raw: true }]);
        expect(ciphers.item.span).toBeUndefined();

        const recorder = compiled.fields.find((f) => f.key === 'enableRecorder')!;
        expect(recorder.item.span).toBe(12);
    });
});

describe('选项图标经解析注册表注入（按资源类型隔离，子类型下拉与列表/筛选/详情同源）', () => {
    it('注册解析器后编译出的 select 选项带 icon，未命中的值与别的资源类型不带', () => {
        const compileEngineOption = (type = 1) => {
            const compiled = compileResourceSchema({
                ...descOf([field({ prop: 'engine', type: 'select', options: [{ value: 'mysql', label: 'db.mysql' }] })]),
                type,
            });
            const options = compiled.fields[0].item.options;
            return Array.isArray(options) ? options[0] : undefined;
        };

        // 基线：没有解析器命中该值时不带图标
        expect(compileEngineOption()?.icon).toBeUndefined();

        registerVariantIconResolver(1, (variant) => (variant === 'mysql' ? 'icon db/mysql' : undefined));
        expect(compileEngineOption()).toMatchObject({ value: 'mysql', icon: 'icon db/mysql' });
        // 跨资源类型隔离：别的类型同样声明了 mysql 选项，不串用类型 1 的解析器
        expect(compileEngineOption(77)?.icon).toBeUndefined();
    });

    it('variantFilterOptions：子类型候选项带同源图标，未声明子类型/未登记解析器时自然无图标', () => {
        expect(variantFilterOptions(undefined)).toEqual([]);
        expect(variantFilterOptions({ ...descOf([]), type: 5 })).toEqual([]);

        registerVariantIconResolver(5, (variant) => (variant === 'mysql' ? 'icon db/mysql' : undefined));
        const options = variantFilterOptions({
            ...descOf([]),
            type: 5,
            variants: [
                { value: 'mysql', label: 'db.type.mysql', default: false },
                { value: 'oracle', label: 'db.type.oracle', default: false },
            ],
        });
        expect(options).toEqual([
            { value: 'mysql', label: 'db.type.mysql', icon: 'icon db/mysql' },
            { value: 'oracle', label: 'db.type.oracle', icon: undefined },
        ]);
        // 未登记解析器的类型：选项照常给出，只是没图标（不能因图标缺失而漏项）
        expect(
            variantFilterOptions({ ...descOf([]), type: 6, variants: [{ value: 'mysql', label: 'x.mysql', default: false }] })
        ).toEqual([{ value: 'mysql', label: 'x.mysql', icon: undefined }]);
    });
});

describe('列表/详情共用的字段展示格式化', () => {
    const t = (key: string) => `T(${key})`;

    it('rawLabel 字段（自定义属性）的枚举项原文展示，逐项 raw 优先', () => {
        const custom = field({ prop: 'env', rawLabel: true, options: [{ value: 'prod', label: '生产' }] });
        expect(fieldLabelOf(custom, 'env', t)).toBe('x');
        expect(formatFieldValue('prod', custom, t)).toBe('生产');

        const builtin = field({
            prop: 'ciphers',
            options: [
                { value: 'aes256-ctr', label: 'aes256-ctr', raw: true },
                { value: 'plain', label: 'common.plain' },
            ],
        });
        expect(formatFieldValue('aes256-ctr', builtin, t)).toBe('aes256-ctr');
        expect(formatFieldValue('plain', builtin, t)).toBe('T(common.plain)');
    });

    it('空值/数组/布尔/对象值的统一降级', () => {
        expect(formatFieldValue(undefined, undefined, t)).toBe('-');
        expect(formatFieldValue([], undefined, t)).toBe('-');
        expect(formatFieldValue(true, undefined, t)).toBe('T(common.yes)');
        expect(formatFieldValue({ a: 1 }, undefined, t)).toBe('{"a":1}');
    });

    it('分组归属与编辑表单同一函数：自定义属性归 custom，其余吃 group/other', () => {
        expect(groupOfField(field({ prop: 'env', rawLabel: true, group: 'conn' }))).toBe('custom');
        expect(groupOfField(field({ prop: 'host', group: 'endpoint' }))).toBe('endpoint');
        expect(groupOfField(field({ prop: 'x' }))).toBe('other');
    });

    it('地址展示：host:port / 仅 host / 占位', () => {
        expect(addrTextOf({ host: '10.0.0.1', port: 3306 })).toBe('10.0.0.1:3306');
        expect(addrTextOf({ host: '10.0.0.1' })).toBe('10.0.0.1');
        expect(addrTextOf({})).toBe('-');
    });
});

/**
 * 子类型在编辑表单里必须排在本分组首位。
 *
 * 后端下发顺序是 host → port → variant → 隧道（schema.go），而列属性的 ColumnFieldWhen 与内置属性的
 * Variants 都以 variant 为显隐条件：先选子类型再填同组其余字段才是因果顺序，否则用户填完地址才发现
 * 子类型选错。这条排序只作用于表单 items，列表列序与筛选字段序仍吃后端 Fields 原序。
 */
describe('子类型排在本分组首位', () => {
    const redisLike = [
        field({ prop: 'host', group: 'endpoint', listVisible: true, searchable: true }),
        field({ prop: 'port', group: 'endpoint', listVisible: true }),
        field({ prop: 'variant', group: 'endpoint', listVisible: true, type: 'select' }),
        field({ prop: 'sshTunnelMachineCode', group: 'endpoint' }),
        field({ prop: 'dbIndex', group: 'conn', searchable: true }),
    ];

    it('端点分组内 variant 提到首位，其余保持后端声明相对顺序', () => {
        const items = compileResourceSchema(descOf(redisLike)).items;
        const props = items.filter((i) => i.type !== 'group').map((i) => i.prop);
        expect(props.slice(0, 4)).toEqual(['variant', 'host', 'port', 'sshTunnelMachineCode']);
        // 其他分组不受影响（conn 分组仍按原序）
        expect(props[props.length - 1]).toBe('extra_dbIndex');
    });

    it('列表列序与筛选字段序不被表现层排序污染', () => {
        const compiled = compileResourceSchema(descOf(redisLike));
        expect(compiled.fields.map((f) => f.prop)).toEqual(['host', 'port', 'variant', 'sshTunnelMachineCode', 'extra_dbIndex']);
        expect(compiled.listFields.map((f) => f.prop)).toEqual(['host', 'port', 'variant']);
        // host 不参与筛选（与地址列重复），variant 不声明 searchable：只剩下真 searchable 的字段
        expect(compiled.searchableFields.map((f) => f.prop)).toEqual(['extra_dbIndex']);
    });

    it('orderGroupFields 稳定：无 variant 时原序返回且不改入参', () => {
        const input = [field({ prop: 'a', group: 'endpoint' }), field({ prop: 'b', group: 'endpoint' })];
        const out = orderGroupFields(input.map((f) => ({ field: f })));
        expect(out.map((o) => o.field.prop)).toEqual(['a', 'b']);
        expect(input.map((f) => f.prop)).toEqual(['a', 'b']);
    });

    // 真机反馈：端口与主机地址平分整行，端口框右侧一大块空白
    it('端点列宽度：子类型/端口只占窄格，主机地址吃掉同行剩余', () => {
        const spans = (fields: ResourceSchemaField[]) => {
            const items = compileResourceSchema(descOf(fields)).items;
            return Object.fromEntries(items.filter((i) => i.type !== 'group').map((i) => [i.prop, i.span]));
        };
        // 有端口：6 + 12 + 6 = 24，三个字段同一行且端口在主机地址后面
        expect(spans(redisLike)).toMatchObject({ variant: 6, host: 12, port: 6, sshTunnelMachineCode: 12 });
        // 无端口（redis/mongo 把端口写进地址列）：主机地址撑到 18，不留空白
        expect(spans([field({ prop: 'variant', group: 'endpoint' }), field({ prop: 'host', group: 'endpoint' }), field({ prop: 'sshTunnelMachineCode', group: 'endpoint' })])).toMatchObject({
            variant: 6,
            host: 18,
            sshTunnelMachineCode: 12,
        });
        // 只有地址：整行给它（mongo/kafka 的连接串/节点列表都很宽）
        expect(spans([field({ prop: 'host', group: 'endpoint' })]).host).toBe(24);
    });

    it('后端已声明 span 的字段不被表现层覆盖', () => {
        const items = compileResourceSchema(descOf([field({ prop: 'host', group: 'endpoint', span: 8 }), field({ prop: 'port', group: 'endpoint' })])).items;
        expect(items.find((i) => i.prop === 'host')?.span).toBe(8);
        expect(items.find((i) => i.prop === 'port')?.span).toBe(6);
    });
});
