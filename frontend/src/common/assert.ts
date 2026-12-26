import { i18n } from '@/i18n';
import { Msg } from '@/hooks/useI18n';

/**
 * 不符合业务断言错误
 */
class AssertError extends Error {
    constructor(message: string) {
        Msg.error(message);
        super(message);
        // 错误类名
        this.name = 'AssertError';
    }
}

/**
 * 断言表达式为true
 *
 * @param condition 条件表达式
 * @param msgOrI18nKey 错误消息 或者 i18n key
 */
export function isTrue(condition: boolean, msgOrI18nKey: string) {
    if (!condition) {
        throw new AssertError(i18n.global.t(msgOrI18nKey));
    }
}

/**
 * 断言不能为空值，即null,0,''等
 *
 * @param obj 对象1
 * @param msg 错误消息
 */
export function notBlank(obj: unknown, msg: string) {
    if (obj == null || obj == undefined || !obj) {
        throw new AssertError(msg);
    }
    if (Array.isArray(obj) && obj.length == 0) {
        throw new AssertError(msg);
    }
}

