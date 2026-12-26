import { CircleNodeModel, RectNode, RectNodeModel, h } from '@logicflow/core';
import { HisProcinstOpState, ProcinstTaskStatus } from '@/views/flow/enums';
import type { NodeOpLog } from '@/views/flow/types';

/**
 * 审批类节点（人工任务 / AI 任务）共享模型与视图工厂。
 *
 * 两类节点的尺寸（100×60, r=5）与执行态描边规则（通过=绿 / 驳回=橙 / 其他完成态=红 /
 * 失败=红 / 其他=按节点类型的默认色）完全相同，差异只有「默认描边色」与「左上角图标」。
 * 差异经抽象属性 / 工厂参数注入，不再在 usertask 与 aitask 各抄一份。
 */
export abstract class ApprovalTaskNodeModel extends RectNodeModel {
    /** 无审批记录 / 进行中时的默认描边色（由具体节点类型提供） */
    protected abstract readonly defaultStroke: string;

    initNodeData(data: any) {
        super.initNodeData(data);
        this.width = 100;
        this.height = 60;
        this.radius = 5;
    }

    getNodeStyle() {
        const style = super.getNodeStyle();
        const properties = this.properties;

        const opLog = properties.opLog as NodeOpLog | undefined;
        if (!opLog) {
            return style;
        }

        if (opLog.state == HisProcinstOpState.Completed.value && opLog.extra) {
            if (opLog.extra.approvalResult == ProcinstTaskStatus.Pass.value) {
                style.stroke = 'green';
            } else if (opLog.extra.approvalResult == ProcinstTaskStatus.Back.value) {
                style.stroke = '#e6a23c';
            } else {
                style.stroke = 'red';
            }
        } else if (opLog.state == HisProcinstOpState.Failed.value) {
            style.stroke = 'red';
        } else {
            style.stroke = this.defaultStroke;
        }

        return style;
    }
}

export interface TaskNodeIcon {
    /** 节点左上角图标的 SVG path 列表 */
    paths: Array<{ d: string; useStrokeFill?: boolean }>;
    /** 图标相对节点左上角的偏移（默认 0） */
    offset?: number;
}

/** 构造审批类节点的 View：圆角矩形框 + 左上角图标（图标路径/位置由具体节点提供） */
export function createApprovalTaskView(icon: TaskNodeIcon) {
    return class ApprovalTaskNodeView extends RectNode {
        getShape() {
            const { model } = this.props;
            const { x, y, width, height, radius } = model;
            const style = model.getNodeStyle();
            const offset = icon.offset ?? 0;

            return h('g', {}, [
                h('rect', {
                    ...style,
                    x: x - width / 2,
                    y: y - height / 2,
                    width,
                    height,
                    rx: radius,
                    ry: radius,
                }),
                h(
                    'svg',
                    {
                        x: x - width / 2 + offset,
                        y: y - height / 2 + offset,
                        width: 20,
                        height: 20,
                        viewBox: '0 0 1024 1024',
                    },
                    icon.paths.map((p) => h('path', p.useStrokeFill ? { fill: style.stroke, d: p.d } : { d: p.d }))
                ),
            ]);
        }
    };
}

/** 圆形端点节点（开始 / 结束）共享模型：半径 20，执行态按完成/失败着色 */
export class CircleEndpointNodeModel extends CircleNodeModel {
    initNodeData(data: any) {
        super.initNodeData(data);
        this.r = 20;
    }

    getNodeStyle() {
        const style = super.getNodeStyle();
        const opLog = this.properties.opLog as NodeOpLog | undefined;
        if (!opLog) {
            return style;
        }

        if (opLog.state == HisProcinstOpState.Completed.value) {
            style.stroke = 'green';
        } else if (opLog.state == HisProcinstOpState.Failed.value) {
            style.stroke = 'red';
        } else {
            style.stroke = 'rgb(24, 125, 255)';
        }

        return style;
    }
}
