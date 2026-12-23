package application

import (
	"context"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/redis/domain/entity"
	"mayfly-go/internal/redis/imsg"
	"mayfly-go/internal/redis/rdm"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/logx"
	"strings"
	"time"

	"github.com/spf13/cast"
)

// 资源注册：redis 类型（variant: standalone/cluster/sentinel）
//
// host 列的填写方式按 variant 区分（schema 驱动，前端无类型分支）：
//   - standalone：直接填写 host 列（host:port）
//   - cluster：填写节点列表 nodes（数组），SaveNormalizer 拼装为 host = "h1:p1,h2:p2"
//   - sentinel：填写 masterName + 节点列表 nodes，拼装为 host = "masterName=h1:p1,h2:p2"
//
// 持久化格式与历史数据保持一致（Host 列仍是连接字符串），读取回显由 FormHydrator 把 Host 拆回结构化字段。
func init() {
	resourceapp.RegisterType(resourceapp.TypeDef{
		Type:          consts.ResourceTypeRedis,
		ModelVersion:  2,
		AttrSets:      []string{resourceapp.AttrSetHost, resourceapp.AttrSetVariant, resourceapp.AttrSetTunnel},
		IdentityAttrs: []string{resourceapp.AttrHost, resourceapp.AttrSshTunnelMachineCode},
		// host 列仅在 standalone 下由表单直接填写；集群/哨兵由结构化字段拼装
		ColumnFieldWhen: map[string][]string{
			resourceapp.AttrHost: {string(rdm.StandaloneMode)},
		},
		// redis 没有独立的 port 列：地址串本身带端口。只声明占位示例即可——集群/哨兵有自己的
		// 「主节点名称 + 节点地址」专用字段，且那时地址列根本不显示，写多模式说明只会描述看不见的东西
		ColumnFields: map[string]resourceapp.ColumnFieldMeta{
			resourceapp.AttrHost: {Placeholder: "redis.hostPlaceholder"},
		},
		Variants: []resourceapp.VariantDef{
			{Value: string(rdm.StandaloneMode), Label: "redis.modeStandalone", Default: true},
			{Value: string(rdm.ClusterMode), Label: "redis.modeCluster"},
			{Value: string(rdm.SentinelMode), Label: "redis.modeSentinel"},
		},
		Attrs: []resourceapp.AttrDef{
			{Key: "db", Label: "redis.db", DataType: resentity.AttrTypeString, Group: "conn", MaxLen: 64},
			{
				Key: "masterName", Label: "redis.masterName", Placeholder: "redis.masterNamePlaceholder",
				DataType: resentity.AttrTypeString, Group: "endpoint",
				Variants: []string{string(rdm.SentinelMode)}, Required: true, MaxLen: 128,
			},
			{
				Key: "nodes", Label: "redis.nodes", Placeholder: "redis.nodesPlaceholder",
				DataType: resentity.AttrTypeArray, Group: "endpoint",
				Variants: []string{string(rdm.ClusterMode), string(rdm.SentinelMode)}, Required: true, MinItems: 1,
				Item: &resourceapp.AttrDef{DataType: resentity.AttrTypeString, MaxLen: 255},
			},
		},
		Capabilities: resourceapp.Capabilities{UsesAuthCert: true, RequireAuthCert: true},
	},
		resourceapp.WithConnTester(func() resourceapp.ConnTester { return redisConnTester{} }),
		resourceapp.WithPoolEvictListener(closeRedisPools),
		resourceapp.WithNormalizer(func() resourceapp.SaveNormalizer { return redisNormalizer{} }),
		resourceapp.WithValidator(func() resourceapp.SaveValidator { return redisValidator{} }),
		resourceapp.WithFormHydrator(func() resourceapp.FormHydrator { return redisHydrator{} }),
	)
}

// redisNormalizer 保存前把结构化端点字段拼装回 Host 列（与历史数据格式一致），
// 保证连接层（rdm.RedisInfo）无需感知表单结构。
type redisNormalizer struct{}

func (redisNormalizer) NormalizeSave(_ context.Context, _, new *resentity.Resource, _ *resourceapp.SaveContext) error {
	mode := rdm.RedisMode(new.Variant)
	if mode == "" {
		mode = rdm.StandaloneMode
	}
	switch mode {
	case rdm.ClusterMode:
		nodes := normalizeRedisNodes(new.Extra["nodes"])
		if len(nodes) == 0 {
			return resourceapp.NewAttrErr(resourceapp.ErrInvalidAttr, imsg.ErrRedisNodesRequired,
				"nodes is required for cluster mode", "mode", string(rdm.ClusterMode))
		}
		new.Extra["nodes"] = nodes
		new.Host = strings.Join(nodes, ",")
	case rdm.SentinelMode:
		master := strings.TrimSpace(cast.ToString(new.Extra["masterName"]))
		if master == "" {
			return resourceapp.NewAttrErr(resourceapp.ErrInvalidAttr, imsg.ErrRedisMasterNameRequired,
				"masterName is required for sentinel mode")
		}
		nodes := normalizeRedisNodes(new.Extra["nodes"])
		if len(nodes) == 0 {
			return resourceapp.NewAttrErr(resourceapp.ErrInvalidAttr, imsg.ErrRedisNodesRequired,
				"nodes is required for sentinel mode", "mode", string(rdm.SentinelMode))
		}
		new.Extra["masterName"] = master
		new.Extra["nodes"] = nodes
		new.Host = master + "=" + strings.Join(nodes, ",")
	default:
		new.Host = strings.TrimSpace(new.Host)
	}
	return nil
}

// redisValidator 端点必须带端口：缺端口不会在保存时报错，而是延到建连时以「连接失败」暴露，
// 那时用户已保存成功且看不出原因。校验放在归一化之后（NormalizeSave 先把结构化字段拼回 Host 列），
// 因此三种模式统一看最终 Host。
type redisValidator struct{}

func (redisValidator) ValidateSave(_ context.Context, _, nr *resentity.Resource, _ *resourceapp.SaveContext) error {
	hosts := nr.Host
	if isSentinelHostFormat(hosts) {
		// 哨兵格式 master=h1:p1,h2:p2：master 名不是地址，不校端口
		if idx := strings.Index(hosts, "="); idx >= 0 {
			hosts = hosts[idx+1:]
		}
	}
	missing := make([]string, 0, 2)
	for _, part := range strings.Split(hosts, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if !redisNodeHasPort(part) {
			missing = append(missing, part)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return resourceapp.NewAttrErr(resourceapp.ErrInvalidAttr, imsg.ErrRedisHostPortRequired,
		"host entries without port: "+strings.Join(missing, ","), "hosts", strings.Join(missing, ","))
}

// isSentinelHostFormat 判定是否为哨兵拼装格式（含 `=` 分隔的 master 段）
func isSentinelHostFormat(host string) bool {
	return strings.Index(host, "=") > 0
}

// redisNodeHasPort 判定单个节点条目是否为 `host:port`（允许集群的 `ip:port@busPort` 与 IPv6 `[::1]:6379`）
func redisNodeHasPort(node string) bool {
	if at := strings.Index(node, "@"); at >= 0 {
		// 集群总线端口段同样必须是数字，否则整串仍是无效输入
		if !isRedisPort(node[at+1:]) {
			return false
		}
		node = node[:at]
	}
	if strings.HasPrefix(node, "[") {
		end := strings.Index(node, "]")
		if end < 0 {
			return false
		}
		// 取 `]` 之后的 `:port`：先截掉括号段再判端口，否则残下的 `]` 会让端口判定恒假
		return isRedisPort(strings.TrimPrefix(node[end+1:], ":"))
	}
	// 裸 IPv6（如 `::1`）含多个冒号且无括号，无法与 host:port 区分，当作无效输入
	if strings.Count(node, ":") > 1 {
		return false
	}
	idx := strings.LastIndex(node, ":")
	return idx > 0 && isRedisPort(node[idx+1:])
}

func isRedisPort(s string) bool {
	if s == "" || len(s) > 5 {
		return false
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
		n = n*10 + int(r-'0')
	}
	return n >= 1 && n <= 65535
}

// redisHydrator 读取回显：把 Host 列拆回结构化端点字段（兼容迁移进来的历史数据）
type redisHydrator struct{}

func (redisHydrator) HydrateForm(r *resentity.Resource, extra map[string]any) {
	switch rdm.RedisMode(r.Variant) {
	case rdm.ClusterMode:
		extra["nodes"] = splitRedisHosts(r.Host)
		delete(extra, "masterName")
	case rdm.SentinelMode:
		master, nodes := splitSentinelHost(r.Host)
		extra["masterName"] = master
		extra["nodes"] = nodes
	default:
		delete(extra, "nodes")
		delete(extra, "masterName")
	}
}

// normalizeRedisNodes 归一节点列表：去空白、丢弃空项（保持顺序）
func normalizeRedisNodes(v any) []string {
	var raw []string
	switch s := v.(type) {
	case []string:
		raw = s
	case []any:
		for _, item := range s {
			if item == nil {
				continue
			}
			raw = append(raw, cast.ToString(item))
		}
	case string:
		raw = strings.Split(s, ",")
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if node := strings.TrimSpace(item); node != "" {
			out = append(out, node)
		}
	}
	return out
}

// splitRedisHosts 拆分逗号分隔的节点地址（cluster / sentinel 节点列表）
func splitRedisHosts(host string) []string {
	out := make([]string, 0)
	for _, part := range strings.Split(host, ",") {
		if node := strings.TrimSpace(part); node != "" {
			out = append(out, node)
		}
	}
	return out
}

// splitSentinelHost 拆分哨兵模式 host（masterName=h1:p1,h2:p2）
func splitSentinelHost(host string) (string, []string) {
	idx := strings.Index(host, "=")
	if idx < 0 {
		return "", splitRedisHosts(host)
	}
	master := strings.TrimSpace(host[:idx])
	return master, splitRedisHosts(host[idx+1:])
}

// redisConnTester redis 连接测试：按变体（standalone/cluster/sentinel）与凭证建连并关闭
type redisConnTester struct{}

func (redisConnTester) TestConn(ctx context.Context, r *resentity.Resource, ac *tagentity.ResourceAuthCert) (*resourceapp.ConnTestResult, error) {
	start := time.Now()
	snap := r.ToSnapshot()
	re, err := entity.NewRedis(snap)
	if err != nil {
		return resourceapp.ConnTestFail(start, err), nil
	}
	mode := r.Variant
	if mode == "" {
		mode = string(rdm.StandaloneMode)
	}
	db := 0
	if dbVal, ok := r.Extra["db"]; ok && dbVal != nil {
		dbStr := strings.TrimSpace(cast.ToString(dbVal))
		if dbStr != "" {
			db = cast.ToInt(strings.Split(dbStr, ",")[0])
		}
	}
	fp := resourceapp.Fingerprint(snap, ac)
	info := re.ToRedisInfo(db, ac, fp)

	rc, err := info.Conn()
	if err != nil {
		return resourceapp.ConnTestFail(start, err), nil
	}
	_ = rc.Close()
	return resourceapp.ConnTestOK(start,
		resourceapp.DiagnosticItem{Key: "mode", Label: "mode", Value: mode, Status: "ok"},
		resourceapp.DiagnosticItem{Key: "endpoint", Label: "endpoint", Value: r.Host, Status: "ok"},
	), nil
}

// closeRedisPools 提交后回收该资源的全部连接池（含旧指纹池；旧池即使关闭失败也不会再被新请求命中）
func closeRedisPools(code string) {
	if n := rdm.CloseResourceConns(code); n > 0 {
		logx.Infof("[redis] closed %d conn pool(s) for resource %s", n, code)
	}
}
