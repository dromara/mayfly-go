package application

import (
	"context"
	"time"

	"mayfly-go/internal/resource/domain/entity"
	"mayfly-go/pkg/logx"
)

// rebuildStaleAfter rebuilding 状态超过该时长未推进即视为中断（重建每批都刷新 UpdatedAt）
const rebuildStaleAfter = 10 * time.Minute

// RecoverInterruptedRebuild 启动期中断自愈：重建状态在事务外先落库（rebuilding），进程被杀会让它
// 永久停留该状态，使该类型保存/筛选 fail-closed 且无恢复入口，因此把 rebuilding 且长时间未推进的
// 状态重置为 failed（failed 可重新保存定义触发重试）。
//
// 判据是「停止推进」而不是「本机重启」：多实例下别的实例可能正在跑同一类型的重建，状态行没有实例
// 归属可依据，全表重置会让对端与本机各按自己的游标删插同一区间。重建每批都刷新 UpdatedAt，故按
// 落后时长判定。Cursor 保留：任务键确定（类型+属性+能力位），能力未变时重试从断点续跑。
func (s *attrDefAppImpl) RecoverInterruptedRebuild(ctx context.Context) error {
	list, err := s.stateRepo.ListAll(ctx)
	if err != nil {
		return err
	}
	for _, st := range list {
		if st.State != entity.TypeStateRebuilding {
			continue
		}
		// 仍在推进的重建属于其它实例，不能替它判失败
		if st.UpdatedAt != nil && time.Since(*st.UpdatedAt) < rebuildStaleAfter {
			continue
		}
		st.State = entity.TypeStateFailed
		st.LastError = truncateErr("index rebuild interrupted by process restart; re-save the attr definition to resume from checkpoint", maxLastErrorLen)
		finish := time.Now()
		st.FinishedAt = &finish
		if err := s.stateRepo.Save(ctx, st); err != nil {
			return err
		}
		logx.Warnf("resource type %d: reset interrupted index rebuild state to failed (checkpoint kept: %q)", st.ResourceType, st.Cursor)
	}
	return nil
}
