<template>
    <auto-form-drawer
        v-model:visible="dialogVisible"
        :items="items"
        :data="editData"
        size="40%"
        :confirm-api="btnOk"
        scroll-to-error
        @submitted="emit('cancel')"
        @opened="onOpened"
        @cancel="emit('cancel')"
    >
        <!-- 镜像（镜像列表 allow-create） -->
        <template #image="{ form }">
            <el-select v-model="form.image" filterable allow-create>
                <el-option v-for="item in state.images" :key="item.id" :label="item.tags[0]" :value="item.tags[0]"></el-option>
            </el-select>
        </template>

        <!-- 端口映射 -->
        <template #exposedPorts="{ form }">
            <el-card class="w-full">
                <el-table v-if="form.exposedPorts.length !== 0" :data="form.exposedPorts">
                    <el-table-column :label="$t('docker.server')" min-width="100">
                        <template #default="{ row }">
                            <el-input-number v-model="row.hostPort" :min="10000" :max="20000" />
                        </template>
                    </el-table-column>

                    <el-table-column :label="$t('docker.container')" min-width="100">
                        <template #default="{ row }">
                            <el-input v-model="row.containerPort" />
                        </template>
                    </el-table-column>

                    <el-table-column :label="$t('docker.protocol')" min-width="50">
                        <template #default="{ row }">
                            <el-select v-model="row.protocol" class="w-full" :placeholder="$t('container.serverExample')">
                                <el-option label="tcp" value="tcp" />
                                <el-option label="udp" value="udp" />
                            </el-select>
                        </template>
                    </el-table-column>

                    <el-table-column min-width="35">
                        <template #default="scope">
                            <el-button link type="primary" @click="handlePortsDelete(scope.$index)">
                                {{ $t('common.delete') }}
                            </el-button>
                        </template>
                    </el-table-column>
                </el-table>

                <el-button class="ml-1 mt-1" size="small" @click="handlePortsAdd()">
                    {{ $t('common.add') }}
                </el-button>
            </el-card>
        </template>

        <!-- 挂载卷 -->
        <template #volumes="{ form }">
            <el-card class="mb-1 w-full">
                <el-table v-if="form.volumes.length !== 0" :data="form.volumes">
                    <el-table-column :label="$t('docker.hostDir')" min-width="120">
                        <template #default="{ row }">
                            <el-input v-model="row.hostDir" />
                        </template>
                    </el-table-column>

                    <el-table-column :label="$t('docker.permission')" :width="100">
                        <template #default="{ row }">
                            <el-select v-model="row.mode">
                                <el-option value="rw" :label="$t('docker.rw')" />
                                <el-option value="ro" :label="$t('docker.ro')" />
                            </el-select>
                        </template>
                    </el-table-column>

                    <el-table-column :label="$t('docker.containerDir')" min-width="120">
                        <template #default="{ row }">
                            <el-input v-model="row.containerDir" />
                        </template>
                    </el-table-column>

                    <el-table-column min-width="40">
                        <template #default="scope">
                            <el-button link type="primary" @click="handleVolumesDelete(scope.$index)">
                                {{ $t('common.delete') }}
                            </el-button>
                        </template>
                    </el-table-column>
                </el-table>

                <el-button @click="handleVolumesAdd()" size="small">
                    {{ $t('common.add') }}
                </el-button>
            </el-card>
        </template>

        <!-- 其他选项 -->
        <template #otherOptions="{ form }">
            <div>
                <el-checkbox v-model="form.tty">{{ $t('docker.tty') }}</el-checkbox>
                <el-checkbox v-model="form.openStdin">{{ $t('docker.openStdin') }}</el-checkbox>
                <el-checkbox v-model="form.privileged">{{ $t('docker.privileged') }}</el-checkbox>
            </div>
        </template>

        <!-- CPU 配额 -->
        <template #nanoCpus="{ form }">
            <el-input v-model.number="form.nanoCpus">
                <template #append>
                    <div class="w-[35px]">{{ $t('docker.core') }}</div>
                </template>
            </el-input>
        </template>

        <!-- 内存限制 -->
        <template #memory="{ form }">
            <el-input v-model.number="form.memory">
                <template #append><div class="w-[35px]">GB</div></template>
            </el-input>
        </template>

        <!-- 共享内存 -->
        <template #shmSize="{ form }">
            <el-input v-model.number="form.shmSize">
                <template #append><div class="w-[35px]">GB</div></template>
            </el-input>
        </template>

        <!-- 设备 -->
        <template #devices="{ form }">
            <el-card class="mb-1 w-full">
                <el-table v-if="form.devices.length !== 0" :data="form.devices">
                    <el-table-column :label="$t('docker.driver')" min-width="100">
                        <template #header>
                            {{ $t('docker.driver') }}
                            <el-tooltip :content="$t('docker.driverTips')" placement="top">
                                <SvgIcon class="ml-2 mb-2" name="question-filled" />
                            </el-tooltip>
                        </template>
                        <template #default="{ row }">
                            <el-select v-model="row.driver" filterable allow-create>
                                <el-option v-for="item in runtimeSelect" :key="item" :label="item" :value="item"></el-option>
                            </el-select>
                        </template>
                    </el-table-column>

                    <el-table-column :label="$t('docker.count')" :width="100">
                        <template #default="{ row }">
                            <el-input v-model.number="row.count" />
                        </template>
                    </el-table-column>

                    <el-table-column :label="$t('docker.capabilitie')" min-width="100">
                        <template #default="{ row }">
                            <el-input-tag v-model="row.capabilities" :placeholder="$t('docker.capabilitiePlaceholder')" />
                        </template>
                    </el-table-column>

                    <el-table-column :label="$t('docker.deviceId')" min-width="100">
                        <template #default="{ row }">
                            <el-input-tag v-model="row.deviceIds" />
                        </template>
                    </el-table-column>

                    <el-table-column min-width="40">
                        <template #default="scope">
                            <el-button class="mt-1" link type="primary" @click="handleDevicesDelete(scope.$index)">
                                {{ $t('common.delete') }}
                            </el-button>
                        </template>
                    </el-table-column>
                </el-table>

                <el-button @click="handleDevicesAdd()" size="small">
                    {{ $t('common.add') }}
                </el-button>
            </el-card>
        </template>
    </auto-form-drawer>
</template>
<script setup lang="ts">
import { Rules } from '@/common/rule';
import { formatByteSize } from '@/common/utils/format';
import { deepClone } from '@/common/utils/object';
import { AutoFormDrawer, type AutoFormItem } from '@/components/auto-form';
import { useAutoFormModel } from '@/hooks/useAutoFormModel';
import SvgIcon from '@/components/svg-icon/index.vue';
import { computed, reactive, ref, watch, type PropType } from 'vue';
import { dockerApi } from '../api';
import type { DockerImageItem } from '../types';

const props = defineProps({
    code: {
        type: String,
        required: true,
    },
});

const defaultForm = {
    name: '',
    image: '',
    cmdStr: '',
    forcePull: false,
    exposedPorts: [] as { hostPort: number; containerPort: string; protocol: string }[],
    networkMode: 'default',
    volumes: [] as { hostDir: string; mode: string; containerDir: string }[],
    devices: [] as { driver: string; count: number; capabilities: string[]; deviceIds: string[] }[],
    capAdd: [] as string[],
    tty: false,
    openStdin: false,
    privileged: false,
    restartPolicy: '',
    cpuShares: 1024,
    nanoCpus: 0,
    memory: 0,
    shmSize: 0,
    labelsStr: '',
    envsStr: '',
};

const state = reactive({
    dockerInfo: {} as Record<string, unknown>,
    images: [] as DockerImageItem[],
});

const submitForm = ref<Record<string, unknown>>({});

//定义事件
const emit = defineEmits(['cancel', 'success']);

const dialogVisible = defineModel<boolean>('visible', { default: false });

/** 表单声明（computed：labelParams 需随 dockerInfo 动态计算；复杂表格编辑器走 custom 插槽） */
const items = computed<AutoFormItem[]>(() => [
    { prop: 'name', label: 'common.name', required: true },
    { prop: 'image', label: 'docker.image', type: 'custom', tooltip: 'docker.imageTips', rules: [Rules.requiredSelect('docker.image')] },
    { prop: 'forcePull', label: 'docker.forcePull', type: 'switch', tooltip: 'docker.forcePullTips' },
    { prop: 'cmdStr', label: 'docker.command' },
    { prop: 'exposedPorts', label: 'docker.port', type: 'custom' },
    { prop: 'volumes', label: 'docker.mount', type: 'custom' },
    {
        prop: 'networkMode',
        label: 'docker.networkMode',
        type: 'select',
        props: { filterable: true, allowCreate: true },
        // 网络模式是协议标识，按原值展示（raw 避免撞到同名文案 key）
        options: [
            { label: 'default', value: 'default', raw: true },
            { label: 'host', value: 'host', raw: true },
            { label: 'bridge', value: 'bridge', raw: true },
            { label: 'none', value: 'none', raw: true },
        ],
    },
    { prop: 'otherOptions', label: 'docker.otherOption', type: 'custom' },
    {
        prop: 'restartPolicy',
        label: 'docker.restartPolicy',
        type: 'radio',
        options: [
            { label: 'docker.noRestart', value: 'no' },
            { label: 'docker.alwaysRestart', value: 'always' },
            { label: 'docker.onFailure', value: 'on-failure' },
            { label: 'docker.unlessStopped', value: 'unless-stopped' },
        ],
    },
    { prop: 'cpuShares', label: 'docker.cpuShare', type: 'number', tooltip: 'docker.cpuShareTips' },
    { prop: 'nanoCpus', label: 'docker.cpuQuota', type: 'custom', tooltip: 'docker.cpuLimitTips', labelParams: { cpuTotal: state.dockerInfo.NCPU } },
    {
        prop: 'memory',
        label: 'docker.memoryLimit',
        type: 'custom',
        tooltip: 'docker.memoryLimitTips',
        labelParams: { memTotal: formatByteSize(Number(state.dockerInfo.MemTotal)) },
    },
    { prop: 'shmSize', label: 'docker.shmSize', type: 'custom' },
    { prop: 'devices', label: 'docker.device', type: 'custom' },
    { prop: 'capAdd', label: 'docker.capAdd', type: 'tags' },
    { prop: 'labelsStr', label: 'docker.tag', type: 'textarea', rows: 3, placeholder: 'docker.tagTips' },
    { prop: 'envsStr', label: 'docker.envParam', type: 'textarea', rows: 3, placeholder: 'docker.envParamTips' },
]);

/** 创建容器表单（形状即上方默认值，提交前另加实例 id 与拆好的 envs/labels/cmd） */
type ContainerCreateForm = typeof defaultForm;

/** 传给 AutoFormDrawer 的回填数据（新建态默认值，深拷贝由组件内部完成） */
const editData = deepClone(defaultForm);

// 宿主抽屉的内部表单在 @opened 接管；computed 保持读取点写法不变（端口/挂载卷/设备表格编辑与提交均基于它）
const { onOpened, requireForm } = useAutoFormModel<ContainerCreateForm>();
const internalForm = computed(requireForm);

// submitForm 以 ref 形式传入：useApi 接受 MaybeRef，执行时才取值（边改边提交拿到最新表单）
const { execute: createExec } = dockerApi.containerCreate.useApi(submitForm);

watch(dialogVisible, (val) => {
    if (val) {
        void init();
    }
});

const runtimeSelect = computed(() => {
    return state.dockerInfo ? Object.keys((state.dockerInfo?.Runtimes as Record<string, unknown>) ?? {}) : [];
});

const init = async () => {
    submitForm.value = {};
    try {
        // 信息与镜像并行拉取：任一失败不阻断另一请求，失败提示由请求层统一 toast
        dockerApi.info
            .request({ code: props.code })
            .then((res) => {
                state.dockerInfo = res ?? {};
            })
            .catch(() => undefined);
        state.images = (await dockerApi.images.request({ code: props.code })) ?? [];
    } catch {
        // 失败提示由请求层统一弹出：兜住拒绝，避免打开弹窗即产生未处理异常
    }
};

const handlePortsAdd = () => {
    let item = {
        containerPort: '',
        hostPort: 0,
        protocol: 'tcp',
    };
    internalForm.value.exposedPorts.push(item);
};

const handlePortsDelete = (index: number) => {
    internalForm.value.exposedPorts.splice(index, 1);
};

const handleVolumesAdd = () => {
    let item = {
        hostDir: '',
        containerDir: '',
        mode: 'rw',
    };
    internalForm.value.volumes.push(item);
};

const handleVolumesDelete = (index: number) => {
    internalForm.value.volumes.splice(index, 1);
};

const handleDevicesAdd = () => {
    internalForm.value.devices.push({ driver: '', count: 0, capabilities: [], deviceIds: [] });
};

const handleDevicesDelete = (index: number) => {
    internalForm.value.devices.splice(index, 1);
};

// confirmApi 提交动作：组装提交参数（端口/环境变量/标签/命令）后创建容器；成功提示与关闭抽屉由组件内置逻辑处理
const btnOk = async () => {
    const form = requireForm();
    submitForm.value = { ...form };

    if (submitForm.value.exposedPorts) {
        submitForm.value.exposedPorts = form.exposedPorts.map((item) => {
            return {
                ...item,
                hostPort: item.hostPort + '', // 转为字符串
            };
        });
    }

    if (form.envsStr) {
        submitForm.value.envs = form.envsStr.split('\n');
    }
    if (form.labelsStr) {
        submitForm.value.labels = form.labelsStr.split('\n');
    }
    if (form.cmdStr) {
        let itemCmd = splitStringIgnoringQuotes(form.cmdStr);
        const cmds = [];
        for (const item of itemCmd) {
            cmds.push(item.replace(/(?<!\\)"/g, '').replaceAll('\\"', '"'));
        }
        submitForm.value.cmd = cmds;
    }
    await createExec();
    emit('success', submitForm);
};

const splitStringIgnoringQuotes = (input: string) => {
    input = input.replace(/\\"/g, '<quota>');
    const regex = /"([^"]*)"|(\S+)/g;
    const result = [];
    let match;

    while ((match = regex.exec(input)) !== null) {
        if (match[1]) {
            result.push(match[1].replaceAll('<quota>', '\\"'));
        } else if (match[2]) {
            result.push(match[2].replaceAll('<quota>', '\\"'));
        }
    }

    return result;
};
</script>
