import { useI18nPleaseInput, useI18nPleaseSelect } from '@/hooks/useI18n';
import { i18n } from '@/i18n';

/**
 * 表单验证规则
 * label: 支持 i18n key
 */
export const Rules = {
    requiredInput: (label: string = '', trigger: string[] = ['change', 'blur']) => {
        return {
            required: true,
            message: useI18nPleaseInput(label),
            trigger: trigger,
        };
    },

    requiredSelect: (label: string = '', trigger: string[] = ['change', 'blur']) => {
        return {
            required: true,
            message: useI18nPleaseSelect(label),
            trigger: trigger,
        };
    },

    accountUsername: {
        pattern: /^[a-zA-Z0-9_.@:-]{5,16}$/,
        // message 延迟求值：模块顶层求值会把文案固定在启动时的语言上，切换语言后不生效
        get message() {
            return i18n.global.t('system.account.usernamePatternErrMsg');
        },
        trigger: 'blur',
    },
    accountPassword: {
        pattern: /^(?=.*[A-Za-z])(?=.*\d)(?=.*[`~!@#$%^&*()_+<>?:"{},.\/\\;'[\]])[A-Za-z\d`~!@#$%^&*()_+<>?:"{},.\/\\;'[\]]{8,}$/,
        get message() {
            return i18n.global.t('login.passwordRuleTip');
        },
        trigger: 'blur',
    },

    resourceCode: {
        // 不能带 g 标志：带 g 的 RegExp.test 会推进 lastIndex，连续校验相同时会误判失败
        pattern: /^[a-zA-Z0-9_\-.:]{1,32}$/,
        get message() {
            return i18n.global.t('system.menu.resourceCodePatternErrMsg');
        },
        trigger: 'blur',
    },
};
