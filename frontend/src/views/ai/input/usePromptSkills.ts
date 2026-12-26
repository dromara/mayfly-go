/**
 * usePromptSkills - 技能引用列表的唯一获取点（`/` 触发菜单数据源）
 *
 * 为什么单独一层：聊天输入框与表单里的提示词编辑器都要这份列表。各调一次接口会出现两个
 * 请求点与两份失败处理；模块级缓存 + 同刻去重后，接口签名变化只需改这里。
 *
 * 失败不写缓存（下次进入可重试），并静默降级为空列表——引用菜单空掉不该阻断输入本身。
 */
import { ref } from 'vue';
import { createCachedResource } from '@/common/utils/cachedResource';
import { aiApi } from '../api';
import type { SkillItem } from './types';

/** 全局共享技能列表：已挂载的输入框（含常驻 FAB 抽屉）随失效/重新拉取自动刷新 */
const sharedSkills = ref<SkillItem[]>([]);

const promptSkills = createCachedResource<SkillItem[]>({
    fetch: async () => (await aiApi.listSkills.request()) || [],
    onLoaded: (skills) => {
        sharedSkills.value = skills;
    },
    onError: (e) => {
        console.error('[ai] load skills failed:', e);
        return [];
    },
});

export function usePromptSkills() {
    /** 加载技能列表（已缓存则命中；结果由 createCachedResource 单点写入共享 ref） */
    const load = async () => {
        await promptSkills.load();
    };

    return { skills: sharedSkills, load };
}

/**
 * 失效技能缓存（技能新增/改名/删除后调用）。
 *
 * 必须是模块级函数而不是实例方法：缓存跨组件实例共享，而写入发生在插件管理页、
 * 消费发生在输入框，两者没有父子关系。不失效的表现是「刚编辑完技能，本会话内的 `/` 菜单
 * 永远读到旧列表」，刷新页面又正常，极难归因
 */
export function invalidatePromptSkills(): void {
    promptSkills.invalidate();
    // 主动刷新共享列表：常驻挂载的输入框不会重新 onMounted，不刷新就会一直用旧技能列表
    void promptSkills.load();
}
