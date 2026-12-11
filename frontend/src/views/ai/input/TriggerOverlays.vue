<template>
    <!-- 触发器浮层：通用列表菜单（技能）/ 面板模式（资源树），由注册表的 panelComponent 决定 -->
    <!-- 开合动效必须挂在「控制挂载的这一层」：浮层自己套 Transition + 父层 v-if 时，
         挂载那一刻 visible 已经是 true，退场时组件又被父层直接卸掉，
         进出两端都不会执行（实测 enter/leave 类从未出现过） -->
    <Transition name="trigger-menu">
        <TriggerMenu
            v-if="showMenu"
            ref="menuRef"
            :items="trigger.items"
            :selected-index="trigger.selectedIndex"
            :menu-style="trigger.menuStyle"
            @select="trigger.selectItem"
        />
    </Transition>
    <!-- 面板模式：组件与选中转换都由注册表提供（activeDef.panelComponent / onPanelSelect），
         新增面板型触发器只需注册一个组件，零模板改动 -->
    <Transition name="trigger-menu">
        <component
            :is="trigger.activeDef?.panelComponent"
            v-if="showPanel"
            ref="panelRef"
            :menu-style="trigger.menuStyle"
            :query="trigger.query"
            @select="trigger.selectPanel"
            @close="trigger.dismiss"
        />
    </Transition>
</template>

<script setup lang="ts">
/**
 * TriggerOverlays - 提示词编辑器的触发器浮层（技能菜单 / 资源树面板）
 *
 * 为什么独立成组件：这段浮层是编辑器能力的一部分，聊天输入框与表单里的提示词编辑器都要用。
 * 留在 ChatInput 模板里，第二个消费方就得复制一遍，而「新增触发类型时补哪儿」也会变成两处。
 *
 * 浮层根 DOM 直接写回 prompt.overlayEl（编辑器定位浮层时要同步读到它），因此这里传的是
 * usePromptEditor 的返回对象而不是拷贝出来的状态。
 */
import { computed, ref, watch } from 'vue';
import { TriggerMenu } from './triggers';
import type { TriggerPanelHandle } from './triggers/types';
import type { usePromptEditor } from './usePromptEditor';

const props = defineProps<{
    /** usePromptEditor 返回的编辑器句柄（含触发器状态与浮层元素槽位） */
    prompt: ReturnType<typeof usePromptEditor>;
}>();

const trigger = props.prompt.trigger;
const menuRef = ref<InstanceType<typeof TriggerMenu> | null>(null);

// 两个浮层互斥（isPanelMode 单源），各挂各的 Transition 所以写成两个 v-if 而非 v-else-if
const showMenu = computed(() => trigger.visible && !trigger.isPanelMode);
const showPanel = computed(() => trigger.visible && trigger.isPanelMode);

/**
 * 面板组件契约见 TriggerPanelHandle：至少 expose panelRef（浮层根 DOM），
 * 可选实现 moveCurrent/confirmCurrent 以拿到编辑器转发过来的方向键与 Enter。
 *
 * 这里不依赖任何具体面板组件的类型（否则「动态渲染」会被一个写死的 import 重新绑回资源树），
 * 键盘能力由句柄上的可选方法表达：面板没实现就自动退回「方向键照常打字」
 */
const panelRef = ref<TriggerPanelHandle | null>(null);

// 列表菜单与面板互斥渲染，谁在场谁就是定位与「点击外部」判定的参照元素。
// flush:'post'：模板 ref 在组件挂载后填充，必须在 DOM 更新完成后写回，
// 否则 useTriggerState.open 的 nextTick 里 start() 会拿不到浮层元素
watch(
    [menuRef, panelRef],
    ([menu, panel]) => {
        props.prompt.overlayEl.value = menu?.menuRef ?? panel?.panelRef ?? null;
        // 键盘句柄只属于面板：列表模式的选中索引由 useTriggerState 自管，不该被转发覆盖
        props.prompt.panelHandle.value = panel ?? null;
    },
    { flush: 'post' }
);
</script>
