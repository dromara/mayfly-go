package application

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"mayfly-go/internal/resource/domain/entity"
	"mayfly-go/internal/resource/domain/repository"
	"mayfly-go/internal/resource/imsg"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
)

// rebuildFinishTimeout 重建终态落库超时（与请求取消解耦，避免客户端断开导致类型永久停留 rebuilding）
const rebuildFinishTimeout = 5 * time.Second

// rebuildTaskKey 索引重建任务的确定性标识：类型 + 属性 + 决定重建逻辑的能力位。
// 同一任务的重试（如 failed 后重新保存定义）标识不变，检查点可以续跑；任一能力位变化
// 等于换了重建逻辑（唯一冲突检查有无、索引行是否生成），续跑旧前缀会留下不一致的索引，
// 必须重置为全量重建
func rebuildTaskKey(typ int8, def *entity.ResourceAttrDef) string {
	return fmt.Sprintf("rebuild:%d:%s:s%d:u%d", typ, def.AttrKey, b2i(def.Searchable), b2i(def.UniqueAttr))
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// claimRebuildStates 在属性定义落库事务内抢占受影响类型的重建状态：
// 仅非 rebuilding 状态可抢占成功，并发保存/删除会得到 ErrTypeStateNotReady
func (s *attrDefAppImpl) claimRebuildStates(ctx context.Context, affected []int8, def *entity.ResourceAttrDef) error {
	now := time.Now()
	for _, typ := range affected {
		rt, err := getRuntime(typ)
		if err != nil {
			return err
		}
		st, err := s.stateRepo.Get(ctx, typ)
		if err != nil {
			if !errors.Is(err, model.ErrNotFound) {
				return err
			}
			st = &entity.ResourceTypeState{ResourceType: typ, SchemaVersion: ComputeSchemaVersion(&rt.def, nil)}
		}
		taskKey := rebuildTaskKey(typ, def)
		if st.TaskKey != taskKey {
			// 换任务（属性能力位变化或首次触发）：旧检查点对新逻辑无意义，重置为全量重建
			st.Cursor = ""
		}
		st.TaskKey = taskKey
		st.State = entity.TypeStateRebuilding
		st.LastError = ""
		started := now
		st.StartedAt = &started
		st.FinishedAt = nil
		claimed, err := s.stateRepo.StartRebuild(ctx, st)
		if err != nil {
			return err
		}
		if !claimed {
			return newAttrErr(ErrTypeStateNotReady, imsg.ErrTypeStateNotReady, "resource type is under maintenance, please retry later")
		}
	}
	return nil
}

// runTypeRebuild 按已抢占的 rebuilding 状态执行某类型的索引重建并落终态（状态机：rebuilding → ready / failed）。
// 状态非 ready 期间该类型保存与筛选 fail-closed（由资源保存/筛选入口检查）。
//
// 重建按主键键集分批、批间各自提交，每批提交后把检查点（已持久化位置的末行 id）落进状态行：
// 进程中断/失败后 Cursor 即断点，重新触发同一任务（TaskKey 相同）从断点续跑而不必全量重来。
// 终态落库使用不受请求取消影响的独立 ctx：客户端断开也必须把 rebuilding 落成 ready/failed。
func (s *attrDefAppImpl) runTypeRebuild(ctx context.Context, typ int8, def *entity.ResourceAttrDef) error {
	rt, err := getRuntime(typ)
	if err != nil {
		return err
	}
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rebuildFinishTimeout)
	defer cancel()
	st, err := s.stateRepo.Get(finishCtx, typ)
	if err != nil {
		return err
	}
	runErr := s.rebuildAttrIndex(ctx, st, typ, def)

	finish := time.Now()
	st.FinishedAt = &finish
	if runErr != nil {
		st.State = entity.TypeStateFailed
		st.LastError = truncateErr(runErr.Error(), maxLastErrorLen)
		if saveErr := s.stateRepo.Save(finishCtx, st); saveErr != nil {
			logx.Errorf("resource type %d: persist failed rebuild state: %v", typ, saveErr)
		}
		return runErr
	}
	defs, derr := attrDefsByType(finishCtx, s.attrDefRepo, typ)
	if derr != nil {
		st.State = entity.TypeStateFailed
		st.LastError = truncateErr(derr.Error(), maxLastErrorLen)
		if saveErr := s.stateRepo.Save(finishCtx, st); saveErr != nil {
			logx.Errorf("resource type %d: persist failed rebuild state: %v", typ, saveErr)
		}
		return derr
	}
	st.State = entity.TypeStateReady
	st.SchemaVersion = ComputeSchemaVersion(&rt.def, filterCustomDefs(defs, typ))
	// TaskKey 保留：同一任务下次失败中断时检查点才有归属（与当前定义能力一致才可续跑）；
	// Cursor 清空：已全部完成，下次从头触发同一任务时全量重建（处理新增资源）
	st.Cursor = ""
	st.LastError = ""
	return s.stateRepo.Save(finishCtx, st)
}

// rebuildAttrIndex 分批重建索引直到遍历完该类型全部存活资源。
//
// 起点 = 检查点（断点续跑），每批一个独立事务：先删本 id 区间的索引行再逐行重建，因此
// 崩溃于「批已提交、检查点未落库」的窗口时，续跑会整批重做且结果一致（先删后插幂等）。
// 检查点只记录已提交批次的末行 id（写进度而非读进度），中断不会跳过任何行。
//
// 全量起点（无检查点）时旧索引行不可信（值可能已变），首批事务先整体删旧再重建本批——
// 两者同事务，不存在「删了前缀又中断、续跑跳过前缀」的窗口；续跑起点则信任前缀：
// 任务键含能力位，前缀行与当前重建逻辑同形，整体删反而会把已提交前缀清掉又跳过不重建
func (s *attrDefAppImpl) rebuildAttrIndex(ctx context.Context, st *entity.ResourceTypeState, typ int8, def *entity.ResourceAttrDef) error {
	if !def.Searchable {
		// 索引能力已关闭/尚未开启：清空即完成，无逐行重建（非可检索任务不会带检查点续跑）
		return attrIndexDeleteByTypeAttr(ctx, s.indexRepo, typ, def.AttrKey)
	}
	startId, err := parseRebuildCursor(st.Cursor)
	if err != nil {
		// 检查点坏损宁可报错也不猜起点（猜小重复重建无害但掩盖问题，猜大静默漏行）
		return err
	}
	for from := startId; ; {
		var lastId uint64
		batchEmpty := false
		runErr := base.Tx(ctx, func(txCtx context.Context) error {
			if from == 0 {
				// 全量起点：首批事务内整体删旧，unique 属性的后续查重依赖旧行已清场
				if derr := attrIndexDeleteByTypeAttr(txCtx, s.indexRepo, typ, def.AttrKey); derr != nil {
					return derr
				}
			}
			page, perr := s.resourceRepo.PageByCond(txCtx,
				model.NewCond().Eq("type", typ).Gt(model.IdColumn, from).OrderByAsc(model.IdColumn),
				model.PageParam{PageNum: 1, PageSize: resourceMaintainBatchSize})
			if perr != nil {
				return perr
			}
			if page == nil || len(page.List) == 0 {
				batchEmpty = true
				return nil
			}
			// 先删本区间索引行再重建：覆盖「批内部分插入后回滚失败」的残留，保证重做幂等
			codes := make([]string, 0, len(page.List))
			for _, r := range page.List {
				codes = append(codes, r.Code)
			}
			if derr := s.indexRepo.DeleteByCond(txCtx, model.NewCond().
				Eq("resource_type", typ).Eq("attr_key", def.AttrKey).In("resource_code", codes)); derr != nil {
				return derr
			}
			for _, r := range page.List {
				if ierr := s.rebuildOneAttrIndex(txCtx, r, def); ierr != nil {
					return ierr
				}
				lastId = r.Id
			}
			return nil
		})
		if runErr != nil {
			return runErr
		}
		if batchEmpty {
			return nil
		}
		// 批已提交，推进检查点（落库失败同样中断，续跑重做最后一批无害）
		st.Cursor = strconv.FormatUint(lastId, 10)
		if serr := s.stateRepo.Save(ctx, st); serr != nil {
			return serr
		}
		from = lastId
	}
}

// parseRebuildCursor 检查点字符串 → 起始主键；空检查点表示从头开始
func parseRebuildCursor(cursor string) (uint64, error) {
	if strings.TrimSpace(cursor) == "" {
		return 0, nil
	}
	id, err := strconv.ParseUint(strings.TrimSpace(cursor), 10, 64)
	if err != nil {
		return 0, newAttrErr(ErrInvalidAttr, imsg.ErrAttrRebuildCursorInvalid, fmt.Sprintf("invalid rebuild checkpoint %q", cursor), "cursor", cursor)
	}
	return id, nil
}

// resourceMaintainBatchSize 定义变更清理/重建时按主键分批遍历的批大小（包内变量供测试压低验证续跑边界）
var resourceMaintainBatchSize = 200

// forEachResourceOfType 按主键键集遍历某类型存活资源，逐批处理避免整表加载进内存。
// fn 返回错误立即终止并透传。
//
// 用键集（Gt id）而不是页号：服务端若压缩单页大小，页号分页会整段跳过行，
// 而本遍历会改写资源行（清理已删除属性的残留值），漏行等于留下脏数据。
func forEachResourceOfType(ctx context.Context, repo repository.Resource, typ int8, fn func(r *entity.Resource) error) error {
	from := uint64(0)
	for {
		page, err := repo.PageByCond(ctx,
			model.NewCond().Eq("type", typ).Gt(model.IdColumn, from).OrderByAsc(model.IdColumn),
			model.PageParam{PageNum: 1, PageSize: resourceMaintainBatchSize})
		if err != nil {
			return err
		}
		if page == nil || len(page.List) == 0 {
			return nil
		}
		lastId := from
		for _, r := range page.List {
			if err := fn(r); err != nil {
				return err
			}
			lastId = r.Id
		}
		from = lastId
	}
}

func truncateErr(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if len(s) <= max {
		return s
	}
	// 按 UTF-8 字符边界截断，避免切坏多字节字符导致日志/前端乱码
	cut := 0
	for i := range s {
		if i > max {
			break
		}
		cut = i
	}
	return s[:cut]
}

// rebuildOneAttrIndex 为单个资源重建某自定义属性的索引行（含唯一性校验）
func (s *attrDefAppImpl) rebuildOneAttrIndex(ctx context.Context, r *entity.Resource, def *entity.ResourceAttrDef) error {
	custom := entity.CustomExtra(r.Extra)
	v, ok := custom[def.AttrKey]
	if !ok || v == nil {
		return nil
	}
	// 与单资源重建共用同一份索引行构造逻辑（buildAttrIndexRows）
	for _, row := range buildAttrIndexRows(r, def.AttrKey, def.DataType, v, def.UniqueAttr) {
		if row.UniqHash != nil {
			dup, err := attrIndexExistsDuplicate(ctx, s.indexRepo, r.Type, def.AttrKey, *row.UniqHash, r.Code)
			if err != nil {
				return err
			}
			if dup {
				return newAttrErr(ErrAttrValueDuplicate, imsg.ErrAttrValueDuplicate, fmt.Sprintf("attr %q value %q duplicate", def.AttrKey, row.StrVal), "key", def.AttrKey, "value", row.StrVal)
			}
		}
		if err := s.indexRepo.Insert(ctx, row); err != nil {
			// 本步只写索引表：认不出约束的唯一冲突同样只可能是属性唯一值重复
			if kind := uniqueConflictOf(err); kind == conflictAttrIndex || kind == conflictUnknown {
				return newAttrErr(ErrAttrValueDuplicate, imsg.ErrAttrValueDuplicate, fmt.Sprintf("attr %q value duplicate", def.AttrKey), "key", def.AttrKey)
			}
			return err
		}
	}
	return nil
}
