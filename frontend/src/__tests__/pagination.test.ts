import { describe, expect, it, vi } from 'vitest';
import { mount } from '@vue/test-utils';
import { createPinia } from 'pinia';
import ElementPlus, { ElPagination } from 'element-plus';
import { defineComponent, ref } from 'vue';

vi.mock('@/common/utils/storage', () => ({
    getThemeConfig: vi.fn(() => null),
    removeLocal: vi.fn(),
}));
vi.mock('@/common/sysconfig', () => ({
    getServerConf: vi.fn(async () => ({})),
    getSysStyleConfig: vi.fn(async () => ({})),
}));

import Pagination from '@/components/pagination/index.vue';

/** 用真实 v-model 宿主挂载，模拟父组件把 pageSize 改成更大的值 */
function mountPagination(initialSize: number) {
    const Host = defineComponent({
        components: { Pagination },
        setup() {
            const pageNum = ref(1);
            const pageSize = ref(initialSize);
            return { pageNum, pageSize };
        },
        template: '<Pagination v-model:page-num="pageNum" v-model:page-size="pageSize" :total="120" />',
    });
    return mount(Host, { global: { plugins: [ElementPlus, createPinia()] } });
}

describe('统一分页每页条数选项', () => {
    it('每页条数调大后选项仍以初始值为基准，可以选回原值', async () => {
        const wrapper = mountPagination(10);
        const pagination = () => wrapper.findComponent(ElPagination);
        expect(pagination().props('pageSizes')).toEqual([10, 20, 30, 40, 50]);

        pagination().vm.$emit('update:page-size', 20);
        await wrapper.vm.$nextTick();
        expect((wrapper.vm as unknown as { pageSize: number }).pageSize).toBe(20);
        // 选项不能整体右移成 20..100，否则用户回不到每页 10 条
        expect(pagination().props('pageSizes')).toEqual([10, 20, 30, 40, 50]);
    });

    it('外部设置了非倍数条数时仍保证当前值在可选项里', async () => {
        const wrapper = mountPagination(10);
        const pagination = wrapper.findComponent(ElPagination);
        (wrapper.vm as unknown as { pageSize: number }).pageSize = 25;
        await wrapper.vm.$nextTick();
        expect(pagination.props('pageSizes')).toEqual([10, 20, 25, 30, 40, 50]);
    });
});
