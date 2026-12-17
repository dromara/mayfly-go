package application

// 命令控制台的授权目标解析。
//
// 命令控制台是任意命令入口，判定点必须覆盖「能表达集合/库目标」的所有命令形态。
// 设计上把「值即集合名」的常规命令收进一张表（新增一种命令只加一行，不改判定分支），
// 特殊形态（explain 内层命令、renameCollection 双命名空间、dropDatabase 库级）各自
// 解析成统一目标，RunCommand 只消费目标列表。

import (
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// commandTarget 命令控制台解析出的授权目标。
//   - collection 非空：集合级目标（database 为空表示沿用命令的默认库）
//   - denyIfRules：无法用集合对象表达、但受集合策略保护的动作（dropDatabase 破坏整库、
//     listCollections 泄露不可见集合名）；实例存在任一集合策略即拒绝，fail-closed
type commandTarget struct {
	database    string
	collection  string
	denyIfRules bool
}

// collectionScopedCommands 首个字段值即集合名的命令。
// 新增此类命令只追加一行；漏登记会让该命令绕过集合策略，故名单本身也是守卫对象。
var collectionScopedCommands = map[string]struct{}{
	"find": {}, "aggregate": {}, "count": {}, "distinct": {},
	"insert": {}, "update": {}, "delete": {}, "findandmodify": {},
	"create": {}, "drop": {}, "collmod": {},
	"createindexes": {}, "dropindexes": {}, "listindexes": {}, "reindex": {},
	"validate": {}, "compact": {}, "collstats": {}, "datasize": {},
	"converttocapped": {}, "mapreduce": {}, "clonecollectionascapped": {},
	"killcursors": {},
}

// safeSystemCommands 已知不读写业务集合数据的系统/会话命令：
// 实例存在集合策略时仍允许执行（连接探测、监控诊断、认证握手）。
// 采用白名单而不是黑名单：未登记命令一律 denyIfRules，新增命令默认拒绝，
// 不会因为漏加一条黑名单就成为跨集合读写/元数据泄露的绕过通道。
var safeSystemCommands = map[string]struct{}{
	"ping": {}, "hello": {}, "ismaster": {}, "whatsmyuri": {},
	"connectionstatus": {}, "buildinfo": {}, "hostinfo": {}, "serverstatus": {},
	"getlog": {}, "getparameter": {}, "connpoolstats": {}, "top": {},
	"featurecompatibilityversion": {}, "checkfreemonitoring": {}, "getcmdlineopts": {},
	"replsetgetstatus": {}, "getnonce": {}, "authenticate": {}, "logout": {},
	"saslstart": {}, "saslcontinue": {},
}

// failClosedCollectionCommands 目标无法用「集合对象」表达、但会读写集合数据的命令。
// 实例存在任一集合策略时一律拒绝：宁可少一个管理命令，也不能留一条无法判定目标的绕过通道。
var failClosedCollectionCommands = map[string]struct{}{
	// bulkWrite 一次可写多个命名空间；applyOps 直接重放 oplog 操作；copydb 整库复制。
	"bulkwrite": {}, "applyops": {}, "copydb": {},
}

// runCommandTargets 解析命令涉及的全部授权目标（可能 0 个：serverStatus 等已登记的系统命令）。
func runCommandTargets(command bson.D) []commandTarget {
	if len(command) == 0 {
		return nil
	}
	key := strings.ToLower(command[0].Key)
	if _, ok := safeSystemCommands[key]; ok {
		return nil
	}
	switch key {
	case "dropdatabase", "listcollections":
		return []commandTarget{{denyIfRules: true}}
	case "explain":
		// explain 的值是内层命令文档，必须递归解析；非文档形态无法确认内层命令，按受保护动作处理
		if nested, ok := command[0].Value.(bson.D); ok && len(nested) > 0 {
			return runCommandTargets(nested)
		}
		return []commandTarget{{denyIfRules: true}}
	case "getmore":
		// getMore 首字段是 cursorId，目标集合在 collection 字段；缺字段时无法判定目标，fail-closed
		if collection, ok := commandStringValue(command, "collection"); ok {
			return []commandTarget{{collection: strings.TrimSpace(collection)}}
		}
		return []commandTarget{{denyIfRules: true}}
	case "renamecollection":
		targets := make([]commandTarget, 0, 3)
		valid := true
		// 源与目的命名空间都要判：否则可以把受保护集合改名到 allow-list 外再读
		if source, ok := command[0].Value.(string); ok {
			if target, ok := namespaceTarget(source); ok {
				targets = appendTarget(targets, target)
			} else {
				valid = false
			}
		} else {
			valid = false
		}
		if destination, ok := commandStringValue(command, "to"); ok {
			if target, ok := namespaceTarget(destination); ok {
				targets = appendTarget(targets, target)
			} else {
				valid = false
			}
		} else {
			valid = false
		}
		if !valid {
			targets = appendTarget(targets, commandTarget{denyIfRules: true})
		}
		return targets
	}

	if _, ok := failClosedCollectionCommands[key]; ok {
		return []commandTarget{{denyIfRules: true}}
	}
	if _, ok := collectionScopedCommands[key]; !ok {
		// 未登记命令无法证明不读写集合（eval/cloneCollection/group/listDatabases/currentOp 等）：
		// 实例存在集合策略时按受保护动作拒绝；无策略时 denyIfRules 不触发，保持原能力。
		return []commandTarget{{denyIfRules: true}}
	}

	name, nameOK := command[0].Value.(string)
	name = strings.TrimSpace(name)

	// dataSize 的首字段是 "db.collection" 命名空间，不是裸集合名；
	// 按裸名判定会把 "app.users" 当成一个集合名，策略永远匹配不上。
	if key == "datasize" {
		if name == "" {
			return []commandTarget{{denyIfRules: true}}
		}
		if target, ok := namespaceTarget(name); ok {
			return []commandTarget{target}
		}
		return []commandTarget{{collection: name}}
	}

	// cloneCollectionAsCapped：源是 "db.coll" 命名空间，目标在 toCollection。
	if key == "clonecollectionascapped" {
		targets := make([]commandTarget, 0, 2)
		if target, ok := namespaceTarget(name); ok {
			targets = appendTarget(targets, target)
		} else if name != "" {
			targets = appendTarget(targets, commandTarget{collection: name})
		}
		if destination, present := commandValue(command, "toCollection"); present {
			destinationStr, ok := destination.(string)
			destinationStr = strings.TrimSpace(destinationStr)
			if !ok || destinationStr == "" {
				targets = appendTarget(targets, commandTarget{denyIfRules: true})
			} else {
				// toCollection 是当前库内的集合名（可含 "."，如 out.files），不是 db.coll 命名空间
				targets = appendTarget(targets, commandTarget{collection: destinationStr})
			}
		}
		if len(targets) == 0 {
			return []commandTarget{{denyIfRules: true}}
		}
		return targets
	}

	// aggregate 允许集合无关形态（aggregate: 1）：首字段不是集合名，
	// 但管道里的 $lookup/$unionWith/$out/$merge 仍可能跨集合，必须解析管道。
	// 管道形态不可解析时按「受保护动作」处理，不能当成没有目标放行。
	if key == "aggregate" {
		targets := make([]commandTarget, 0, 2)
		if nameOK && name != "" {
			targets = appendTarget(targets, commandTarget{collection: name})
		}
		pipeline, present, valid := commandPipeline(command, "pipeline")
		if present {
			if !valid {
				targets = appendTarget(targets, commandTarget{denyIfRules: true})
			} else {
				for _, target := range aggregateTargets("", pipeline) {
					targets = appendTarget(targets, target)
				}
			}
		}
		// $where/$function/$accumulator 等脚本可在服务端访问其它集合，无法静态解析目标
		if commandExecutesScript(key, command) {
			targets = appendTarget(targets, commandTarget{denyIfRules: true})
		}
		if len(targets) == 0 {
			return nil
		}
		return targets
	}

	if !nameOK || name == "" {
		// 已知集合命令却没给出合法集合名：不能当成「无目标」放行。
		return []commandTarget{{denyIfRules: true}}
	}
	targets := []commandTarget{{collection: name}}

	// create/collMod 的 viewOn 与 view 管道：Mongo 查询视图只校验视图自身的 find，
	// 不再校验底层集合；创建时只判视图名，就能用视图把受保护集合读出来。
	if key == "create" || key == "collmod" {
		if viewOn, present := commandValue(command, "viewOn"); present {
			source, ok := viewOn.(string)
			source = strings.TrimSpace(source)
			if !ok || source == "" {
				targets = appendTarget(targets, commandTarget{denyIfRules: true})
			} else {
				// viewOn 是当前库内的集合名（可含 "."，如 fs.files），不是 db.coll 命名空间
				targets = appendTarget(targets, commandTarget{collection: source})
			}
		}
		pipeline, present, valid := commandPipeline(command, "pipeline")
		if present {
			if !valid {
				targets = appendTarget(targets, commandTarget{denyIfRules: true})
			} else {
				for _, target := range aggregateTargets("", pipeline) {
					targets = appendTarget(targets, target)
				}
			}
		}
	}

	// mapReduce 的 out 会把结果写到另一个集合，必须一并判定；
	// 其 map/reduce 是服务端 JS，可访问任意集合，无法静态解析，存在策略时按 deny 兜底。
	if key == "mapreduce" {
		if out, ok := commandValue(command, "out"); ok {
			collector := newTargetCollector()
			collector.addOutputTarget("", out)
			for _, target := range collector.list {
				targets = appendTarget(targets, target)
			}
		}
		targets = appendTarget(targets, commandTarget{denyIfRules: true})
	}
	if commandExecutesScript(key, command) {
		targets = appendTarget(targets, commandTarget{denyIfRules: true})
	}
	return targets
}

// commandExecutesScript 命令是否会执行服务端 JavaScript（可绕过集合目标静态解析）。
// insert 的文档字段不是执行代码，故不扫描，避免把普通数据误判成脚本。
func commandExecutesScript(key string, command bson.D) bool {
	switch key {
	case "find", "count", "delete", "update", "findandmodify", "aggregate", "create", "collmod":
		return hasScriptOperator(command)
	}
	return false
}

func hasScriptOperator(value any) bool {
	switch typed := value.(type) {
	case bson.D:
		for _, element := range typed {
			switch strings.ToLower(element.Key) {
			case "$where", "$function", "$accumulator":
				return true
			}
			if hasScriptOperator(element.Value) {
				return true
			}
		}
	case bson.A:
		for _, item := range typed {
			if hasScriptOperator(item) {
				return true
			}
		}
	case []bson.D:
		for _, item := range typed {
			if hasScriptOperator(item) {
				return true
			}
		}
	case bson.E:
		switch strings.ToLower(typed.Key) {
		case "$where", "$function", "$accumulator":
			return true
		}
		return hasScriptOperator(typed.Value)
	case []bson.E:
		for _, item := range typed {
			if hasScriptOperator(item) {
				return true
			}
		}
	case bson.M:
		for key, item := range typed {
			switch strings.ToLower(key) {
			case "$where", "$function", "$accumulator":
				return true
			}
			if hasScriptOperator(item) {
				return true
			}
		}
	}
	return false
}

// appendTarget 追加并去重（命令里的同一目标可能由主集合与管道各出现一次）
func appendTarget(targets []commandTarget, target commandTarget) []commandTarget {
	for _, existing := range targets {
		if existing == target {
			return targets
		}
	}
	return append(targets, target)
}

// namespaceTarget 解析 "db.collection" 命名空间
func namespaceTarget(namespace string) (commandTarget, bool) {
	database, collection, ok := strings.Cut(namespace, ".")
	if !ok || database == "" || collection == "" {
		return commandTarget{}, false
	}
	return commandTarget{database: database, collection: collection}, true
}

func commandStringValue(command bson.D, key string) (string, bool) {
	value, ok := commandValue(command, key)
	if !ok {
		return "", false
	}
	str, ok := value.(string)
	return str, ok && str != ""
}

func commandValue(command bson.D, key string) (any, bool) {
	for _, elem := range command {
		if strings.EqualFold(elem.Key, key) {
			return elem.Value, true
		}
	}
	return nil, false
}

// commandPipeline 读取 pipeline 字段并转换为 []bson.D。
//
// present=false 表示命令未携带该字段；present=true 且 valid=false 表示字段存在但不是
// 合法的 stage 文档数组（含非文档 stage）——调用方必须按 denyIfRules 处理，
// 不能因为解析不出目标就把整条管道当成「没有跨集合目标」放行。
func commandPipeline(command bson.D, key string) (pipeline []bson.D, present, valid bool) {
	value, ok := commandValue(command, key)
	if !ok {
		return nil, false, true
	}
	switch typed := value.(type) {
	case bson.A:
		pipeline = make([]bson.D, 0, len(typed))
		for _, item := range typed {
			stage, ok := pipelineStage(item)
			if !ok {
				return nil, true, false
			}
			pipeline = append(pipeline, stage)
		}
		return pipeline, true, true
	case []bson.D:
		return typed, true, true
	default:
		return nil, true, false
	}
}

// pipelineStage 把单个 stage 归一为 bson.D；bson.M 在网络上同样编码为文档，按 key 扫描目标即可。
func pipelineStage(value any) (bson.D, bool) {
	switch typed := value.(type) {
	case bson.D:
		return typed, true
	case bson.M:
		doc := make(bson.D, 0, len(typed))
		for key, item := range typed {
			doc = append(doc, bson.E{Key: key, Value: item})
		}
		return doc, true
	default:
		return nil, false
	}
}

// commandPipelineValue 供聚合管道目标解析读取嵌套 pipeline：空管道/未携带/非法均返回 false。
func commandPipelineValue(command bson.D, key string) ([]bson.D, bool) {
	pipeline, present, valid := commandPipeline(command, key)
	if !present || !valid || len(pipeline) == 0 {
		return nil, false
	}
	return pipeline, true
}
