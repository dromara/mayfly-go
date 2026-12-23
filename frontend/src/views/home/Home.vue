<template>
    <div class="home-page overflow-x-hidden">
        <HomeHero
            :name="userInfo.name || userInfo.username || ''"
            :username="userInfo.username || ''"
            :photo="userInfo.photo"
            :role-text="rolesText"
            :last-login-ip="userInfo.lastLoginIp"
            :last-login-time="userInfo.lastLoginTime"
            :refreshing="refreshing"
            @refresh="refreshAll"
            @navigate-personal="navigateToPersonal"
        />

        <!-- 模块级判据：没有对应菜单基础权限就整块不渲染（也不发那个接口），只读账号不会看到一堆点了打不开的数据 -->
        <div class="home-stats" :class="`home-stats--${statCount}`">
            <StatTile
                v-if="canViewTasks"
                icon="Tickets"
                tone="warning"
                clickable
                :label="$t('home.pendingTasks')"
                :hint="$t('home.pendingTasksHint')"
                :value="state.pendingTaskTotal"
                :loading="state.loading.tasks"
                :failed="state.failed.tasks"
                @select="go('ProcinstTaskList')"
            />
            <StatTile
                v-if="canViewAlerts"
                icon="Bell"
                tone="danger"
                clickable
                :label="$t('home.activeAlerts')"
                :hint="$t('home.activeAlertsHint')"
                :value="state.firingTotal"
                :loading="state.loading.alerts"
                :failed="state.failed.alerts"
                @select="go('AlertEventList')"
            />
            <StatTile
                icon="Message"
                tone="primary"
                :label="$t('home.unreadMessages')"
                :hint="$t('home.unreadMessagesHint')"
                :value="state.unreadCount"
                :loading="state.loading.messages"
                :failed="state.failed.messages"
            />
        </div>

        <div class="home-grid">
            <SectionCard v-if="canOpenResources" :title="$t('home.resourceOverview')" icon="Coin" :count="resourceTotal">
                <template #actions>
                    <span v-if="!resourceIsEmpty" class="home-panel-hint">{{ $t('home.resourceSubtitle') }}</span>
                </template>
                <!-- 资源卡常驻挂载（并行请求，刷新走 refreshNonce 信号）：加载中各自显示骨架，0 个类型不占位，全空时整块换为空态引导 -->
                <div v-show="!resourceIsEmpty" class="resource-grid" :style="{ '--resource-cols': resourceGridCols }">
                    <!-- 资源卡外层组件未声明 loaded/failed：监听器经 attrs 透传到根 Base.vue，链路由 __tests__/resourceTotal.test.ts 钉住 -->
                    <component
                        :is="card.component"
                        v-for="(card, index) of resourceCards"
                        :key="card.type"
                        :resource-type="card.type"
                        :refresh-nonce="refreshNonce"
                        @loaded="(total: number) => onResourceLoaded(index, total)"
                        @failed="() => onResourceFailed(index)"
                    />
                </div>
                <div v-if="resourceIsEmpty" class="resource-empty">
                    <HomeEmpty
                        icon="Coin"
                        tone="primary"
                        :title="$t(canCreateResource ? 'home.resourceEmptyTitle' : 'home.resourceEmptyNoPermTitle')"
                        :desc="$t(canCreateResource ? 'home.resourceEmptyDesc' : 'home.resourceEmptyNoPermDesc')"
                    >
                        <template v-if="canCreateResource" #actions>
                            <el-button type="primary" plain size="small" @click="openCreateDialog">
                                {{ $t('home.resourceEmptyAction') }}
                            </el-button>
                        </template>
                    </HomeEmpty>
                </div>
            </SectionCard>

            <SectionCard :title="$t('home.quickActions')" icon="Position">
                <template #actions>
                    <span class="home-panel-hint">{{ $t('home.quickActionsDesc') }}</span>
                </template>
                <QuickActions @navigate="navigateToAction" />
            </SectionCard>
        </div>

        <!-- 待办与告警等高：面板高度足以容纳 5 条待办，不会因为当前只有 1 条就被压成一条的高度 -->
        <div v-if="canViewTasks || canViewAlerts" class="home-split">
            <TodoPanel
                v-if="canViewTasks"
                :tasks="state.pendingTasks"
                :total="state.pendingTaskTotal"
                :loading="state.loading.tasks"
                :failed="state.failed.tasks"
                @view-all="go('ProcinstTaskList')"
                @retry="loadTasks"
            />

            <AlertPanel
                v-if="canViewAlerts"
                :alerts="state.firingAlerts"
                :total="state.firingTotal"
                :loading="state.loading.alerts"
                :failed="state.failed.alerts"
                @view-all="go('AlertEventList')"
                @retry="loadAlerts"
            />
        </div>

        <RecentOpsPanel
            :logs="state.recentOpLogs"
            :loading="state.loading.opLogs"
            :failed="state.failed.opLogs"
            :linkable="canOpenResources"
            @navigate="navigateToResource"
            @retry="loadOpLogs"
        />

        <!--
            创建抽屉与资源列表页同源：首页就地新建，保存成功后刷新资源卡计数。
            必须 teleport 到 body：抽屉本体靠 position:fixed 铺满视口，而 .home-page 既是容器查询
            宿主（layout containment 会把它变成 fixed 后代的包含块），子元素又带入场 transform，
            就地挂载时遮罩会按那个零高度包裹层算尺寸，表现为「抽屉已打开但看不见」
        -->
        <Teleport to="body">
            <ResourceEditDrawer v-if="createType !== null" :type="createType" v-model:visible="createVisible" @submitted="onResourceCreated" />
        </Teleport>
    </div>
</template>

<script lang="ts" setup>
import { Msg } from '@/hooks/useI18n';
import { hasPerm } from '@/components/auth/auth';
import { openResourceWorkspace } from '@/views/ops/resource';
import { useUserInfo } from '@/store/userInfo';
import { alertEventApi } from '@/views/ops/alert/api';
import { AlertEventStatusEnum } from '@/views/ops/alert/enums';
import type { AlertEventVO } from '@/views/ops/alert/types';
import { procinstTaskApi } from '@/views/flow/api';
import { ProcinstTaskStatus } from '@/views/flow/enums';
import type { ProcinstTask } from '@/views/flow/types';
import type { ResourceOpLog } from '@/views/ops/tag/types';
import { resourceOpLogApi } from '@/views/ops/tag/api';
import { personApi } from '@/views/personal/api';
import type { AccountRoleVO } from '@/views/personal/api';
import { storeToRefs } from 'pinia';
import { computed, defineAsyncComponent, onActivated, onMounted, reactive, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import AlertPanel from './components/AlertPanel.vue';
import HomeEmpty from './components/HomeEmpty.vue';
import HomeHero from './components/HomeHero.vue';
import QuickActions from './components/QuickActions.vue';
import RecentOpsPanel from './components/RecentOpsPanel.vue';
import SectionCard from '@/components/section-card/SectionCard.vue';
import StatTile from './components/StatTile.vue';
import TodoPanel from './components/TodoPanel.vue';
import { resourceCards } from './resources';
import { canCreateAnyResource, firstCreatableResourceType } from './resources/creatable';
import { canOpenResourceWorkspace } from './resources/entry';
import type { QuickActionItem } from './types';

// 统一资源创建抽屉只在点击后才需要，异步挂载避免首页首屏带上编辑表单 chunk
// 组件统一从资源底座 ui 入口取（不再深路径 import .vue）
const ResourceEditDrawer = defineAsyncComponent(() => import('@/views/ops/resource/ui').then((m) => m.ResourceEditDrawer));

const router = useRouter();
const { t } = useI18n();
const { userInfo } = storeToRefs(useUserInfo());

/**
 * 模块可见性按入口权限判定：
 * 待办/告警接口本身只校登录态不校功能码，所以「能不能看」必须由前端判定，
 * 否则只有资源查询权限的账号会白打两轮接口，还看到一堆无处可点的工单与告警。
 * 资源概览除基础码外还兼容「只有 /my-resource 菜单、缺 resource:base 叶子码」的角色授权。
 */
const canViewTasks = hasPerm('flow:task:base');
const canViewAlerts = hasPerm('alert:event');
const canOpenResources = canOpenResourceWorkspace();
// 资源空态引导与快捷入口：能保存任一资源类型才给创建动作（与统一列表页 canCreate 同口径，见 resources/creatable.ts）
const canCreateResource = canCreateAnyResource();

/** 指标卡数量随权限变化（未读消息永远在），布局按实际张数分栏 */
const statCount = 1 + Number(canViewTasks) + Number(canViewAlerts);

/** 首页每个面板最多展示的条目数：够看清最近动态，又不至于把首屏撑成一张长表 */
const FEED_SIZE = 5;
const OP_LOG_SIZE = 8;
/** 页面被 keep-alive 缓存，切回来超过该时长才重取，避免每次切页都打一轮接口 */
const STALE_AFTER_MS = 60 * 1000;

const state = reactive({
    roles: [] as AccountRoleVO[],
    pendingTasks: [] as ProcinstTask[],
    pendingTaskTotal: null as number | null,
    firingAlerts: [] as AlertEventVO[],
    firingTotal: null as number | null,
    unreadCount: null as number | null,
    recentOpLogs: [] as ResourceOpLog[],
    loading: {
        tasks: true,
        alerts: true,
        messages: true,
        opLogs: true,
    },
    failed: {
        tasks: false,
        alerts: false,
        messages: false,
        opLogs: false,
    },
});

const refreshing = ref(false);

const rolesText = computed(() => state.roles.map((role) => role.roleName).join('、'));

// 资源卡各自上报总数与失败状态（见 resources/Base.vue）：全部 settle 后才汇总，避免中途闪现「0 个资源」空态
const resourceTotals = ref<Array<number | undefined>>([]);
const resourceSettled = ref<boolean[]>([]);
const resourceFailed = ref<boolean[]>([]);
const settledResourceCount = computed(() => resourceSettled.value.filter(Boolean).length);
const resourceHasFailed = computed(() => resourceFailed.value.some(Boolean));
const resourceSum = computed(() => resourceTotals.value.reduce<number>((sum, total) => sum + (total ?? 0), 0));

/** 实际会渲染卡片的类型数（0 总量类型不占位）：资源概览按它折叠列数，避免少数类型时一行空出半排槽位 */
const resourceVisibleCount = computed(() => {
    let count = 0;
    resourceCards.forEach((_, index) => {
        if (resourceFailed.value[index] || (resourceTotals.value[index] ?? 0) > 0) {
            count += 1;
        }
    });
    return count;
});

/** 加载/未落定时保持 4 列骨架；落定后按可见类型数取值，最多 4 列、至少 2 列（单类型卡不被拉满整行） */
const resourceGridCols = computed(() => {
    if (settledResourceCount.value < resourceCards.length) {
        return 4;
    }
    return Math.min(4, Math.max(2, resourceVisibleCount.value));
});

/** 全部类型 settle 且无失败时才有可靠总数；否则为 null（标题不展示计数徽标） */
const resourceTotal = computed<number | null>(() => {
    if (settledResourceCount.value < resourceCards.length || resourceHasFailed.value) {
        return null;
    }
    return resourceSum.value;
});

/** 全部类型都成功加载且数量均为 0：用接入引导替换空资源卡 */
const resourceIsEmpty = computed(() => {
    return settledResourceCount.value >= resourceCards.length && !resourceHasFailed.value && resourceSum.value === 0;
});

const onResourceLoaded = (index: number, total: number) => {
    resourceSettled.value[index] = true;
    resourceFailed.value[index] = false;
    resourceTotals.value[index] = total;
};

const onResourceFailed = (index: number) => {
    resourceSettled.value[index] = true;
    resourceFailed.value[index] = true;
    resourceTotals.value[index] = undefined;
};

// 刷新信号：递增即通知所有资源卡重取（含增强卡，经 attrs 透传），父级不持有子实例引用
const refreshNonce = ref(0);

let lastLoadedAt = 0;

const loadAll = () => {
    lastLoadedAt = Date.now();
    void loadAccountInfo();
    // 无权限的模块整块不渲染，也就不能为它发请求
    if (canViewTasks) {
        void loadTasks();
    }
    if (canViewAlerts) {
        void loadAlerts();
    }
    void loadMessages();
    void loadOpLogs();
};

onMounted(loadAll);

// keep-alive 下再次进入不重建组件：数据放旧了就连资源卡一起重取，60s 内的来回切页不重复请求
onActivated(() => {
    if (Date.now() - lastLoadedAt > STALE_AFTER_MS) {
        void refreshAll();
    }
});

const loadAccountInfo = async () => {
    try {
        const info = await personApi.accountInfo.request();
        state.roles = info?.roles ?? [];
    } catch (error) {
        console.error('Failed to load account info:', error);
    }
};

const loadTasks = async () => {
    state.loading.tasks = true;
    state.failed.tasks = false;
    try {
        const res = await procinstTaskApi.tasks.request({
            status: ProcinstTaskStatus.Process.value as number,
            pageNum: 1,
            pageSize: FEED_SIZE,
        });
        state.pendingTasks = res?.list ?? [];
        state.pendingTaskTotal = res?.total ?? 0;
    } catch (error) {
        console.error('Failed to load pending tasks:', error);
        state.failed.tasks = true;
        state.pendingTaskTotal = null;
    } finally {
        state.loading.tasks = false;
    }
};

const loadAlerts = async () => {
    state.loading.alerts = true;
    state.failed.alerts = false;
    try {
        const res = await alertEventApi.list.request({
            status: AlertEventStatusEnum.Firing.value as number,
            pageNum: 1,
            pageSize: FEED_SIZE,
        });
        // 高优先级优先：同一批里先看到 critical，再按最近触发时间排序
        state.firingAlerts = [...(res?.list ?? [])].sort((a, b) => a.priority - b.priority || Date.parse(b.lastTriggerTime) - Date.parse(a.lastTriggerTime));
        state.firingTotal = res?.total ?? 0;
    } catch (error) {
        console.error('Failed to load firing alerts:', error);
        state.failed.alerts = true;
        state.firingTotal = null;
    } finally {
        state.loading.alerts = false;
    }
};

const loadMessages = async () => {
    state.loading.messages = true;
    state.failed.messages = false;
    try {
        state.unreadCount = (await personApi.getUnreadMsgCount.request()) ?? 0;
    } catch (error) {
        console.error('Failed to load unread message count:', error);
        state.failed.messages = true;
        state.unreadCount = null;
    } finally {
        state.loading.messages = false;
    }
};

const loadOpLogs = async () => {
    state.loading.opLogs = true;
    state.failed.opLogs = false;
    try {
        const res = await resourceOpLogApi.getAccountResourceOpLogs.request({ pageNum: 1, pageSize: OP_LOG_SIZE });
        state.recentOpLogs = res?.list ?? [];
    } catch (error) {
        console.error('Failed to load recent operation logs:', error);
        state.failed.opLogs = true;
    } finally {
        state.loading.opLogs = false;
    }
};

/** 顶栏刷新：面板数据与资源卡一起重取（资源卡监听 refreshNonce 信号自行重取） */
const refreshAll = async () => {
    if (refreshing.value) {
        return;
    }
    refreshing.value = true;
    try {
        lastLoadedAt = Date.now();
        refreshNonce.value += 1;
        await Promise.allSettled([
            loadAccountInfo(),
            canViewTasks ? loadTasks() : undefined,
            canViewAlerts ? loadAlerts() : undefined,
            loadMessages(),
            loadOpLogs(),
        ]);
    } finally {
        refreshing.value = false;
    }
};

/**
 * 按路由名跳转：菜单路径由后端 ui_path 生成，首页不持有具体 URL。
 * 菜单被下线（前端没有对应组件）时 push 会抛错，这里给出明确提示而不是静默无反应
 */
const go = async (routeName: string, query?: Record<string, string>) => {
    if (!router.hasRoute(routeName)) {
        Msg.error(t('home.navigateFailed'));
        return;
    }
    try {
        await router.push(query ? { name: routeName, query } : { name: routeName });
    } catch (error) {
        console.error(`Failed to navigate to route "${routeName}":`, error);
        Msg.error(t('home.navigateFailed'));
    }
};

const navigateToAction = (action: QuickActionItem) => {
    if (action.mode === 'dialog') {
        openCreateDialog();
        return;
    }
    if (action.routeName) {
        go(action.routeName, action.query);
    }
};

// 创建抽屉：统一资源编辑抽屉（按资源类型数值驱动 schema），未点过创建动作前不挂载，避免首屏拉入表单 chunk
const createType = ref<number | null>(null);
const createVisible = ref(false);

// 打开统一创建抽屉：默认类型取首个「当前账号可保存」的资源类型（按 manifest 顺序，机器优先），
// 用户可在抽屉内切换类型；无匹配时传 0，由抽屉回落到首个可视类型
const openCreateDialog = () => {
    createType.value = firstCreatableResourceType();
    createVisible.value = true;
};

/** 新建成功后资源卡计数立即反映，不等 keep-alive 的 60s 新鲜度窗口 */
const onResourceCreated = () => {
    refreshNonce.value += 1;
};

const navigateToPersonal = () => {
    router.push('/personal').catch((error) => {
        console.error('Failed to open personal page:', error);
        Msg.error(t('home.navigateFailed'));
    });
};

// 资源导航：统一走 openResourceWorkspace（与统一列表的运行期动作同一条链路，含工作区树定位）
const navigateToResource = (codePath: string) => {
    void openResourceWorkspace(codePath);
};
</script>

<style scoped>
.home-page {
  display: flex;
  flex-direction: column;
  gap: 16px;
  padding-bottom: 4px;
  container-type: inline-size;
}

.home-stats {
  display: grid;
  gap: 16px;
}

/* 指标卡张数随权限变化（只读账号可能只剩未读消息），按实际张数分栏 */
.home-stats--3 {
  grid-template-columns: repeat(3, minmax(0, 1fr));
}
.home-stats--2 {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}
.home-stats--1 {
  grid-template-columns: minmax(0, 1fr);
}

/* 同行只剩一块（无资源概览或只剩一个 feed 面板）时占满整行，不留半宽空白 */
.home-grid > :only-child,
.home-split > :only-child {
  grid-column: 1/-1;
}

/* 上两行统一 6/6：列分界线贯通，资源概览与快捷入口、待办与告警各自等高 */
.home-grid,
.home-split {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
  align-items: stretch;
}

.resource-grid {
  display: grid;
  grid-template-columns: repeat(var(--resource-cols, 4), minmax(0, 1fr));
  gap: 10px;
  padding: 16px 18px 18px;
}

.resource-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  height: 100%;
  min-height: 180px;
}

.home-panel-hint {
  font-size: var(--font-size-xs);
  color: var(--app-text-meta);
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}

/* 窄屏优先留给标题与操作按钮，副标题是纯辅助信息 */
@container (max-width: 960px) {
  .home-panel-hint {
    display: none;
  }
}
/* 入场只做一次轻微上浮：避免首页每次切回来都大动效，也照顾 prefers-reduced-motion */
.home-page > * {
  animation: home-rise 0.4s cubic-bezier(0.22, 1, 0.36, 1) both;
}

.home-page > *:nth-child(2) {
  animation-delay: 0.04s;
}

.home-page > *:nth-child(3) {
  animation-delay: 0.08s;
}

.home-page > *:nth-child(4) {
  animation-delay: 0.12s;
}

.home-page > *:nth-child(5) {
  animation-delay: 0.16s;
}

@keyframes home-rise {
  from {
    opacity: 0;
    transform: translateY(8px);
  }
  to {
    opacity: 1;
    transform: none;
  }
}
@container (max-width: 1280px) {
  .home-stats--3 {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  /* 3 个指标降成 2 列会留一张孤卡：最后一张占满整行 */
  .home-stats--3 > :last-child {
    grid-column: 1/-1;
  }
  .home-grid,
  .home-split {
    grid-template-columns: minmax(0, 1fr);
  }
}
@container (max-width: 640px) {
  .home-stats--3,
  .home-stats--2 {
    grid-template-columns: minmax(0, 1fr);
  }
  .home-stats--3 > :last-child {
    grid-column: auto;
  }
  .resource-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (prefers-reduced-motion: reduce) {
  .home-page > * {
    animation: none;
  }
}
</style>
