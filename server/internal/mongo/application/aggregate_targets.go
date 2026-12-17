package application

// 聚合管道的跨集合目标解析。
//
// 只判管道所属集合不够：$lookup/$unionWith/$graphLookup 能从其它集合取数，
// $out/$merge 会写其它集合。这里把「阶段 → 目标」收成一张解析表，新增阶段只加
// 一条规则；解析出的每个目标都走同一套集合判定（与主集合判定同源）。

import (
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type targetCollector struct {
	seen map[commandTarget]struct{}
	list []commandTarget
}

func newTargetCollector() *targetCollector {
	return &targetCollector{seen: map[commandTarget]struct{}{}}
}

// add database 为空表示「由调用方补默认库」（命令控制台），聚合管道始终传具体库
func (c *targetCollector) add(database, collection string) {
	if collection == "" {
		return
	}
	target := commandTarget{database: database, collection: collection}
	if _, ok := c.seen[target]; ok {
		return
	}
	c.seen[target] = struct{}{}
	c.list = append(c.list, target)
}

// resolveTargetDB 目标文档里可选的 db 字段：未声明时沿用 fallback。
func resolveTargetDB(fallback string, doc bson.D) string {
	if db, ok := commandStringValue(doc, "db"); ok {
		return db
	}
	return fallback
}

func (c *targetCollector) addPipeline(database string, pipeline []bson.D) {
	collectAggregateTargets(database, pipeline, c)
}

// aggregateTargets 聚合管道涉及的跨集合目标（不含主集合）
func aggregateTargets(database string, pipeline []bson.D) []commandTarget {
	collector := newTargetCollector()
	collector.addPipeline(database, pipeline)
	return collector.list
}

func collectAggregateTargets(database string, pipeline []bson.D, collector *targetCollector) {
	for _, stage := range pipeline {
		for _, element := range stage {
			switch strings.ToLower(element.Key) {
			case "$lookup":
				doc, ok := element.Value.(bson.D)
				if !ok {
					continue
				}
				// 子管道在 from 所属库内执行：from 字符串是当前库的集合名（集合名允许含 "."，
				// 如 GridFS 的 fs.files），不是 db.coll 命名空间；只有 {db, coll} 文档形态才切换库，
				// 否则子管道里的跨集合读写会按外层库判错作用域
				lookupDB := database
				if from, ok := commandValue(doc, "from"); ok {
					switch source := from.(type) {
					case string:
						collector.add(database, source)
					case bson.D:
						// Mongo 8.1+ 允许 from 为 {db, coll}；未声明 db 时沿用当前库
						lookupDB = collector.addOutputTarget(database, source)
					}
				}
				if nested, ok := commandPipelineValue(doc, "pipeline"); ok {
					collectAggregateTargets(lookupDB, nested, collector)
				}
			case "$unionwith":
				switch value := element.Value.(type) {
				case string:
					// 字符串是当前库的集合名（允许含 "."），不是 db.coll 命名空间
					collector.add(database, value)
				case bson.D:
					// 可选顶层 db 与 coll 文档形态（{db, coll}）；嵌套管道在目标所属库执行
					unionDB := resolveTargetDB(database, value)
					if coll, ok := commandValue(value, "coll"); ok {
						unionDB = collector.addOutputTarget(unionDB, coll)
					}
					if nested, ok := commandPipelineValue(value, "pipeline"); ok {
						collectAggregateTargets(unionDB, nested, collector)
					}
				}
			case "$graphlookup":
				doc, ok := element.Value.(bson.D)
				if !ok {
					continue
				}
				if from, ok := commandValue(doc, "from"); ok {
					switch source := from.(type) {
					case string:
						collector.add(database, source)
					case bson.D:
						// Mongo 8.1+ 允许 from 为 {db, coll}
						collector.addOutputTarget(database, source)
					}
				}
			case "$out":
				collector.addOutputTarget(database, element.Value)
			case "$merge":
				doc, ok := element.Value.(bson.D)
				if !ok {
					continue
				}
				if into, ok := commandValue(doc, "into"); ok {
					collector.addOutputTarget(database, into)
				}
			case "$facet":
				doc, ok := element.Value.(bson.D)
				if !ok {
					continue
				}
				for _, facet := range doc {
					if nested, ok := facet.Value.(bson.A); ok {
						collectAggregateTargets(database, bsonArrayToPipelines(nested), collector)
					}
				}
			}
		}
	}
}

// addOutputTarget $out/$merge/$lookup.from/$unionWith.coll 的目标：字符串集合名或 {db, coll}。
//
// 字符串形态是「当前库的集合名」（集合名允许含 "."，如 GridFS 的 fs.files），不得拆成 db.coll；
// 文档声明了 db 时以它为准。返回目标实际所属库，供嵌套管道按真实库继续解析。
func (c *targetCollector) addOutputTarget(database string, value any) string {
	switch target := value.(type) {
	case string:
		c.add(database, target)
	case bson.D:
		// 未声明 db 时沿用当前库，不能把调用方传入的默认库覆盖成空串
		database = resolveTargetDB(database, target)
		if collection, ok := commandStringValue(target, "coll"); ok {
			c.add(database, collection)
			return database
		}
		// mapReduce 的 out 形态：{replace: "coll"} / {merge: "coll"} / {reduce: "coll"}
		for _, key := range []string{"replace", "merge", "reduce"} {
			if collection, ok := commandStringValue(target, key); ok {
				c.add(database, collection)
				return database
			}
		}
	}
	return database
}

// bsonArrayToPipelines $facet 的分支是 pipeline 数组
func bsonArrayToPipelines(array bson.A) []bson.D {
	pipeline := make([]bson.D, 0, len(array))
	for _, item := range array {
		if stage, ok := item.(bson.D); ok {
			pipeline = append(pipeline, stage)
		}
	}
	return pipeline
}
