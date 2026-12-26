package gormx

import (
	"context"
	"errors"
	"fmt"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/stringx"
	"reflect"
	"strings"
	"time"

	"gorm.io/gorm"
)

// updateAuditColumns 修改审计列（按实体是否真实拥有逐列判定，见 dropMissingAuditColumns）
var updateAuditColumns = []string{model.UpdateTimeColumn, model.ModifierColumn, model.ModifierIdColumn}

// withUpdateAuditColumns 为显式列清单补齐实体上存在且取值非零的修改审计列。
//
// 只补非零值：显式列清单会绕过 GORM 的「只写非零字段」语义，若把零值审计列也拼进去，
// 无操作者上下文的后台更新会把该行原来的修改人覆盖成空串。
func withUpdateAuditColumns(ctx context.Context, gdb *gorm.DB, dbModel model.ModelI, columns []string) ([]string, error) {
	statement := &gorm.Statement{DB: gdb}
	if err := statement.Parse(dbModel); err != nil {
		return nil, fmt.Errorf("parse %T schema: %w", dbModel, err)
	}
	listed := make(map[string]struct{}, len(columns))
	for _, column := range columns {
		listed[normalizeColumnRef(column)] = struct{}{}
	}
	rv := reflect.ValueOf(dbModel)
	result := append([]string(nil), columns...)
	for _, column := range updateAuditColumns {
		if _, ok := listed[column]; ok {
			continue
		}
		field := statement.Schema.FieldsByDBName[column]
		if field == nil {
			continue
		}
		if _, isZero := field.ValueOf(ctx, rv); isZero {
			continue
		}
		result = append(result, column)
	}
	return result, nil
}

// normalizeColumnRef 把表限定或驼峰写法的列引用归一到物理列名
func normalizeColumnRef(column string) string {
	if _, suffix, hasAlias := strings.Cut(column, "."); hasAlias {
		column = suffix
	}
	return stringx.Camel2Snake(strings.TrimSpace(column))
}

// addUpdateAuditColumns 为 map 形态的更新补齐修改审计。
//
// 与 addAuditColumns 的区别是这里**不覆盖调用方已显式给出的列**：更新补丁里写明的
// update_time/修改人有业务含义（如回填历史操作的执行时间），基座无权改写
func addUpdateAuditColumns(ctx context.Context, gdb *gorm.DB, dbModel model.ModelI, values map[string]any) error {
	if _, ok := values[model.UpdateTimeColumn]; !ok {
		values[model.UpdateTimeColumn] = time.Now()
	}
	if account := contextx.GetLoginAccount(ctx); account != nil {
		if _, ok := values[model.ModifierColumn]; !ok {
			values[model.ModifierColumn] = account.Username
		}
		if _, ok := values[model.ModifierIdColumn]; !ok {
			values[model.ModifierIdColumn] = account.Id
		}
	}
	return dropMissingAuditColumns(gdb, dbModel, values)
}

// freshModel 返回 dbModel 同类型的零值新实例。
//
// GORM 的更新/删除路径会把分配值回写到 Statement.Model 指向的对象上：若把仓储共享的模型模板
// 直接作为 Model 传入，一次更新就会把列值写进模板（并发下是数据竞争，模板主键一旦非零还会让
// 后续所有按条件更新/删除静默带上那个主键条件）。基座内部一律用零值新实例作 Model。
func freshModel(dbModel model.ModelI) model.ModelI {
	if isNilModel(dbModel) {
		return dbModel
	}
	t := reflect.TypeOf(dbModel)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return dbModel
	}
	fresh, ok := reflect.New(t).Interface().(model.ModelI)
	if !ok {
		return dbModel
	}
	return fresh
}

// addAuditColumns 补上更新时间与修改人，且只写该表真实存在的审计列。
//
// 审计列有无是实体选型的结果（DeletedModel 就没有 update_time/modifier），无条件写入会生成
// 不存在的列名直接报错。与 addUpdateAuditColumns 不同，这里会覆盖既有值：删除/恢复的归因必须
// 是本次操作人
func addAuditColumns(ctx context.Context, gdb *gorm.DB, dbModel model.ModelI, values map[string]any) error {
	values[model.UpdateTimeColumn] = time.Now()
	// 无登录账号时回落系统账号，与实体审计填充口径一致：留着上一次的修改人，会让这次
	// 删除/恢复看起来是「最后编辑这行的人干的」，审计归因因此失真
	account := contextx.GetLoginAccount(ctx)
	if account == nil {
		account = model.SysAccount
	}
	values[model.ModifierColumn] = account.Username
	values[model.ModifierIdColumn] = account.Id
	return dropMissingAuditColumns(gdb, dbModel, values)
}

// dropMissingAuditColumns 删除实体表不存在的审计列。
//
// 直接查 schema 的字段表而不是构建整表列集合：审计列只需逐个确认存在性。
// schema 解析走 GORM 的类型级缓存，同类型重复解析无额外开销；解析失败时如实报错
// 而不是猜：拿不到 schema 事实就静默丢审计列，与静默写不存在的列同样是数据完整性事故
func dropMissingAuditColumns(gdb *gorm.DB, dbModel model.ModelI, values map[string]any) error {
	statement := &gorm.Statement{DB: gdb}
	if err := statement.Parse(dbModel); err != nil {
		return fmt.Errorf("parse %T schema: %w", dbModel, err)
	}
	for _, column := range updateAuditColumns {
		if _, ok := statement.Schema.FieldsByDBName[column]; !ok {
			delete(values, column)
		}
	}
	return nil
}

// ErrUnknownColumn 更新里出现了该表不存在的列。
//
// 列名写错不能被静默接受：GORM 会把 map 里查不到对应字段的键当作物理列名直接拼进 SET 子句，
// 于是「写错的列名」变成「运行期 SQL 报错」或更糟——写进了另一个名字相近的合法列
var ErrUnknownColumn = errors.New("unknown column for this model")

// ValidateColumns 校验给定的列名是否都是该实体表真实存在的列
func ValidateColumns(dbModel model.ModelI, columns []string) error {
	if len(columns) == 0 {
		return nil
	}
	statement := &gorm.Statement{DB: DB(context.Background())}
	if err := statement.Parse(dbModel); err != nil {
		// schema 解析失败即实体定义错误，报错而非放行：放行会让列校验空转，
		// 「列不存在」的拦截因此静默失效
		return fmt.Errorf("parse %T schema: %w", dbModel, err)
	}
	for _, column := range columns {
		// 表限定列（t.status）只校验列名部分
		name := column
		if _, suffix, hasAlias := strings.Cut(column, "."); hasAlias {
			name = suffix
		}
		if _, ok := statement.Schema.FieldsByDBName[name]; !ok {
			return fmt.Errorf("%w: %s on table %s", ErrUnknownColumn, name, statement.Schema.Table)
		}
	}
	return nil
}

// isValidUpdateValues 校验实体形态的更新值。
//
// 形态不对时绝不能原样交给 GORM：values 与 Model 不是同一对象时，GORM 会把主键当普通列放进
// SET 子句，等于允许调用方搬动主键
func isValidUpdateValues(values any, dbModel model.ModelI) bool {
	if isNilModel(values) || isNilModel(dbModel) {
		return false
	}
	// 实体形态要求与目标模型同为一种实体，避免拿 A 实体去更新 B 表
	valuesType, modelType := indirectType(values), indirectType(dbModel)
	return valuesType != nil && modelType != nil && valuesType == modelType
}

// isNilModel 判断值是否为空接口或 nil 指针：nil 指针的方法提升会直接解引用而 panic
func isNilModel(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	return rv.Kind() == reflect.Pointer && rv.IsNil()
}

// indirectType 取掉指针后的结构体类型，非结构体返回 nil
func indirectType(v any) reflect.Type {
	if v == nil {
		return nil
	}
	rt := reflect.TypeOf(v)
	for rt != nil && rt.Kind() == reflect.Pointer {
		rt = rt.Elem()
	}
	if rt == nil || rt.Kind() != reflect.Struct {
		return nil
	}
	return rt
}
