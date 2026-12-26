/**
 * AutoForm 类型定义
 *
 * AutoFormItem 同时描述字段渲染与校验规则，是表单的唯一数据源。
 * 通过配置化方式声明表单，避免各处重复维护相似的表单模板。
 *
 * 本文件与 shared.ts / json/ 构成框架无关的 core 层（由 __tests__/architecture.test.ts 守护）：
 * 禁止 import 任何 UI 框架（element-plus 等），UI 能力由适配层组件消费与翻译。
 */
import type { EnumValue } from '@/common/Enum';

/**
 * 校验规则（async-validator 结构化子集，框架无关契约）。
 * 当前由 element-plus 适配层直接消费；替换 UI 框架时仅需适配层做规则格式转换，
 * 全站 items.rules 调用点无需变动（Rules.* 等对象字面量天然兼容）。
 */
export interface AutoFormItemRule {
    required?: boolean;
    message?: string | (() => string);
    trigger?: string | string[];
    validator?: (rule: any, value: any, callback: (error?: string | Error) => void) => void;
    /** 透传底层校验引擎的原生规则字段（min/max/pattern 等），保证适配层可用完整能力 */
    [key: string]: unknown;
}

// ── 字段类型 ────────────────────────────────────────────────────

export type AutoFormItemType =
    | 'input' // 文本输入框（默认）
    | 'password' // 密码输入框
    | 'number' // 数字输入框
    | 'textarea' // 文本域
    | 'select' // 下拉选择（options）
    | 'enum' // 枚举下拉选择（enums，EnumValue 对象）
    | 'multiEnum' // 多选枚举下拉（options，值为数组）
    | 'radio' // 单选组（enums）
    | 'switch' // 开关
    | 'date' // 日期选择
    | 'datetime' // 日期时间选择
    | 'time' // 时间选择
    | 'monaco' // Monaco 代码编辑器
    | 'tags' // 标签输入器（el-input-tag，字符串数组）
    | 'divider' // 分隔标题（非字段，仅渲染 el-divider + label）
    | 'group' // 分组容器（非字段，标题 + 可选描述 + 带边框容器包裹后续字段，直到下一个 group）
    | 'custom'; // 自定义内容插槽（插槽名为 slot ?? prop）

/** 表单数据对象（动态字段，值类型由控件决定） */
export type AutoFormData = Record<string, any>;

export interface AutoFormSelectOption {
    value: string | number | boolean;
    label: string;
    /**
     * 标签按原文展示，不走 i18n
     *
     * 选项标签默认是 i18n key（全站约定）。但有些选项的取值本身就是技术标识或用户数据
     * （注册表键、账号名），它们只是恰好长得像 key：走 $t() 会在撞上同名 key 时被静默
     * 换成不相干的译文（如对象种类 db.table 被翻成「表」，而同一下拉里的 db.column 仍是原文），
     * 声明 raw 后这些选项一律按原值展示。
     */
    raw?: boolean;
    /** 选项禁用（如联动约束：某选项在特定表单值下不可选） */
    disabled?: boolean;
    /**
     * 选项前缀图标名（如数据库引擎/协议图标）
     *
     * 图标由使用方按选项值从自己的注册表解析后填入（如资源子类型吃方言注册表），AutoForm 不认识具体领域；
     * 缺省不渲染图标位。与列表同一取源时两处形状自然一致。
     */
    icon?: string;
    /** 图标颜色（品牌色）；缺省继承当前文字色 */
    iconColor?: string;
}

// ── 字段配置 ────────────────────────────────────────────────────

/**
 * 选项配置切片（select / enum / radio 家族共用）
 *
 * 将选项来源、多选、剔除、选项级禁用等"选项类字段"专属概念
 * 从 AutoFormItem 公共属性中分离为独立接口，职责边界清晰：
 * - 新增选项相关配置项时仅改本接口，不污染公共字段属性
 * - JSON Schema 编译层 / 家族组件可直接消费此切片
 */
export interface AutoFormOptionConfig {
    /** 选项：静态数组或异步加载函数（函数入参为当前表单值，值变化时自动重新加载） */
    options?: AutoFormSelectOption[] | ((form: AutoFormData) => Promise<AutoFormSelectOption[]>);
    /** 枚举对象或枚举子集数组（type='enum' 时使用，数组仅渲染传入的枚举项） */
    enums?: Record<string, EnumValue> | EnumValue[];
    /** 是否多选（select / enum / multiEnum 类型） */
    multiple?: boolean;
    /** 从选项中剔除的值（如按场景隐藏某类凭证类型） */
    excludeValues?: unknown[];
    /** 选项级禁用（返回 true 时该选项不可选，用于选项联动约束） */
    optionDisabled?: (value: unknown, form: AutoFormData) => boolean;
}

/**
 * 字段配置（公共属性）
 *
 * 描述所有字段类型共享的通用属性：标识、标签、校验、显隐、布局等。
 * 类型专属属性（如选项配置、文本域行数、数字范围等）通过交叉类型组合。
 */
interface AutoFormItemBase {
    /** 字段名（divider 类型可省略） */
    prop?: string;

    /** 标签文本 i18n key（divider/group 类型时为分隔标题/分组标题） */
    label?: string;

    /** 标签按原文展示，不走 i18n（自定义属性名是用户原文，可能含点号被误当 key 路径） */
    rawLabel?: boolean;

    /** 共享特殊控件名（由业务侧控件注册表映射为组件，如 tlsMaterial / machineSelector） */
    control?: string;

    /** 标签 i18n 插值参数（如提示可用资源量的动态文案） */
    labelParams?: Record<string, unknown>;

    /** 控件类型，默认 'input' */
    type?: AutoFormItemType;

    /** 占位文本 i18n key（缺省时根据类型自动生成 请输入/请选择{label}） */
    placeholder?: string;

    /** 帮助提示 i18n key 或 key 数组（多行，显示在标签旁的 tooltip 图标） */
    tooltip?: string | string[];

    /** 辅助说明 i18n key（显示在控件下方） */
    description?: string;

    /** 分组描述 i18n key（type='group' 时显示在分组标题下方） */
    groupDescription?: string;

    /** 是否必填（自动生成 requiredInput / requiredSelect 校验规则；支持根据表单值动态计算） */
    required?: boolean | ((form: AutoFormData) => boolean);

    /** 额外的校验规则（与 required 生成的规则合并，经适配层翻译为 UI 框架规则格式） */
    rules?: AutoFormItemRule | AutoFormItemRule[];

    /** 自定义校验函数（rules 无法满足的复杂逻辑）：返回 true 通过，false/string（错误提示 i18n key）不通过；
     *  也可返回 Promise 做异步校验（如远程重名/连通性检查），resolve 同步语义，reject 视为不通过（字段默认文案） */
    validate?: (value: unknown, form: AutoFormData) => boolean | string | Promise<boolean | string>;

    /** 字段默认值（buildDefaultForm 构建新表单时使用） */
    defaultValue?: unknown;

    /** 禁用（支持根据表单值动态计算） */
    disabled?: boolean | ((form: AutoFormData) => boolean);

    /** 只读（同 disabled 语义禁用控件，支持根据表单值动态计算） */
    readonly?: boolean | ((form: AutoFormData) => boolean);

    /** 隐藏：不渲染控件但保留字段值（如透传 tenant_id 等不展示的参数） */
    hidden?: boolean;

    /** 条件显隐：返回 false 时隐藏该字段（隐藏时不参与校验） */
    when?: (form: AutoFormData) => boolean;

    /** 栅格跨度（以 24 栅格为抽象单位，由适配层 ui/adapter 的 toGridSpan 映射到具体 UI 框架栅格；缺省时由 AutoForm cols 均分） */
    span?: number;

    // ── 控件专属配置 ──

    /** 文本域行数（默认 3，type='textarea' 时生效） */
    rows?: number;

    /** 数字最小值（type='number' 时生效） */
    min?: number;
    /** 数字最大值（type='number' 时生效） */
    max?: number;

    /** 输入框前缀文本（如 '¥'、'http://'，type='input'/'number' 时生效） */
    prefix?: string;
    /** 输入框后缀文本（如 'ms'、'次/天'，type='input'/'number' 时生效） */
    suffix?: string;

    /** 自定义插槽名（缺省使用 prop 作为插槽名，type='custom' 时生效） */
    slot?: string;

    /** 填满宿主剩余高度（仅 custom 插槽；宿主 drawer 需同时开启 fillBody） */
    fill?: boolean;

    /** 透传给底层控件的额外属性（如 monaco 的 language/height、switch 的 active-value 等） */
    props?: Record<string, unknown>;

    /** 值变化回调：用于字段联动（修改 form 中其他字段值等） */
    onChange?: (value: unknown, form: AutoFormData) => void;
}

/**
 * 表单字段配置（完整描述）
 *
 * 公共属性（AutoFormItemBase）与选项配置切片（AutoFormOptionConfig）的交叉类型。
 * 调用方以扁平对象声明，无需区分 base 与 option 层：
 *
 * @example
 * { prop: 'type', type: 'select', label: '凭证类型', options: [...], excludeValues: ['ssh'] }
 */
export type AutoFormItem = AutoFormItemBase & AutoFormOptionConfig;

/**
 * 字段配置的「业务表单视图」
 *
 * AutoFormItem 的表单级回调（必填/禁用/只读/显隐/联动/校验/选项级禁用/异步选项）形参是通用表单袋，
 * 页面若按 AutoFormItem[] 声明，回调里就得把袋断言回业务表单类型才能读字段。
 * 本视图仅把这些回调的形参换成页面自己的表单类型，其余属性与 AutoFormItem 完全一致。
 */
export type AutoFormItemOf<TForm extends AutoFormData> = Omit<
    AutoFormItem,
    'required' | 'disabled' | 'readonly' | 'when' | 'onChange' | 'validate' | 'optionDisabled' | 'options'
> & {
    /** 是否必填（按业务表单值动态计算） */
    required?: boolean | ((form: TForm) => boolean);

    /** 禁用（按业务表单值动态计算） */
    disabled?: boolean | ((form: TForm) => boolean);

    /** 只读（同 disabled 语义禁用控件，按业务表单值动态计算） */
    readonly?: boolean | ((form: TForm) => boolean);

    /** 条件显隐：返回 false 时隐藏该字段（隐藏时不参与校验） */
    when?: (form: TForm) => boolean;

    /** 值变化回调：联动写回的其他字段直接是业务表单属性 */
    onChange?: (value: unknown, form: TForm) => void;

    /** 自定义校验函数（语义同 AutoFormItem.validate，可读取业务表单其他字段） */
    validate?: (value: unknown, form: TForm) => boolean | string | Promise<boolean | string>;

    /** 选项级禁用（按业务表单值判定该选项是否不可选） */
    optionDisabled?: (value: unknown, form: TForm) => boolean;

    /** 选项：静态数组或异步加载函数（入参为业务表单值） */
    options?: AutoFormSelectOption[] | ((form: TForm) => Promise<AutoFormSelectOption[]>);
};

/**
 * 声明页面字段：回调形参拿到业务表单类型，产物仍是 AutoFormItem[]（宿主契约不变）
 *
 * 为什么不是把 TForm 泛型加到 AutoFormItem 上：表单级回调的 form 处于逆变位置，
 * AutoFormItemOf<MachineForm>[] 无法赋给 AutoFormItem[]（实测 TS2322），泛型化会逼所有
 * 声明点显式标泛型；类型在本函数这一处单向还原为契约类型（运行时是同一批字段配置对象）。
 *
 * @example
 * ```ts
 * const items = defineFormItems<MachineForm>([
 *     { prop: 'port', type: 'number', when: (form) => form.protocol !== 0 },
 * ]);
 * ```
 */
export const defineFormItems = <TForm extends AutoFormData>(items: AutoFormItemOf<TForm>[]): AutoFormItem[] => items as AutoFormItem[];

// ── 控件类型注册表（新增控件类型的“类型知识”单一出处） ──────

/**
 * 控件类型能力描述
 *
 * 新增 AutoFormItemType 联合成员时：在 fields/ 下新增（或扩展）家族组件后，
 * 同步在本表登记能力位并在 AutoFormControl.FIELD_MAP 注册组件映射，
 * isSelectPromptItem / JSON 编译白名单即自动生效，无需再散点修改多处判断。
 */
export interface ControlDescriptor {
    /** 提示语风格：true 生成"请选择{label}"（下拉/日期等选择式控件），false 生成"请输入{label}"（输入式控件） */
    selectPrompt: boolean;
    /** 允许 JSON Schema 下发（无需插槽 / enums 函数对象即可纯 JSON 表达；radio 需 enums，暂不开放） */
    jsonCompilable: boolean;
}

export const CONTROL_REGISTRY: Record<AutoFormItemType, ControlDescriptor> = {
    input: { selectPrompt: false, jsonCompilable: true },
    password: { selectPrompt: false, jsonCompilable: true },
    number: { selectPrompt: false, jsonCompilable: true },
    textarea: { selectPrompt: false, jsonCompilable: true },
    select: { selectPrompt: true, jsonCompilable: true },
    enum: { selectPrompt: true, jsonCompilable: false },
    multiEnum: { selectPrompt: true, jsonCompilable: false },
    radio: { selectPrompt: true, jsonCompilable: false },
    switch: { selectPrompt: false, jsonCompilable: true },
    date: { selectPrompt: true, jsonCompilable: true },
    datetime: { selectPrompt: true, jsonCompilable: true },
    time: { selectPrompt: true, jsonCompilable: true },
    monaco: { selectPrompt: false, jsonCompilable: true },
    tags: { selectPrompt: false, jsonCompilable: true },
    divider: { selectPrompt: false, jsonCompilable: true },
    group: { selectPrompt: false, jsonCompilable: true },
    custom: { selectPrompt: false, jsonCompilable: false },
};

// ── 工具函数与类型守卫 ────────────────────────────────────────────

/** 判断字段提示语风格是否为"请选择{label}"（下拉/日期等选择式控件返回 true，输入式控件返回 false） */
export const isSelectPromptItem = (item: AutoFormItem): boolean => {
    return CONTROL_REGISTRY[item.type ?? 'input'].selectPrompt;
};

// ── 对外契约与 Tab 分组布局 ────────────────────────────────────

/**
 * AutoForm 对外暴露的方法契约
 *
 * 业务侧用 useTemplateRef<AutoFormInstance>('xxxFormRef') 统一声明表单 ref，
 * 避免各调用点手写结构体类型在契约变更时多处漂移。
 */
export interface AutoFormInstance {
    /** 触发全量校验（校验失败时 reject） */
    validate: (...args: unknown[]) => Promise<unknown>;
    /** 触发指定字段校验（缺省全部字段），向导式分步场景只校验当前步字段；底层实现不支持时为 undefined */
    validateField?: (props?: string | string[]) => Promise<unknown>;
    /** 重置字段到初始值并清除校验状态 */
    resetFields: () => void;
    /** 清除校验状态 */
    clearValidate: () => void;
    /** 触发统一提交流程（校验 → confirmApi/onConfirm → 成功提示 → submitted → 关闭），仅 Dialog/Drawer 宿主暴露，供 #footer 自定义确认按钮使用 */
    submit?: () => Promise<void>;
    /** 是否处于提交流程中（含校验期与提交请求期），仅 Dialog/Drawer 宿主暴露，供 #footer 自定义确认按钮 loading */
    submitting?: boolean;
}

/**
 * Tab 页签配置（TabConfig）
 *
 * 用于 AutoForm / AutoFormDialog / AutoFormDrawer 的 tabs prop，将字段按页签分组渲染。
 * 所有 Tab 共享同一表单数据与校验（非懒渲染，未激活 Tab 的字段同样参与校验）。
 */
export interface AutoFormTab {
    /** Tab 唯一标识 */
    name: string;

    /** Tab 显示标签 i18n key */
    label: string;

    /** Tab 图标名（SvgIcon，可选） */
    icon?: string;

    /** Tab 禁用（支持根据表单值动态计算，如向导式步骤前置条件） */
    disabled?: boolean | ((form: AutoFormData) => boolean);

    /** 该 Tab 下的字段配置 */
    items: AutoFormItem[];

    /** 该 Tab 内容填满宿主剩余高度（宿主 drawer 需同时开启 fillBody） */
    fill?: boolean;
}

// ── 嵌套路径读写（prop 支持点分路径，如 'extra.qywxUserId'） ──

/** 按点分路径读取嵌套值，中间节点不存在时返回 undefined */
export const getNestedValue = (obj: AutoFormData, path: string): unknown => {
    // 累加器声明为可读下一层的表单形（而非 unknown），故无需每次索引前再断言一次
    return path.split('.').reduce<AutoFormData | undefined>((cur, key) => (cur == null ? undefined : cur[key]), obj);
};

/** 按点分路径写入嵌套值，中间节点不存在时自动创建空对象 */
export const setNestedValue = (obj: AutoFormData, path: string, value: unknown): void => {
    const keys = path.split('.');
    let cur = obj;
    for (let i = 0; i < keys.length - 1; i++) {
        const key = keys[i];
        if (typeof cur[key] !== 'object' || cur[key] === null) {
            cur[key] = {};
        }
        cur = cur[key];
    }
    cur[keys[keys.length - 1]] = value;
};

/** 判断 prop 是否为嵌套路径（含点分符） */
export const isNestedPath = (prop: string | undefined): boolean => !!prop?.includes('.');

/**
 * 取开关字段的关闭态值（兼容 props 驼峰与 kebab 两种写法），未声明则为布尔 false
 */
export const switchInactiveValue = (item: AutoFormItem): unknown => item.props?.inactiveValue ?? item.props?.['inactive-value'] ?? false;

/**
 * 取开关字段的开启态值（兼容 props 驼峰与 kebab 两种写法），未声明则为布尔 true
 */
export const switchActiveValue = (item: AutoFormItem): unknown => item.props?.activeValue ?? item.props?.['active-value'] ?? true;

/**
 * 根据字段配置构建默认表单数据（应用各字段 defaultValue）
 *
 * 用于新增场景初始化表单，编辑场景直接使用回填数据。
 */
export const buildDefaultForm = (items: AutoFormItem[]): AutoFormData => {
    const form: AutoFormData = {};
    for (const item of items) {
        if (!item.prop) {
            continue;
        }
        if (item.defaultValue !== undefined) {
            setNestedValue(form, item.prop, item.defaultValue);
        } else if (item.multiple) {
            // 多选控件缺省值为数组，避免 undefined 传入 el-select multiple 产生异常
            setNestedValue(form, item.prop, []);
        } else if (item.type === 'switch') {
            // 开关缺省值为关闭态：el-switch 挂载时 model-value 必须是 active/inactive 值之一，
            // undefined 会报 model-value must be active-value or inactive-value 并被强制置为 inactiveValue
            setNestedValue(form, item.prop, switchInactiveValue(item));
        }
    }
    return form;
};
