/**
 * Mongo 模块的权限码常量。
 *
 * 字面值与后端 `mongodoc`（数据面分级）及 API 路由声明（导出）同源：
 * 各组件里再各写一份字符串，改权限时就会出现「界面按钮可见、接口 403」这种最难查的失配。
 *
 * 不含实例登记与删除：统一资源建模后实例 CRUD 走 /resources，后端按
 * resource:mongo:save / resource:mongo:del 校验；旧的 mongo:save / mongo:del 已无强制点。
 */
export const perms = {
    /** 集合与索引等结构变更 */
    ddlSave: 'mongo:ddl:save',
    ddlDel: 'mongo:ddl:del',
    /** 文档写入与删除 */
    dataSave: 'mongo:data:save',
    dataDel: 'mongo:data:del',
    /** 导出：把数据带走的路径，默认不授予公共角色 */
    dataExport: 'mongo:data:export',
} as const;
