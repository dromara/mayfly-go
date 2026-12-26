package sqlexec

import (
	"context"

	accessapp "mayfly-go/internal/access/application"
	accessentity "mayfly-go/internal/access/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/errorx"
)

// 表级/列级 ACL 配置面的公共骨架：两个配置面只在对象种类、模式构造与冲突判等上
// 有差异，其余（归属校验、同库同类下先保存后清理旧规则、清单/按 id 取/删除）共用
// 同一套实现，避免两份代码各自漂移。

// getAclDbCode 取库编码并校验库存在（不存在返回业务错误）。
func (a *tableAclAppImpl) getAclDbCode(ctx context.Context, dbCode string) (string, error) {
	db, err := a.dbRepo.GetByCode(ctx, dbCode)
	if err != nil {
		return "", err
	}
	if db == nil || db.Code == "" {
		return "", errorx.NewBiz("db not found")
	}
	return db.Code, nil
}

// ensureAclBelongs 更新（id != 0）时校验策略归属：策略表同时承载其它对象种类与其它库的
// 规则，不能只凭 id 改写。
func (a *tableAclAppImpl) ensureAclBelongs(ctx context.Context, id uint64, kind, dbCode, errMsg string) error {
	if id == 0 {
		return nil
	}
	existing, err := a.policyApp.GetById(ctx, id)
	if err != nil {
		return err
	}
	if existing == nil || existing.ObjectKind != kind || existing.ScopeRef != dbCode {
		return errorx.NewBiz(errMsg)
	}
	return nil
}

// cleanupAclConflicts 清理同库同类下与本次归一化对象冲突的旧规则。
//
// 调用方必须先保存新规则再调用本函数：先删后写会在保存失败时丢掉已有保护；写成功后再
// 清理最多短暂并存，conflict 判等保证不会留下两条等价规则。
func (a *tableAclAppImpl) cleanupAclConflicts(ctx context.Context, records []*accessentity.PolicyRecord, keepId uint64, conflict func(*accessentity.PolicyRecord) bool) error {
	for _, record := range records {
		if record.Id == keepId || !conflict(record) {
			continue
		}
		if err := a.policyApp.Delete(ctx, record.Id); err != nil {
			return err
		}
	}
	return nil
}

// listAclByScope 某库某对象种类的规则清单（列表 VO 由 toVO 转换）；库不存在返回空清单。
func listAclByScope[T any](ctx context.Context, dbRepo dbCodeReader, policyApp accessapp.PolicyRecordApp, dbCode, kind string, toVO func(dbCode string, record *accessentity.PolicyRecord) T) ([]T, error) {
	db, err := dbRepo.GetByCode(ctx, dbCode)
	if err != nil {
		return nil, err
	}
	if db == nil || db.Code == "" {
		return []T{}, nil
	}
	records, err := policyApp.ListByScope(ctx, int8(tagentity.TagTypeDb), db.Code, kind)
	if err != nil {
		return nil, err
	}
	res := make([]T, 0, len(records))
	for _, record := range records {
		res = append(res, toVO(db.Code, record))
	}
	return res, nil
}

// getAclByID 按 id 取一条指定对象种类的规则；不是该种类时返回 nil。
// 取到后仍校验归属库可读（与查询列表同一仓储口径）。
func getAclByID[T any](ctx context.Context, dbRepo dbCodeReader, policyApp accessapp.PolicyRecordApp, id uint64, kind string, toVO func(dbCode string, record *accessentity.PolicyRecord) T) (T, error) {
	var zero T
	record, err := policyApp.GetById(ctx, id)
	if err != nil {
		return zero, err
	}
	if record == nil || record.ObjectKind != kind {
		return zero, nil
	}
	if _, err := dbRepo.GetByCode(ctx, record.ScopeRef); err != nil {
		return zero, err
	}
	return toVO(record.ScopeRef, record), nil
}

// deleteAclByID 删除指定对象种类的规则；不是该种类时为幂等空操作。
func deleteAclByID(ctx context.Context, policyApp accessapp.PolicyRecordApp, id uint64, kind string) error {
	record, err := policyApp.GetById(ctx, id)
	if err != nil {
		return err
	}
	if record == nil || record.ObjectKind != kind {
		return nil
	}
	return policyApp.Delete(ctx, id)
}
