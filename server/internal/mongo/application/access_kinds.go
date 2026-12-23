package application

// 对象种类注册：mongo.collection。
//
// 扩展方式（新增一个 mongo 侧对象种类的标准步骤）：
//  1. 在这里注册种类：Key 全局唯一、Parent 声明所属资源类型、Actions 声明受理动作、
//     DefaultEffect=defer（无命中交给资源树兜底）、Matcher/Normalize 声明对象名语义；
//  2. 同批接线判定点（数据面入口、清单过滤、命令控制台），并补源码守卫测试。
// 只注册不接线会让配置面显示已生效、实际无人查询该 kind（静默空转）。

import (
	"strings"

	accessentity "mayfly-go/internal/access/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
)

// AccessKindMongoCollection 集合对象种类：名字 = 库名.集合名（大小写敏感）
const AccessKindMongoCollection = "mongo.collection"

// AccessKindMongoRow 行级过滤种类：Pattern 是库名.集合名，Filter 是 Mongo 过滤文档 JSON。
// 效果固定 allow、谓词必填（没有谓词的 allow 没有语义，应改用 mongo.collection）；
// AllowListExempt：行级 allow 只表达「命中集合按过滤文档裁剪可见行」，不切换白名单默认拒绝。
const AccessKindMongoRow = "mongo.row"

// RegisterAccessKinds 注册 mongo.collection（幂等，由 mongo InitIoc 在启动期调用）
func RegisterAccessKinds() {
	// 幂等注册：已注册时校验声明一致，不一致直接 panic（不得静默采用先到的那份）。
	// 不声明 QualifierSep：「库.集合」是完整对象名，集合判定不得把它拆成「库 + 集合」。
	accessentity.EnsureKind(&accessentity.ObjectKind{
		Key:           AccessKindMongoCollection,
		Parent:        []int8{int8(tagentity.TagTypeMongo)},
		Actions:       []accessentity.Action{accessentity.ActionAccess},
		DefaultEffect: accessentity.DefaultDefer,
		Matcher:       accessentity.MatchGlob,
		// 集合名大小写敏感：只去首尾空白，不转小写
		Normalize:    strings.TrimSpace,
		NormalizeKey: "trim",
		FilterMode:   accessentity.FilterNone,
		// 集合对象名是「库.集合」：结构化字段拆为 database + collection，配置页按 库 → 集合
		// 两级渲染；存库为 {"database":"app","collection":"users"}。
		// JoinSep 必须显式声明：本种类刻意不声明 QualifierSep（判定不得拆「库.集合」），
		// 没有它就拼不出分层名（注册表自检会拦下这种组合）。
		Pattern: accessentity.PatternSpec{
			Fields: []accessentity.PatternField{
				{Key: "database", Candidates: accessentity.CandidatesMongoDatabases, Wildcard: true},
				{Key: "collection", Candidates: accessentity.CandidatesMongoCollections, Wildcard: true},
			},
			JoinSep:  ".",
			Codec:    mongoCollectionPatternCodec{},
			CodecKey: "mongo.collection",
		},
	})

	// mongo.row：Pattern 是库名.集合名（与 mongo.collection 同构），Filter 是 Mongo 过滤文档 JSON。
	// 与 db.row 同一设计：只接受 allow + 必填 Filter，不参与白名单默认拒绝（数据面只处理命中集合）。
	accessentity.EnsureKind(&accessentity.ObjectKind{
		Key:             AccessKindMongoRow,
		Parent:          []int8{int8(tagentity.TagTypeMongo)},
		Actions:         []accessentity.Action{accessentity.ActionAccess},
		DefaultEffect:   accessentity.DefaultDefer,
		Matcher:         accessentity.MatchGlob,
		Normalize:       strings.TrimSpace,
		NormalizeKey:    "trim",
		FilterMode:      accessentity.FilterRequired,
		AllowListExempt: true,
		Pattern: accessentity.PatternSpec{
			Fields: []accessentity.PatternField{
				{Key: "database", Candidates: accessentity.CandidatesMongoDatabases, Wildcard: true},
				{Key: "collection", Candidates: accessentity.CandidatesMongoCollections, Wildcard: true},
			},
			JoinSep:  ".",
			Codec:    mongoCollectionPatternCodec{},
			CodecKey: "mongo.row",
		},
	})
}
