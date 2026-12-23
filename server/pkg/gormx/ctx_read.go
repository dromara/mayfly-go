package gormx

import (
	"context"
	"mayfly-go/pkg/model"
)

// TranslateNotFound 把驱动层的「未找到记录」翻译成基座哨兵 model.ErrNotFound（保留原错误链）。
//
// 导出给「自带仓储、不走 base.RepoImpl」的模块复用，避免各模块再写一份同义实现。
func TranslateNotFound(err error) error { return translateNotFound(err) }

// GetByCondCtx 同 GetByCond，但使用 ctx 绑定的事务连接。
//
// 事务内读取本事务刚写入的行必须用它：非 ctx 版本走连接池，读不到未提交数据，
// 会把「刚写完又查不到」误判成不存在（典型后果：先查重再写入的幂等判断失效）。
func GetByCondCtx(ctx context.Context, dbModel model.ModelI, cond *model.QueryCond) error {
	dest, err := condDest(cond)
	if err != nil {
		return err
	}
	return translateNotFound(NewQuery(dbModel, cond).genGdbOn(DB(ctx)).First(dest).Error)
}

// GetByIdCtx 同 GetById，但使用 ctx 绑定的事务连接（语义见 GetByCondCtx）。
func GetByIdCtx(ctx context.Context, dbModel model.ModelI, id uint64, cols ...string) error {
	return translateNotFound(NewQuery(dbModel, model.NewCond().Columns(cols...).EqStrict(model.IdColumn, id)).genGdbOn(DB(ctx)).First(dbModel).Error)
}

// SelectByCondCtx 同 SelectByCond，但使用 ctx 绑定的事务连接（语义见 GetByCondCtx）。
func SelectByCondCtx(ctx context.Context, dbModel model.ModelI, cond *model.QueryCond) error {
	dest, err := condDest(cond)
	if err != nil {
		return err
	}
	return NewQuery(dbModel, cond).genGdbOn(DB(ctx)).Find(dest).Error
}
