import EnumValue from './Enum';
import { RESOURCE_TYPE_META, RESOURCE_TYPE_META_BY_VALUE, type ResourceTypeMeta } from './resourceTypes.generated';
// element plus 自带国际化
import zhcnLocale from 'element-plus/es/locale/lang/zh-cn';
import enLocale from 'element-plus/es/locale/lang/en';

// i18n
export const I18nEnum = {
    ZhCn: EnumValue.of('zh-cn', '简体中文').setExtra({ icon: 'icon layout/cn', el: zhcnLocale }),
    En: EnumValue.of('en', 'English').setExtra({ icon: 'icon layout/en', el: enLocale }),
};

export const LinkTypeEnum = {
    Iframes: EnumValue.of(1, 'iframes'),
    Link: EnumValue.of(2, 'link'),
};

// 资源类型
//
// 真源是后端 consts 中心元数据（server/internal/pkg/consts/resource_type_manifest.go），
// 由 `go run ./cmd/contractgen` 生成 resourceTypes.generated.ts；这里只把元数据包装成
// EnumValue，不再手写数值/文案键/图标/配色（新增类型改后端 manifest 一处即可）。
const enumValueFromMeta = (meta: ResourceTypeMeta): EnumValue<number> => {
    const value = EnumValue.of(meta.value, meta.labelKey);
    const extra: Record<string, string> = {};
    if (meta.icon) {
        extra.icon = meta.icon;
    }
    if (meta.iconColor) {
        extra.iconColor = meta.iconColor;
    }
    if (Object.keys(extra).length) {
        value.setExtra(extra);
    }
    if (meta.tagType) {
        value.setTagType(meta.tagType);
    }
    return value;
};

const metaByValue = (value: number): ResourceTypeMeta => {
    const meta = RESOURCE_TYPE_META_BY_VALUE[value];
    if (!meta) {
        throw new Error(`[resource] 资源类型 ${value} 未在中心元数据登记`);
    }
    return meta;
};

const buildResourceTypeEnum = (): Record<string, EnumValue<number>> => {
    const out: Record<string, EnumValue<number>> = {};
    for (const meta of RESOURCE_TYPE_META) {
        if (meta.enumName) {
            out[meta.enumName] = enumValueFromMeta(meta);
        }
    }
    return out;
};

export interface ResourceTypeEnumMap {
    [key: string]: EnumValue<number>;
    Machine: EnumValue<number>;
    Db: EnumValue<number>;
    Redis: EnumValue<number>;
    Mongo: EnumValue<number>;
    AuthCert: EnumValue<number>;
    Es: EnumValue<number>;
    Container: EnumValue<number>;
    MqKafka: EnumValue<number>;
    Milvus: EnumValue<number>;
}

export const ResourceTypeEnum: ResourceTypeEnumMap = buildResourceTypeEnum() as unknown as ResourceTypeEnumMap;

// 标签关联的资源类型（8 类资源主体复用 ResourceTypeEnum；凭证/标签/库名是标签树节点类型）
export const TagResourceTypeEnum = {
    PublicAuthCert: EnumValue.of(-2, 'tag.ac.publicAc').setExtra({ icon: 'Ticket' }),
    Tag: EnumValue.of(-1, 'tag.tag').setExtra({ icon: 'CollectionTag' }),

    Machine: ResourceTypeEnum.Machine,
    DbInstance: ResourceTypeEnum.Db,
    EsInstance: ResourceTypeEnum.Es,
    Redis: ResourceTypeEnum.Redis,
    Mongo: ResourceTypeEnum.Mongo,
    AuthCert: ResourceTypeEnum.AuthCert,
    Container: ResourceTypeEnum.Container,

    MqKafka: ResourceTypeEnum.MqKafka,

    Milvus: ResourceTypeEnum.Milvus,

    Db: enumValueFromMeta(metaByValue(22)),
};

// 标签关联的资源类型路径
export const TagResourceTypePath = {
    MachineAuthCert: `${TagResourceTypeEnum.Machine.value}/${TagResourceTypeEnum.AuthCert.value}`,

    DbInstanceAuthCert: `${TagResourceTypeEnum.DbInstance.value}/${TagResourceTypeEnum.AuthCert.value}`,
    Db: `${TagResourceTypeEnum.DbInstance.value}/${TagResourceTypeEnum.AuthCert.value}/${TagResourceTypeEnum.Db.value}`,
    Es: `${TagResourceTypeEnum.EsInstance.value}/${TagResourceTypeEnum.AuthCert.value}`,
    MilvusAuthCert: `${TagResourceTypeEnum.Milvus.value}/${TagResourceTypeEnum.AuthCert.value}`,
};

// 消息子类型
export const MsgSubtypeEnum = {
    UserLogin: EnumValue.of('user.login', 'login.login').setExtra({
        notifyType: 'primary',
    }),

    MachineFileUploadSuccess: EnumValue.of('machine.file.upload.success', 'machine.fileUploadSuccess').setExtra({
        notifyType: 'success',
    }),
    MachineFileUploadFail: EnumValue.of('machine.file.upload.fail', 'machine.fileUploadFail').setExtra({
        notifyType: 'danger',
    }),

    DbDumpFail: EnumValue.of('db.dump.fail', 'db.dbDumpFail').setExtra({
        notifyType: 'danger',
    }),
    SqlScriptRunSuccess: EnumValue.of('db.sqlscript.run.success', 'db.sqlScriptRunSuccess').setExtra({
        notifyType: 'success',
    }),
    SqlScriptRunFail: EnumValue.of('db.sqlscript.run.fail', 'db.sqlScriptRunFail').setExtra({
        notifyType: 'danger',
    }),
    DbTaskRunFail: EnumValue.of('db.task.run.fail', 'db.dbTaskRunFail').setExtra({
        notifyType: 'danger',
    }),
    DbSchemaDrift: EnumValue.of('db.schema.drift', 'db.schemaDrift').setExtra({
        notifyType: 'warning',
    }),

    FlowUserTaskTodo: EnumValue.of('flow.usertask.todo', 'flow.todoTask').setExtra({
        notifyType: 'primary',
    }),
};
