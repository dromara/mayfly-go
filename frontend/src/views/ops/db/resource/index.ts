/**
 * DB 资源树 - 模块入口
 * 命令注册 → commands.ts，贡献者注册 → contributors.ts
 * 共享常量与辅助函数 → helpers.ts（避免循环依赖）
 */
import { ResourceTypeEnum, TagResourceTypeEnum } from '@/common/commonEnum';
import { Msg } from '@/hooks/useI18n';
import { defineResourceConfig } from '@/views/ops/resource';
import { buildCodePath } from '@/views/ops/tag/codePath';
import type { ResourceAction, ResourceTarget } from '@/views/ops/resource';
import type { ResourceVO } from '@/views/ops/resource';
import { dbApi } from '../api';
import type { Db } from '../types';
import { openDbManage } from './dbManage';
import { getDbDialectMap } from '../dialect';
import { registerVariantIconResolver } from '@/views/ops/resource';

// 引擎图标的单一真源是方言注册表（与实例列表、统一列表地址列同形）：按「数据库类型」向资源基层贡献一份解析器，
// 子类型下拉（筛选条/编辑表单）与地址列因此不可能分叉；按类型登记也避免其它资源的同名值串图标
registerVariantIconResolver(ResourceTypeEnum.Db.value, (variant) => getDbDialectMap().get(variant)?.getInfo().icon || undefined);

// 副作用导入：注册命令与贡献者
import './commands';
import './contributors';

/** 同一行的库记录只取一次：needs 弹选与 handler 执行共用，避免选完再打一遍接口 */
const dbRecords = new WeakMap<ResourceVO, Promise<Db[]>>();

const loadDbRecords = (row: ResourceVO): Promise<Db[]> => {
    let task = dbRecords.get(row);
    if (!task) {
        task = dbApi.dbs
            .request({ instanceCode: row.code, pageNum: 1, pageSize: 50 }, { silentError: true })
            .then((res) => res.list ?? [])
            .catch(() => []);
        dbRecords.set(row, task);
    }
    return task;
};

/**
 * 库记录候选：一个实例常登记多个库，且各自绑不同凭证（只读号 / 写账号），
 * 数据操作必须落到用户选的那一条，不能静默取第一条。
 *
 * codePath 由「实例路径 + 5|凭证 + 22|库记录」拼出（与后端标签路径同串，实测一致），
 * 因此跳转能直接定位并展开到库记录节点，而不是停在实例层。
 */
const dbRecordTargets = async (row: ResourceVO): Promise<ResourceTarget[]> => {
    const instPath = row.tags?.[0] ?? '';
    const list = await loadDbRecords(row);
    return list.map((d) => ({
        value: d.code,
        // 凭证段与库记录段都是 tag 资源，交给 buildCodePath 单点拼装（段顺序与分隔符只有一处真源）
        codePath: buildCodePath(instPath, [
            { type: TagResourceTypeEnum.AuthCert.value, code: d.authCertCode ?? '' },
            { type: TagResourceTypeEnum.Db.value, code: d.code },
        ]),
    }));
};

/**
 * 从资源列表行进入数据库数据操作工作区。
 *
 * 统一资源管理列表管理的是数据库实例（t_resource type=2），而数据操作以库记录
 * （t_db.code）与物理库名为目标：动作只负责「跳转并定位到库记录节点」，
 * 物理库的展开与 SQL 编辑器由工作区树上的库记录上下文继续操作（列表页不为此实时连库）。
 */

const dbRowActions: ResourceAction[] = [
    {
        key: 'dbDataOp',
        labelKey: 'resource.dataOp',
        perm: 'db:exec',
        needs: dbRecordTargets,
        // 只声明 needs/scope 不写 handler：动作即「跳转 + 定位到目标库记录节点」；
        // 取物理库名要实时连库，凭证坏了会在列表页直接报错，定位到节点后由工作区按需加载更稳妥
        scope: 'workspace',
    },
    // 库记录（实例下的数据库）配置入口：与树右键命令共用 dbManage 的同一实现
    {
        key: 'dbManage',
        labelKey: 'db.dbManage',
        perm: 'db:save',
        handler: ({ row }) => {
            if (row) {
                openDbManage(row.code, row.name);
            }
        },
    },
];

export default defineResourceConfig({
    order: 2,
    resourceType: ResourceTypeEnum.Db.value,
    list: {
        rowActions: dbRowActions,
    },
});
