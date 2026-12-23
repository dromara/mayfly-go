import { computed, ref } from 'vue';
import { SyncRunLogParser, type ParsedLogLine } from '@/components/log-viewer';
import { downloadBlob } from '@/common/utils/file';

interface DbRunLogOptions {
    /** 按日志 id 拉取运行日志大文本（列表接口不返回该文本，避免响应体膨胀） */
    fetchRunLog: (logId: number) => Promise<string | undefined | null>;
    /** 下载文件名前缀 */
    downloadPrefix: string;
}

/**
 * 运行日志弹窗状态与交互：解析、加载、主题、下载。
 * 数据同步与数据库迁移的运行日志弹窗只有拉取接口与下载文件名不同，其余必须同源
 */
export function useDbRunLog(options: DbRunLogOptions) {
    const runLogParser = new SyncRunLogParser();

    const runLogVisible = ref(false);
    const runLogLoading = ref(false);
    const currentRunLog = ref('');
    const runLogLines = computed<ParsedLogLine[]>(() => {
        if (!currentRunLog.value) return [];
        return runLogParser.parseAll(currentRunLog.value, 0);
    });

    const runLogTheme = computed(() => ({
        showLineNumbers: false,
        showTimestamp: true,
        showLevelIcon: true,
    }));

    /** 拉取单条执行日志的运行日志内容，返回日志文本供调用方判断是否展示 */
    const loadRunLog = async (logId: number): Promise<string> => {
        if (!logId) return '';
        runLogLoading.value = true;
        try {
            const content = await options.fetchRunLog(logId);
            currentRunLog.value = content || '';
            return currentRunLog.value;
        } finally {
            runLogLoading.value = false;
        }
    };

    const showRunLog = (data: { id: number }) => {
        runLogVisible.value = true;
        // 模板直接调用，失败由请求层 toast；吞掉拒绝避免未处理的 Promise rejection
        void loadRunLog(data.id).catch(() => undefined);
    };

    const downloadRunLog = () => {
        if (!currentRunLog.value) return;
        downloadBlob(new Blob([currentRunLog.value], { type: 'text/plain' }), `${options.downloadPrefix}-${Date.now()}.txt`);
    };

    return { runLogVisible, runLogLoading, runLogLines, runLogTheme, loadRunLog, showRunLog, downloadRunLog };
}
