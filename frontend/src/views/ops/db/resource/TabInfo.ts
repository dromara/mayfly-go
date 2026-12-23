import { DbInst } from '../db';

export enum TabType {
    /**
     * 表数据
     */
    TableData,

    /**
     * 查询框
     */
    Query,

    /**
     * 表操作
     */
    TablesOp,

    /**
     * 活动会话
     */
    Session,
}

/**
 * tab 参数信息（getNowDbInfo 返回的实例信息 + 各 tab 类型附加字段）
 */
export interface TabParams {
    tagPath: string;
    /** 数据库资源 code（t_db.code） */
    code: string;
    name: string;
    type: string;
    host: string;
    dbName: string;
    /** 表数据tab: 表名 */
    table?: string;
    /** 查询tab: sql模板名 */
    sqlName?: string;
    /** 表操作tab: 库名 */
    db?: string;
    /** 查询tab: 该实例所有库名 */
    dbs?: string[];
    [key: string]: unknown;
}

/**
 * tab 组件 ref（各子组件通过 defineExpose 暴露的方法集合）
 */
export interface TabComponentRef {
    /** 激活当前tab（DbTableDataOp/DbSqlEditor 暴露） */
    active?: () => void;
    [key: string]: unknown;
}

export class TabInfo {
    label: string;

    /** 悬浮提示全文（表名 | 表备注）；缺省回落到 label */
    title?: string;

    /**
     * tab唯一key。与name都一致
     */
    key: string;

    /**
     * 菜单树节点key
     */
    treeNodeKey: string;

    /**
     * 数据库资源 code（t_db.code）
     */
    dbCode: string;

    /**
     * 库名
     */
    db: string = '';

    /**
     * tab 类型
     */
    type: TabType;

    /**
     * tab需要的其他信息
     */
    params: TabParams;

    /**
     * 组件ref
     */
    componentRef: TabComponentRef | null = null;

    /**
     * 编辑器实例唯一标识（monaco model.uri.toString()），用于 SQL 补全按编辑器路由
     */
    editorUri?: string;

    /**
     * 查询页签是否有未保存的 SQL 内容（由 DbSqlEditor 上报）。
     *
     * 两个消费点：页签标签上的未保存小圆点、关闭前确认（含批量关闭只问一次）。
     */
    dirty?: boolean;

    /** 本 tab 所属的数据库资源实例 */
    getNowDbInst() {
        return DbInst.getInst(this.dbCode);
    }
}
