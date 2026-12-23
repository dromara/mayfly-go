<template>
    <!-- 普通模式：直接展示标签路径 -->
    <template v-if="!showPopover">
        <el-row v-for="(path, idx) in codePaths?.slice(0, 1)" :key="idx" :ref="bindFoldRow" :class="['tag-path-line', { 'tag-path-autofold': autoFold }]" :title="fullPathText">
            <!-- 折叠由容器宽度驱动：放得下不折，放不下才把前置段收进「…」（悬浮可见段名） -->
            <template v-if="foldedOf(path).length">
                <el-tooltip :show-after="300" placement="top" :content="foldedTextOf(path)">
                    <span class="tag-path-fold-marker" :class="foldTextClass">…</span>
                </el-tooltip>
                <SvgIcon color="var(--el-text-color-placeholder)" :size="iconSize" :class="arrowMarginClass" name="arrow-right" />
            </template>
            <TagPathItem :path="visibleOf(path)" :size="size" />

            <!-- 展示剩余的标签信息 -->
            <el-popover :show-after="300" v-if="paths.length > 1 && idx == 0" placement="bottom" :width="popoverWidth" trigger="hover">
                <template #reference>
                    <SvgIcon :size="iconSize" :class="moreIconMarginClass" color="var(--el-color-primary)" name="MoreFilled" />
                </template>

                <el-row v-for="(opath, oi) in codePaths.slice(1)" :key="oi" class="mb-2 tag-path-row">
                    <TagPathItem :path="opath" :size="size" />
                </el-row>
            </el-popover>
        </el-row>
    </template>

    <!-- popover模式：默认显示触发图标（可声明为资源类型图标，与行首图标同源），悬浮时显示所有详细信息 -->
    <el-popover v-else :show-after="300" placement="bottom" :width="popoverWidth" trigger="hover" @show="handlePopoverShow">
        <template #reference>
            <SvgIcon :size="iconSize" :color="iconColor || 'var(--el-color-primary)'" :name="icon || 'location'" />
        </template>

        <div v-loading="isPopoverVisible && !codePaths.length">
            <el-row v-for="(path, idx) in codePaths" :key="idx" class="mb-2 tag-path-row">
                <TagPathItem :path="path" :size="size" />
            </el-row>
        </div>
    </el-popover>
</template>

<script lang="ts" setup>
import { TagResourceTypeEnum } from '@/common/commonEnum';
import { loadTagCodeInfos, loadTagPathInfos } from './tagPathBatch';
import type { TagTree } from '@/views/ops/tag/types';
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch, type PropType } from 'vue';
import TagPathItem from './TagPathItem.vue';

const emit = defineEmits<{ loaded: [width: number] }>();

interface TagPathInfo {
    type: number | string;
    code: string;
    codePath: string;
    name: string;
    isEnd?: boolean;
}

type TagInfoMap = Record<string, TagTree>;

const props = defineProps({
    // 兼容["default/test1/test2/"] 与 [{id: 1, codePath: "default/test1/test2/"}]（后者为标签信息列表）
    path: {
        type: [String, Array] as PropType<string | string[] | TagTree[]>,
    },
    // code，可直接设置该值展示路径信息
    code: {
        type: String,
    },
    // 尺寸: normal(默认) | small | xs（正文附属信息的次行路径）
    size: {
        type: String,
        default: 'small',
    },
    // 是否使用popover模式: 默认false，true时默认只显示icon，悬浮时才显示详细信息并请求接口
    showPopover: {
        type: Boolean,
        default: false,
    },
    // 宽度自适应折叠：放得下全段展示，放不下才把前置段收进「…」（悬浮可见段名，至少保留末段）；仅普通模式生效
    autoFold: {
        type: Boolean,
        default: false,
    },
    // popover 触发图标名（如资源类型图标）：缺省仍用通用 location 钉，不改变既有调用方
    icon: {
        type: String,
    },
    // 触发图标颜色：传类型品牌色；缺省继承主色
    iconColor: {
        type: String,
    },
});

const codePath = ref(props.path);
const codePaths = ref<TagPathInfo[][]>([]);
let codePathSeq = 0;
let allTagInfos: TagInfoMap = {};
const popoverTagInfos = ref<TagInfoMap>({});
const isPopoverVisible = ref(false);

const iconSize = computed(() => {
    if (props.size === 'xs') {
        return 12;
    }
    return props.size === 'small' ? 14 : 15;
});

const moreIconMarginClass = computed(() => {
    return props.size === 'small' || props.size === 'xs' ? 'mt-2 ml-1' : 'mt-1 ml-1';
});

const arrowMarginClass = computed(() => {
    return props.size === 'small' || props.size === 'xs' ? 'mx-0.5' : 'mx-1';
});

const foldTextClass = computed(() => {
    return props.size === 'small' ? 'text-sm' : props.size === 'xs' ? 'text-xs' : '';
});

const popoverWidth = computed(() => {
    return props.size === 'small' ? 400 : 500;
});

const handlePopoverShow = () => {
    if (props.showPopover) {
        loadPopoverTagInfo();
    }
};

const fullPathText = computed(() => codePaths.value[0]?.map((item) => item.name).join(' > ') ?? '');

const paths = computed<string[]>(() => {
    const value = codePath.value;
    // 兼容["default/test1/test2/"] 与 [{id: 1, codePath: "default/test1/test2/"}]
    if (Array.isArray(value)) {
        return value.map((p) => (typeof p === 'string' ? p : p.codePath));
    }

    return value ? [value] : [];
});

/** props.path 的路径字符串视图：code 与 path 同时传入时两条通道要合并展示 */
const propPathValues = computed<string[]>(() => {
    const value = props.path;
    if (Array.isArray(value)) {
        return value.map((p) => (typeof p === 'string' ? p : p.codePath)).filter(Boolean);
    }
    return value ? [value] : [];
});

/** 合并路径入口与编码反查出的路径（去重、保序），两条通道互不覆盖 */
function mergedCodePaths(tagInfos: TagTree[]): string[] {
    const merged = new Set<string>(propPathValues.value);
    for (const info of tagInfos) {
        if (info.codePath) {
            merged.add(info.codePath);
        }
    }
    return [...merged];
}

onMounted(() => {
    codePath.value = props.path;
    if (!props.showPopover) {
        void setCodePaths(++codePathSeq);
    }
});

watch(
    () => props.path,
    () => {
        codePath.value = props.path;
        if (!props.showPopover) {
            void setCodePaths(++codePathSeq);
        }
    }
);

watch(
    () => props.code,
    () => {
        if (!props.code) {
            clear();
            return;
        }
        if (!props.showPopover) {
            void setCodePaths(++codePathSeq);
        }
    }
);

const setCodePaths = async (seq: number) => {
    try {
        if (props.code) {
            const tagInfos = await loadTagCodeInfos(splitCodes(props.code));
            if (seq !== codePathSeq) return;
            const merged = mergedCodePaths(tagInfos);
            if (merged.length == 0) {
                clear();
                return;
            }
            codePath.value = merged;
        }

        if (paths.value.length === 0) {
            clear();
            return;
        }

        const tagInfos = await loadTagPaths(paths.value);
        if (seq !== codePathSeq) return;
        allTagInfos = tagInfos;
        codePaths.value = paths.value.map((path) => parseTagPath(path));
        await nextTick();
        if (foldRowEl && foldRowEl.scrollWidth > 0) {
            emit('loaded', foldRowEl.scrollWidth);
        }
    } catch {
        if (seq === codePathSeq) clear();
    }
};

// popover模式下，悬浮时加载tag信息
const loadPopoverTagInfo = async () => {
    const seq = ++codePathSeq;
    isPopoverVisible.value = true;

    try {
        if (props.code) {
            const tagInfos = await loadTagCodeInfos(splitCodes(props.code));
            if (seq !== codePathSeq) return;
            const merged = mergedCodePaths(tagInfos);
            if (merged.length > 0) {
                codePath.value = merged;
            }
        }

        if (paths.value.length === 0) {
            return;
        }

        const tagInfos = await loadTagPaths(paths.value);
        if (seq !== codePathSeq) return;
        popoverTagInfos.value = tagInfos;
        codePaths.value = paths.value.map((path) => parseTagPathWithInfo(path, popoverTagInfos.value));
    } catch {
        if (seq === codePathSeq) clear();
    }
};

const clear = () => {
    codePathSeq++;
    // 失焦/失败时清空展示，但保留 props.path 通道：popover 再次悬浮时可重新取数，
    // 若一并清掉 codePath，paths 计算属性变空，重试将永远提前 return
    codePath.value = props.path;
    codePaths.value = [];
};

const parseTagPath = (tagPath: string = '') => {
    return parseTagPathWithInfo(tagPath, allTagInfos);
};

const parseTagPathWithInfo = (tagPath: string = '', tagInfos: TagInfoMap) => {
    if (!tagPath) {
        return [];
    }
    const res: TagPathInfo[] = [];
    let codePath = '';
    const codes = tagPath.split('/');
    for (const code of codes) {
        codePath += code + '/';
        const typeAndCode = code.split('|');

        let tagInfo: TagPathInfo;
        if (typeAndCode.length == 1) {
            const tagCode = typeAndCode[0];
            if (!tagCode) {
                continue;
            }

            tagInfo = {
                type: TagResourceTypeEnum.Tag.value,
                code: typeAndCode[0],
                codePath: codePath,
                name: '',
            };
        } else {
            tagInfo = {
                type: typeAndCode[0],
                code: typeAndCode[1],
                codePath: codePath,
                name: '',
            };
        }

        const ti = tagInfos[codePath];
        if (ti) {
            tagInfo.name = ti.name;
        }

        res.push(tagInfo);
    }

    // 路径可能只由空段组成（如 "/"）：此时 res 为空，直接标记末段会取到 res[-1] 而抛错
    if (res.length) {
        res[res.length - 1].isEnd = true;
    }
    return res;
};

/** 当前折叠隐藏的前置段数（autoFold 关闭时恒为 0） */
const foldedCount = ref(0);
let foldRowEl: HTMLElement | null = null;
let foldObserver: ResizeObserver | null = null;
let settlingFold = false;
let foldAgain = false;

/** 当前隐藏段数：由容器宽度收敛而来，任何情况下至少保留末段 */
const hiddenCountOf = (path: TagPathInfo[]) => Math.min(foldedCount.value, Math.max(path.length - 1, 0));

/** 折叠出的前置段（悬浮提示用它回填被折叠的上下文） */
const foldedOf = (path: TagPathInfo[]) => path.slice(0, hiddenCountOf(path));

/** 行内可见段 */
const visibleOf = (path: TagPathInfo[]) => path.slice(hiddenCountOf(path));

/** 折叠段悬浮提示：按面包屑顺序拼接段名 */
const foldedTextOf = (path: TagPathInfo[]) =>
    foldedOf(path)
        .map((segment) => segment.name || segment.code)
        .join(' > ');

/** 行元素挂载/卸载：顺带重建尺寸观察，元素出现即触发一轮收敛 */
const bindFoldRow = (el: unknown) => {
    const target = ((el as { $el?: HTMLElement } | null)?.$el ?? (el as HTMLElement | null)) ?? null;
    if (target === foldRowEl) {
        return;
    }
    foldRowEl = target;
    foldObserver?.disconnect();
    foldObserver = null;
    if (target && props.autoFold && typeof ResizeObserver !== 'undefined') {
        foldObserver = new ResizeObserver(() => void settleFold());
        foldObserver.observe(target);
    }
    if (target) {
        void settleFold();
    }
};

/** 收敛调度：整个过程在微任务内完成，渲染不会出现「先折后展」的中间帧 */
const settleFold = async () => {
    if (!props.autoFold || props.showPopover) {
        return;
    }
    if (settlingFold) {
        foldAgain = true;
        return;
    }
    settlingFold = true;
    try {
        do {
            foldAgain = false;
            await convergeFold();
        } while (foldAgain);
    } finally {
        settlingFold = false;
    }
};

/**
 * 放得下判定：行自身不得横向溢出；宿主是选择框时（DbSelectTree 场景）库名标签
 * 也不得被挤压——库名由 EP 绝对定位的 placeholder 承载（脱离文档流、静默 ellipsis），
 * 被挤窄不会冒泡成任何祖先的 scrollWidth 溢出，必须单独测量，否则会「路径全展示、库名只剩一个字」
 */
const fitsRow = (el: HTMLElement) => {
    if (el.scrollWidth > el.clientWidth) {
        return false;
    }
    const label = el.closest('.el-select__wrapper')?.querySelector<HTMLElement>('.el-select__placeholder');
    // is-transparent：无值时的占位文案截断无妨；+1 容忍亚像素取整
    return !label || label.classList.contains('is-transparent') || label.scrollWidth <= label.clientWidth + 1;
};

/** 单轮收敛：先折到放得下，再回展到刚好放得下（保证折叠数最小），极限处保留末段 */
const convergeFold = async () => {
    await nextTick();
    const el = foldRowEl;
    const segments = codePaths.value[0] ?? [];
    if (!el || segments.length < 2) {
        return;
    }
    const maxHidden = segments.length - 1;
    for (let guard = 0; guard <= maxHidden + 2; guard++) {
        if (!fitsRow(el)) {
            if (foldedCount.value >= maxHidden) {
                // 只剩末段仍放不下：由外层省略号兜底，不再折
                return;
            }
            foldedCount.value += 1;
        } else if (foldedCount.value > 0) {
            foldedCount.value -= 1;
            await nextTick();
            if (!fitsRow(el)) {
                // 回展一段就放不下了：退回刚放得下的折数
                foldedCount.value += 1;
                return;
            }
            continue;
        } else {
            return;
        }
        await nextTick();
    }
};

// 内容变化（选中新库/段名异步到货）都从全展开重新收敛，折叠数始终取最小可用值
watch(
    () => codePaths.value,
    () => {
        if (props.showPopover || !props.autoFold) {
            return;
        }
        foldedCount.value = 0;
        void settleFold();
    }
);

// 卸载即断开尺寸观察并释放行元素引用：否则已卸载实例仍被 ResizeObserver 回调持有；
// 同时递增代际号使在途请求回来后不再写已卸载实例的状态
onBeforeUnmount(() => {
    codePathSeq++;
    foldObserver?.disconnect();
    foldObserver = null;
    foldRowEl = null;
});

/**
 * 获取所有标签路径信息，如 default/test1/1|machinecode -> ['default/', 'default/test1/', 'default/test1/1|machinecode']
 * @param codePath 标签路径
 * @returns 所有层级路径数组
 */
function getAllCodePath(codePath: string) {
    if (!codePath) return [];

    const parts = codePath.split('/');
    const result: string[] = [];
    let currentPath = '';

    for (const part of parts) {
        if (!part) {
            continue;
        }
        currentPath += part + '/';
        result.push(currentPath);
    }

    return result;
}

/** `code` 入参可以是逗号分隔的多个编码（列表把一行挂的多个编码一次传入） */
function splitCodes(codes: string): string[] {
    return codes
        .split(',')
        .map((code) => code.trim())
        .filter(Boolean);
}

/**
 * 完善标签路径信息：多个路径的层级段去重后交给合批加载器（同帧内多行合并成一次接口调用）
 */
async function loadTagPaths(codePaths: string[]) {
    const allCodePaths = new Set<string>();
    for (const codePath of codePaths) {
        for (const path of getAllCodePath(codePath)) {
            allCodePaths.add(path);
        }
    }
    return loadTagPathInfos([...allCodePaths]);
}
</script>

<style scoped>
.tag-path-fold-marker {
  cursor: default;
}

.tag-path-row {
  padding-bottom: 8px;
  border-bottom: 1px solid var(--el-border-color-lighter);
}
.tag-path-row:last-child {
  padding-bottom: 0;
  border-bottom: none;
}
</style>

<style>
/* 普通路径与 autoFold 路径都必须 nowrap：wrap 会把横向溢出藏成折行，
   loaded 事件就量不到真实内容宽，列宽也就无法自适应。
   子项模板在 TagPathItem 里，不在本组件 scoped 作用域内，故用非 scoped 块。 */
.el-row.tag-path-line {
  flex-wrap: nowrap;
  white-space: nowrap;
  /* 单行面包屑垂直居中：折叠分隔箭头是裸固定高 SvgIcon 子项，el-row 默认
     align-items:stretch 对固定高子项按顶对齐，会相对行高居中的文字项上偏。 */
  align-items: center;
}
.el-row.tag-path-line > * {
  flex-shrink: 0;
}
</style>
