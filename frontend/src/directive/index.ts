import type { App } from 'vue';
import { authDirective } from './auth';

// 导出指令方法
export function directive(app: App) {
    // 用户权限指令
    authDirective(app);
}
