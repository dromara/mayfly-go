/** 首页就地打开的创建抽屉种类（与资源列表页用同一个编辑组件） */
export type QuickActionDialog = 'machine' | 'dbInstance';

/**
 * 快捷动作项：直达常用创建动作（而非重复菜单导航），按权限码控制显隐。
 *
 * 资源列表页不再是独立菜单路由（挂在「我的资源」页内），所以新建机器/数据库
 * 由首页直接打开对应的编辑抽屉；发起流程等有菜单路由的动作仍走路由跳转 + intent
 */
export interface QuickActionItem {
    key: string;
    icon: string;
    tone: 'primary' | 'success' | 'warning' | 'danger';
    titleKey: string;
    descKey: string;
    /** dialog：首页就地打开创建抽屉；route：跳转已注册菜单路由 */
    mode: 'dialog' | 'route';
    /** mode=dialog 时的抽屉种类 */
    dialog?: QuickActionDialog;
    /** mode=route 时的目标路由名 */
    routeName?: string;
    /** 目标页消费的创建意图 query（如 { intent: 'create' }） */
    query?: Record<string, string>;
    /** 权限码：没有该码就不展示，避免按钮可见、点击无权或跳不过去 */
    permission: string;
}
