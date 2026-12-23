import { defineStore } from 'pinia';

/**
 * 路由缓存列表
 * @methods setCacheKeepAlive 设置要缓存的路由 names（开启 Tagsview）
 * @methods addCachedView 添加要缓存的路由 names（关闭 Tagsview）
 * @methods delCachedView 删除要缓存的路由 names（关闭 Tagsview）
 * @methods delOthersCachedViews 右键菜单`关闭其它`，删除要缓存的路由 names（关闭 Tagsview）
 * @methods delAllCachedViews 右键菜单`全部关闭`，删除要缓存的路由 names（关闭 Tagsview）
 */
export const useKeepALiveNames = defineStore('keepALiveNames', {
    state: (): KeepAliveNamesState => ({
        keepAliveNames: [],
        cachedViews: [],
    }),
    actions: {
        async setCacheKeepAlive(data: any) {
            this.keepAliveNames = data;
        },
        async addCachedView(view: any) {
            // 去重：同一页签被重复加入会让 keep-alive 缓存声明出现重复 name
            if (view?.isKeepAlive && view.name && !this.cachedViews.includes(view.name)) {
                this.cachedViews.push(view.name);
            }
        },
        async delCachedView(view: any) {
            if (!view?.name) return;
            this.cachedViews = this.cachedViews.filter((name: string) => name !== view.name);
        },
        async delOthersCachedViews(view: any) {
            if (view.isKeepAlive) this.cachedViews = [view.name];
            else this.cachedViews = [];
        },
        async delAllCachedViews() {
            this.cachedViews = [];
        },
    },
});
