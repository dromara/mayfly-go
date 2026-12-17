package application

import (
	accessentity "mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/db/application/sqlexec"
	"mayfly-go/internal/pkg/consts"
)

// RegisterAccessKinds 注册库模块的子资源种类（启动期一次）。
//
// 谁声明种类谁负责三件事：可挂载的父资源类型、受理的动作、没命中策略时的默认效果。
// 这里默认效果一律 defer：没配合规策略时交回资源树判定，与升级前的可达性语义完全一致，
// 「升级即断供」不会发生；要收紧到「没配就拒绝」的种类（如密钥）自行声明 deny，不能共用一个默认值。
//
// 表名/列名在方言间会大小写漂移（MySQL 大小写不敏感、PG 折叠小写、SQL Server 依排序规则），
// 判定一律忽略大小写：区分大小写等于给出一条「换个大写就绕过」的通道。
func RegisterAccessKinds() {
	for _, kind := range []*accessentity.ObjectKind{
		{
			Key:           sqlexec.AccessKindDbTable,
			Parent:        []int8{consts.ResourceTypeDbName},
			Actions:       []accessentity.Action{accessentity.ActionAccess},
			DefaultEffect: accessentity.DefaultDefer,
			Matcher:       accessentity.MatchGlob,
			// 与数据面/ACL 配置面共用同一个归一化函数：去 schema、引号与大小写差异。
			Normalize:    sqlexec.NormalizeTableName,
			NormalizeKey: "db-table",
			FilterMode:   accessentity.FilterNone,
			// 表名是可枚举集合：配置页按结构化字段 table 渲染表选择器（真实表清单 + 通配输入），
			// 存库为 {"table":"t_order"}（允许 * / t_*）。
			Pattern: accessentity.PatternSpec{
				Fields: []accessentity.PatternField{
					{Key: "table", Candidates: accessentity.CandidatesDbTables, Wildcard: true},
				},
				QuickAdd: []string{"*", "t_*"},
				Codec:    dbTablePatternCodec{},
				CodecKey: "db.table",
			},
		},
		{
			// db.row 承载行级谓词：Pattern 是表名，Filter 是 SQL 谓词；效果固定 allow，
			// 且谓词必填（没有谓词的 db.row allow 没有语义，应改用 db.table）。
			// AllowListExempt：行级 allow 表达的是「命中表按谓词过滤」，数据面 RowFilters
			// 只处理命中的表；不参与 allow-list 默认拒绝，避免未配置行策略的其他表被判
			// default deny（Explain 与数据面口径分叉）。
			Key:             sqlexec.AccessKindDbRow,
			Parent:          []int8{consts.ResourceTypeDbName},
			Actions:         []accessentity.Action{accessentity.ActionAccess},
			DefaultEffect:   accessentity.DefaultDefer,
			Matcher:         accessentity.MatchGlob,
			Normalize:       sqlexec.NormalizeTableName,
			NormalizeKey:    "db-table",
			FilterMode:      accessentity.FilterRequired,
			AllowListExempt: true,
			// 对象名仍是表名（谓词在 Filter 字段）：字段声明与 db.table 同源，不给它单独的源键
			Pattern: accessentity.PatternSpec{
				Fields: []accessentity.PatternField{
					{Key: "table", Candidates: accessentity.CandidatesDbTables, Wildcard: true},
				},
				Codec:    dbTablePatternCodec{},
				CodecKey: "db.row",
			},
		},
		{
			Key:           sqlexec.AccessKindDbColumn,
			Parent:        []int8{consts.ResourceTypeDbName},
			Actions:       []accessentity.Action{accessentity.ActionAccess},
			DefaultEffect: accessentity.DefaultDefer,
			Matcher:       accessentity.MatchGlob,
			// 列对象名是「表.列」：两侧分别归一化，schema 限定模式同样能命中。
			Normalize:    sqlexec.NormalizeColumnObject,
			NormalizeKey: "db-column",
			FilterMode:   accessentity.FilterNone,
			// 列名分层：限定符是表名，分隔符是 "."。必须显式声明——否则集合/名字级判定
			// （无列清单的产物出口、带表归属的遮盖）会把「表.列」当成一个不可拆的整体名，
			// 表级限定规则会静默失效（该遮的列不遮）。
			QualifierSep: ".",
			// 两段式结构化模式（表 → 列）：存库为 {"table":"t_order","column":"phone"}，
			// 配置页按字段声明渲染「表 → 列」级联构造器，不再用单一标签输入框。
			Pattern: accessentity.PatternSpec{
				Fields: []accessentity.PatternField{
					{Key: "table", Candidates: accessentity.CandidatesDbTables, Wildcard: true},
					{Key: "column", Candidates: accessentity.CandidatesDbColumns, Wildcard: true},
				},
				Codec:    dbColumnPatternCodec{},
				CodecKey: "db.column",
			},
		},
	} {
		// 幂等注册：同一个进程内重复调用（测试、多次装配）不重复注册，
		// 但两份声明不一致时必须 panic（不能静默采用先到的那份）；键带模块前缀（db.table），
		// 不会与其他模块的同名概念相撞。
		accessentity.EnsureKind(kind)
	}
}
