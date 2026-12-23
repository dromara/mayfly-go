import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import zhRedis from '@/i18n/zh-cn/redis';

const { infoRequest } = vi.hoisted(() => ({
    infoRequest: vi.fn(),
}));

vi.mock('../api', () => ({
    redisApi: { redisInfo: { request: infoRequest } },
}));
// ECharts 真实组件需要 canvas/ResizeObserver，_INFO 弹窗测试只关心数据接线与表格行
vi.mock('@/components/echarts/ECharts.vue', () => ({
    default: { name: 'ECharts', props: ['option', 'height', 'width'], template: '<div class="echarts-stub" />' },
}));

import Info from '../Info.vue';

const i18n = () =>
    createI18n({
        legacy: false,
        locale: 'zh-cn',
        messages: { 'zh-cn': { ...zhRedis, machine: { memory: '内存' } } },
    });

const mountInfo = (props: { code: string; host?: string; title?: string; visible: boolean }) =>
    mount(Info, {
        props,
        global: { plugins: [i18n()] },
    });

beforeEach(() => {
    vi.clearAllMocks();
});

describe('Redis INFO 弹窗', () => {
    it('挂载即可见时按 code/host 拉取全量 INFO 并渲染分段与 keyspace 行', async () => {
        infoRequest.mockResolvedValue({
            Server: {
                redis_version: '7.2.4',
                tcp_port: '6379',
                process_id: '12345',
                redis_mode: 'standalone',
                os: 'Linux 6.1',
                uptime_in_days: '5',
                executable: '/usr/bin/redis-server',
                config_file: '/etc/redis/redis.conf',
            },
            Memory: { used_memory: '1048576', maxmemory: '0', total_system_memory: '8388608' },
            Keyspace: { db0: 'keys=5,expires=1,avg_ttl=0' },
            Cluster: { cluster_enabled: '0', databases: '16', nodecount: '1' },
            Clients: { connected_clients: '3', blocked_clients: '0' },
            CPU: { used_cpu_sys: '1.20', used_cpu_user: '3.40', used_cpu_sys_children: '0.10', used_cpu_user_children: '0.20' },
            Stats: {
                total_commands_processed: '100',
                instantaneous_ops_per_sec: '2',
                expired_keys: '7',
                total_net_input_bytes: '1024',
                total_net_output_bytes: '2048',
            },
            Persistence: { aof_enabled: '1', loading: '0' },
        });

        const wrapper = mountInfo({ code: 'r1', host: '127.0.0.1:6379', title: '本地 => 127.0.0.1:6379', visible: true });
        expect(infoRequest).toHaveBeenCalledTimes(1);
        expect(infoRequest).toHaveBeenCalledWith({ code: 'r1', host: '127.0.0.1:6379' });

        await flushPromises();
        const text = wrapper.text();
        expect(text).toContain('本地 => 127.0.0.1:6379');
        expect(text).toContain('7.2.4');
        expect(text).toContain('12345');
        expect(text).toContain('/etc/redis/redis.conf');
        expect(text).toContain('已连接客户端数');
        expect(text).toContain('总处理命令数');
        expect(text).toContain('100');
        // keyspace 段字符串拆成 db/keys/expires/avg_ttl 四列的一行
        expect(text).toContain('db0');
        expect(wrapper.find('.el-table__body').exists()).toBe(true);
    });

    it('不可见时不发请求，切到可见后拉取且 host 为空时不传空串', async () => {
        infoRequest.mockResolvedValue({ Server: { redis_version: '6.0.0' } });
        const wrapper = mountInfo({ code: 'r2', visible: false });
        expect(infoRequest).not.toHaveBeenCalled();

        await wrapper.setProps({ visible: true });
        await flushPromises();

        expect(infoRequest).toHaveBeenCalledTimes(1);
        expect(infoRequest).toHaveBeenCalledWith({ code: 'r2', host: undefined });
        expect(wrapper.text()).toContain('6.0.0');
    });

    it('取数失败时吞掉拒绝不产生未处理异常，弹窗仍可渲染', async () => {
        infoRequest.mockRejectedValue(new Error('connect timeout'));

        const wrapper = mountInfo({ code: 'r3', visible: true });
        await flushPromises();

        expect(infoRequest).toHaveBeenCalledTimes(1);
        expect(wrapper.text()).toContain('Redis服务器信息');
    });
});
