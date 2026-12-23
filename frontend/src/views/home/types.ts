/**
 * 快捷动作项：直达常用动作（创建资源走就地抽屉，其余跳菜单路由），按权限码/菜单授权控制显隐。
 *
 * 资源列表页不再是独立菜单路由（挂在「我的资源」页内），所以「新建资源」由首页直接打开统一
 * 资源编辑抽屉（新增态可在抽屉内切换资源类型），不再按类型各摆一个入口
 */
export interface QuickActionItem {
    key: string;
    icon: string;
    tone: 'primary' | 'success' | 'warning' | 'danger';
    titleKey: string;
    descKey: string;
    /** dialog：首页就地打开统一创建抽屉；route：跳转已注册菜单路由 */
    mode: 'dialog' | 'route';
    /** mode=route 时的目标路由名 */
    routeName?: string;
    /** 目标页消费的创建意图 query（如 { intent: 'create' }） */
    query?: Record<string, string>;
    /** 权限码集合（任一命中即可见）：没有对应权限就说明做不了这个动作，入口直接不渲染 */
    permissions: string[];
    /** 菜单授权 code 集合（任一命中即可见）：用于只有菜单授权、缺独立入口基础码的角色 */
    menuCodes?: string[];
}
