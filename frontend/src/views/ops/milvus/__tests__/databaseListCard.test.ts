import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import type { IDatabase } from '../types';
import MilvusDatabaseListCard from '../components/MilvusDatabaseListCard.vue';
import RolesGrantPrivilege from '../components/RolesGrantPrivilege.vue';

const milvusApiMock = vi.hoisted(() => ({
    listDatabases: vi.fn(),
    getPrivilegeGroups: vi.fn(),
    describeRole: vi.fn(),
    listCollections: vi.fn(),
    updateRole: vi.fn(),
}));

vi.mock('../api', () => ({ milvusApi: milvusApiMock }));

const $t = (key: string) => key;
const databases: IDatabase[] = [
    { id: '1', name: 'default' },
    { id: '2', name: 'prod' },
];

describe('MilvusDatabaseListCard', () => {
    it('渲染全部库入口与数据库列表，标注已授权、高亮选中项并支持搜索过滤与选择', async () => {
        const wrapper = mount(MilvusDatabaseListCard, {
            props: {
                databases,
                selectedDatabase: 'prod',
                isAuthorized: (name: string) => name === 'default',
            },
            global: { mocks: { $t } },
        });

        expect(wrapper.text()).toContain('milvus.allDatabases (*)');
        expect(wrapper.text()).toContain('default');
        expect(wrapper.text()).toContain('prod');
        // 仅已授权的 default 挂 tag
        const tags = wrapper.findAll('.el-tag');
        expect(tags).toHaveLength(1);
        expect(tags[0].text()).toContain('milvus.authorized');

        const rows = wrapper.findAll('.db-row');
        expect(rows).toHaveLength(3);
        const selectedRow = rows.find((row) => row.text().includes('prod'));
        expect(selectedRow?.classes()).toContain('db-row-selected');
        const unselectedRow = rows.find((row) => row.text().includes('default'));
        expect(unselectedRow?.classes()).not.toContain('db-row-selected');

        await rows[0].trigger('click');
        await rows[1].trigger('click');
        expect(wrapper.emitted('select')).toEqual([['*'], ['default']]);

        const input = wrapper.find('input');
        await input.setValue('pro');
        expect(wrapper.text()).toContain('prod');
        expect(wrapper.text()).not.toContain('default');
    });
});

describe('RolesGrantPrivilege 数据库范围卡', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        milvusApiMock.getPrivilegeGroups.mockResolvedValue([]);
        milvusApiMock.listDatabases.mockResolvedValue(databases);
        milvusApiMock.describeRole.mockResolvedValue({ Privileges: [] });
        milvusApiMock.listCollections.mockResolvedValue([]);
    });

    const mountAndOpen = async () => {
        const wrapper = mount(RolesGrantPrivilege, {
            props: { milvusCode: 'milvus-code' },
            global: { mocks: { $t } },
        });
        const vm = wrapper.vm as unknown as { handleGrantPrivilege: (row: { roleName: string }) => Promise<void> };
        await vm.handleGrantPrivilege({ roleName: 'reader' });
        await flushPromises();
        return wrapper;
    };

    const pickRadio = async (wrapper: Awaited<ReturnType<typeof mountAndOpen>>, labelKey: string) => {
        const radio = wrapper.findAll('.el-radio').find((item) => item.text().trim() === labelKey);
        expect(radio, `缺少单选项 ${labelKey}`).toBeDefined();
        await radio!.find('input').setValue(true);
        await flushPromises();
    };

    it('数据库权限只渲染单列数据库卡，集合/具体权限渲染左右分栏并联动加载 Collection', async () => {
        const wrapper = await mountAndOpen();
        // 默认 cluster 权限组页签不渲染数据库范围卡
        expect(wrapper.findAllComponents(MilvusDatabaseListCard)).toHaveLength(0);

        await pickRadio(wrapper, 'milvus.databasePrivilege');
        let cards = wrapper.findAllComponents(MilvusDatabaseListCard);
        expect(cards).toHaveLength(1);
        expect(cards[0].props('span')).toBe(24);
        expect(cards[0].props('selectedDatabase')).toBe('*');
        expect(cards[0].text()).toContain('prod');

        await pickRadio(wrapper, 'milvus.collectionPrivilege');
        cards = wrapper.findAllComponents(MilvusDatabaseListCard);
        expect(cards).toHaveLength(1);
        expect(cards[0].props('span')).toBe(12);
        expect(wrapper.text()).toContain('milvus.collectionManagement');

        const prodRow = cards[0].findAll('.db-row').find((row) => row.text().includes('prod'));
        await prodRow!.trigger('click');
        await flushPromises();
        expect(wrapper.findAllComponents(MilvusDatabaseListCard)[0].props('selectedDatabase')).toBe('prod');
        expect(milvusApiMock.listCollections).toHaveBeenCalledWith('milvus-code', 'prod');
    });
});
