export default {
    home: {
        // 欢迎区
        greetingDawn: '凌晨好',
        greetingMorning: '早上好',
        greetingNoon: '中午好',
        greetingAfternoon: '下午好',
        greetingEvening: '晚上好',
        greetingName: '{greeting}，{name}',
        lastLogin: '上次登录',
        today: '今天',
        yesterday: '昨天',
        justNow: '刚刚',
        minutesAgo: '{n} 分钟前',
        refresh: '刷新',
        personalCenter: '个人中心',

        // 指标卡
        pendingTasks: '待办审批',
        activeAlerts: '活跃告警',
        unreadMessages: '未读消息',
        pendingTasksHint: '等待你处理的审批工单',
        activeAlertsHint: '尚未恢复的告警事件',
        unreadMessagesHint: '系统与告警来源的通知',
        loadFailed: '加载失败',
        retry: '重试',
        navigateFailed: '目标页面暂不可用，请从左侧菜单进入',

        // 工作台面板
        todoTasks: '待办审批',
        noTodo: '暂无待办审批',
        noTodoDesc: '新的审批工单会出现在这里',
        noAlert: '暂无活跃告警',
        noAlertDesc: '所有资源指标都在阈值范围内',
        taskFallback: '工单 #{id}',
        viewAll: '查看全部',
        viewAction: '查看',
        openResource: '打开',
        metricValue: '{metric}：{value}',

        // 资源概览
        resourceOverview: '资源概览',
        resourceSubtitle: '悬浮预览，点击首个资源',
        resourceEmptyTitle: '尚未纳管任何资源',
        resourceEmptyDesc: '接入第一台机器、数据库或缓存后，这里会按类型汇总数量',
        resourceEmptyAction: '接入第一台机器',
        resourceEmptyNoPermTitle: '暂无已授权的资源',
        resourceEmptyNoPermDesc: '资源由管理员按标签树授权后，这里会按类型汇总数量',
        resourceLoadFailed: '加载失败，点击重试',
        myMachines: '机器',
        myDatabases: '数据库',
        myRedis: 'Redis',
        myMongo: 'MongoDB',
        myEs: 'Elasticsearch',
        myMilvus: 'Milvus',
        myContainers: '容器',
        myKafka: 'Kafka',

        // 快捷操作
        quickActions: '快捷操作',
        quickActionsDesc: '常用入口一步直达',
        newMachine: '新建机器',
        newMachineDesc: '接入一台 Linux 主机',
        newDatabase: '新建数据库',
        newDatabaseDesc: '登记一个数据库实例',
        startFlow: '发起流程',
        startFlowDesc: '提交变更或审批工单',
        goMyResource: '我的资源',
        goMyResourceDesc: '按标签树浏览全部资源',
        goAiAssistant: 'AI 助手',
        goAiAssistantDesc: '用自然语言完成运维操作',
        noQuickAction: '暂无可用的快捷入口',
        noQuickActionDesc: '当前账号没有开通对应菜单权限',

        // 最近操作
        recentOperations: '最近操作',
        noOpRecord: '暂无操作记录',

        // 加载提示
        loadMore: '滚动加载更多...',
        loadedAll: '已加载全部',
    },
};
