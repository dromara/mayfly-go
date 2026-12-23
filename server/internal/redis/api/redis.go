package api

import (
	"context"
	accessapp "mayfly-go/internal/access/application"
	"mayfly-go/internal/redis/application"
	"mayfly-go/internal/redis/imsg"
	"mayfly-go/internal/redis/rdm"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/stringx"
	"strings"

	"github.com/redis/go-redis/v9"
)

type Redis struct {
	redisApp    application.Redis    `inject:"T"`
	keyValueApp application.KeyValue `inject:"T"`
	accessApp   accessapp.Access     `inject:"T"`
}

func (rs *Redis) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		req.NewGet("/:code/info", rs.RedisInfo),

		req.NewGet(":code/cluster-info", rs.ClusterInfo),

		req.NewPost(":code/:db/run-cmd", rs.RunCmd).Log(req.NewLogSaveI(imsg.LogRedisRunCmd)),

		// 获取指定redis keys
		req.NewPost(":code/:db/scan", rs.ScanKeys),

		// 数据视角：前端表格结构、能力位与操作清单全部由后端描述符驱动
		req.NewGet(":code/:db/views", rs.Views),

		// 实例命令目录：命令控制台的输入提示与执行前确认依据，由实例自描述而非平台内置表
		req.NewGet(":code/:db/commands", rs.Commands),

		req.NewGet(":code/:db/key-meta", rs.KeyMeta),

		req.NewPost(":code/:db/key-values", rs.KeyValues),

		// 成员的增改删与批量删除，命令构造下沉到各类型处理器
		req.NewPut(":code/:db/key-value", rs.PutKeyValue).Log(req.NewLogSaveI(imsg.LogRedisKeyOp)),

		// 视角扩展操作（集合运算、位统计、GEO 检索等）
		req.NewPost(":code/:db/key-op", rs.RunKeyOp).Log(req.NewLogSaveI(imsg.LogRedisKeyOp)),

		// key 列表的类型/过期时间批量摘要，供树的角标与筛选
		req.NewPost(":code/:db/key-summary", rs.KeySummary),

		req.NewPut(":code/:db/key-ttl", rs.SetKeyTtl).Log(req.NewLogSaveI(imsg.LogRedisKeyOp)),
		req.NewPut(":code/:db/key-rename", rs.RenameKey).Log(req.NewLogSaveI(imsg.LogRedisKeyOp)),
		req.NewPost(":code/:db/key-copy", rs.CopyKey).Log(req.NewLogSaveI(imsg.LogRedisKeyOp)),
		req.NewPost(":code/:db/del-keys", rs.DeleteKeys).Log(req.NewLogSaveI(imsg.LogRedisKeyOp)),
	}

	return req.NewConfs("/redis", reqs[:]...)
}

func (r *Redis) RedisInfo(rc *req.Ctx) {
	ri, err := r.redisApp.GetRedisConn(rc.MetaCtx, rc.PathParam("code"), 0)
	biz.ErrIsNil(err)

	section := rc.Query("section")
	mode := ri.Info.Mode
	ctx := context.Background()
	var redisCli *redis.Client

	if mode == "" || mode == rdm.StandaloneMode || mode == rdm.SentinelMode {
		redisCli = ri.Cli
	} else if mode == rdm.ClusterMode {
		host := rc.Query("host")
		biz.NotEmpty(host, "the cluster mode host info cannot be empty")
		clusterClient := ri.ClusterCli
		// 遍历集群的master节点找到该redis client
		biz.ErrIsNilAppendErr(clusterClient.ForEachMaster(ctx, func(ctx context.Context, client *redis.Client) error {
			if host == client.Options().Addr {
				redisCli = client
			}
			return nil
		}), "get redis cluster master nodes error: %s")
		if redisCli == nil {
			// 遍历集群的slave节点找到该redis client
			biz.ErrIsNilAppendErr(clusterClient.ForEachSlave(ctx, func(ctx context.Context, client *redis.Client) error {
				if host == client.Options().Addr {
					redisCli = client
				}
				return nil
			}), "get redis cluster slave nodes error: %s")
		}
		biz.NotNil(redisCli, "the instance is not in the cluster")
	}

	var res string
	if section == "" {
		res, err = redisCli.Info(ctx).Result()
	} else {
		res, err = redisCli.Info(ctx, section).Result()
	}

	biz.ErrIsNilAppendErr(err, "get redis info error: %s")

	datas := strings.Split(res, "\r\n")
	i := 0
	length := len(datas)

	parseMap := make(map[string]map[string]string)
	for {
		if i >= length {
			break
		}
		if strings.Contains(datas[i], "#") {
			key := stringx.SubString(datas[i], strings.Index(datas[i], "#")+1, stringx.Len(datas[i]))
			i++
			key = strings.Trim(key, " ")

			sectionMap := make(map[string]string)
			for {
				if i >= length || !strings.Contains(datas[i], ":") {
					break
				}
				pair := strings.Split(datas[i], ":")
				i++
				if len(pair) != 2 {
					continue
				}
				sectionMap[pair[0]] = pair[1]
			}
			parseMap[key] = sectionMap
		} else {
			i++
		}
	}
	rc.ResData = parseMap
}

func (r *Redis) ClusterInfo(rc *req.Ctx) {
	ri, err := r.redisApp.GetRedisConn(rc.MetaCtx, rc.PathParam("code"), 0)
	biz.ErrIsNil(err)

	biz.IsEquals(ri.Info.Mode, rdm.ClusterMode, "non-cluster mode")
	info, err := ri.ClusterCli.ClusterInfo(context.Background()).Result()
	biz.ErrIsNilAppendErr(err, "get redis cluster info error: %s")
	nodesStr, err := ri.ClusterCli.ClusterNodes(context.Background()).Result()
	biz.ErrIsNilAppendErr(err, "get redis cluster nodes error: %s")

	nodesRes := make([]map[string]string, 0)
	nodes := strings.Split(nodesStr, "\n")
	for _, node := range nodes {
		if node == "" {
			continue
		}
		nodeInfos := strings.Split(node, " ")
		if len(nodeInfos) < 8 {
			continue
		}
		node := make(map[string]string)
		node["nodeId"] = nodeInfos[0]
		// ip:port1@port2：port1指redis服务器与客户端通信的端口，port2则是集群内部节点间通信的端口
		node["ip"] = nodeInfos[1]
		node["flags"] = nodeInfos[2]
		// 如果节点是slave，并且已知master节点，则为master节点ID；否则为符号"-"
		node["masterSlaveRelation"] = nodeInfos[3]
		// 最近一次发送ping的时间，这个时间是一个unix毫秒时间戳，0代表没有发送过
		node["pingSent"] = nodeInfos[4]
		// 最近一次收到pong的时间，使用unix时间戳表示
		node["pongRecv"] = nodeInfos[5]
		// 节点的epoch值（如果该节点是从节点，则为其主节点的epoch值）。每当节点发生失败切换时，都会创建一个新的，独特的，递增的epoch。
		// 如果多个节点竞争同一个哈希槽时，epoch值更高的节点会抢夺到
		node["configEpoch"] = nodeInfos[6]
		// node-to-node集群总线使用的链接的状态，我们使用这个链接与集群中其他节点进行通信.值可以是 connected 和 disconnected
		node["linkState"] = nodeInfos[7]
		// slave节点没有插槽信息
		if len(nodeInfos) > 8 {
			// slot：master节点第9位为哈希槽值或者一个哈希槽范围，代表当前节点可以提供服务的所有哈希槽值。如果只是一个值,那就是只有一个槽会被使用。
			// 如果是一个范围，这个值表示为起始槽-结束槽，节点将处理包括起始槽和结束槽在内的所有哈希槽。
			node["slot"] = nodeInfos[8]
		}
		nodesRes = append(nodesRes, node)
	}
	rc.ResData = collx.M{
		"clusterInfo":  info,
		"clusterNodes": nodesRes,
	}
}

// 校验查询参数中的key为必填项，并返回redis实例
func (r *Redis) checkKeyAndGetRedisConn(rc *req.Ctx) (*rdm.RedisConn, string) {
	key := rc.Query("key")
	biz.NotEmpty(key, "key cannot be empty")
	return r.getRedisConn(rc), key
}

func (r *Redis) getRedisConn(rc *req.Ctx) *rdm.RedisConn {
	code := rc.PathParam("code")
	db := rc.PathParamInt("db")
	ri, err := r.redisApp.GetRedisConn(rc.MetaCtx, code, db)
	biz.ErrIsNil(err)

	biz.ErrIsNilAppendErr(r.accessApp.CheckByPaths(rc.MetaCtx, rc.GetLoginAccount().Id, ri.Info.CodePath...), "%s")
	return ri
}
