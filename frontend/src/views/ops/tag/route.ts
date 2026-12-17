export default {
    TagTreeList: () => import('@/views/ops/tag/TagTreeList.vue'),
    TeamList: () => import('@/views/ops/tag/TeamList.vue'),
    AuthCertList: () => import('@/views/ops/tag/AuthCertList.vue'),
    // 授权策略与资源树/团队同属「资源」目录：源码目录与菜单归属对齐，避免菜单在资源下、代码在系统下
    AccessPolicyList: () => import('@/views/ops/tag/access-policy/AccessPolicyList.vue'),
};
