import { hasPerm } from '@/components/auth/auth';
import { onActivated, onMounted } from 'vue';
import { useRoute, useRouter } from 'vue-router';

/** 首页快捷动作与列表页之间的创建意图约定：路由 query `intent=create` */
export const CREATE_INTENT_KEY = 'intent';
export const CREATE_INTENT_VALUE = 'create';

/**
 * 列表页消费首页快捷动作带来的 `?intent=create`：权限满足时打开创建弹窗。
 *
 * keep-alive 下 onMounted 与 onActivated 在首次进入都会触发，按 query 是否已清掉防重；
 * 消费后立刻抹掉 query（保留 tagPath 等其它参数），此后从别的页签切回或刷新都不会重复弹窗。
 *
 * @param permission 打开创建表单所需的权限码（与列表页新增按钮同源）
 * @param openCreate 打开创建弹窗/抽屉
 */
export function useCreateIntent(permission: string, openCreate: () => void) {
    const route = useRoute();
    const router = useRouter();
    let consumed = false;

    const consume = () => {
        if (route.query[CREATE_INTENT_KEY] !== CREATE_INTENT_VALUE) {
            consumed = false;
            return;
        }
        if (consumed) {
            return;
        }
        consumed = true;
        // 不论权限是否满足都先消费掉意图，避免地址栏残留脏参数或被刷新重复触发
        const rest = { ...route.query };
        delete rest[CREATE_INTENT_KEY];
        // 导航完成后复位：keep-alive 页面之后再次从首页带着 intent 进入时仍能再次触发
        router
            .replace({ path: route.path, query: rest })
            .catch(() => undefined)
            .finally(() => {
                consumed = false;
            });
        if (!hasPerm(permission)) {
            return;
        }
        openCreate();
    };

    onMounted(consume);
    onActivated(consume);
}
