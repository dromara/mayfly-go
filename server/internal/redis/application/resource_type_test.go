package application

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"mayfly-go/internal/redis/rdm"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	"mayfly-go/pkg/utils/collx"
)

func TestRedisNormalizeSaveByVariant(t *testing.T) {
	ctx := context.Background()
	n := redisNormalizer{}

	// standalone：仅 trim host
	r := &resentity.Resource{Variant: string(rdm.StandaloneMode), Host: "  10.0.0.1:6379  "}
	if err := n.NormalizeSave(ctx, nil, r, &resourceapp.SaveContext{}); err != nil {
		t.Fatalf("standalone normalize: %v", err)
	}
	if r.Host != "10.0.0.1:6379" {
		t.Fatalf("standalone host = %q", r.Host)
	}

	// cluster：nodes 数组拼装为 host，并归一（去空白/丢弃空项）
	r = &resentity.Resource{
		Variant: string(rdm.ClusterMode),
		Extra:   collx.M{"nodes": []any{" h1:6379 ", "", "h2:6379"}},
	}
	if err := n.NormalizeSave(ctx, nil, r, &resourceapp.SaveContext{}); err != nil {
		t.Fatalf("cluster normalize: %v", err)
	}
	if r.Host != "h1:6379,h2:6379" {
		t.Fatalf("cluster host = %q", r.Host)
	}
	if got := r.Extra["nodes"]; !reflect.DeepEqual(got, []string{"h1:6379", "h2:6379"}) {
		t.Fatalf("cluster nodes = %#v", got)
	}

	// sentinel：masterName + nodes 拼装为 master=h1:p1,h2:p2
	r = &resentity.Resource{
		Variant: string(rdm.SentinelMode),
		Extra:   collx.M{"masterName": "  mymaster  ", "nodes": []string{"s1:26379", "s2:26379"}},
	}
	if err := n.NormalizeSave(ctx, nil, r, &resourceapp.SaveContext{}); err != nil {
		t.Fatalf("sentinel normalize: %v", err)
	}
	if r.Host != "mymaster=s1:26379,s2:26379" {
		t.Fatalf("sentinel host = %q", r.Host)
	}
	if r.Extra["masterName"] != "mymaster" {
		t.Fatalf("sentinel masterName = %v", r.Extra["masterName"])
	}

	// 缺节点 / 缺 masterName 返回 ErrInvalidAttr
	for _, tc := range []struct {
		name string
		r    *resentity.Resource
	}{
		{"cluster without nodes", &resentity.Resource{Variant: string(rdm.ClusterMode), Extra: collx.M{}}},
		{"cluster empty nodes", &resentity.Resource{Variant: string(rdm.ClusterMode), Extra: collx.M{"nodes": []any{"", "  "}}}},
		{"sentinel without master", &resentity.Resource{Variant: string(rdm.SentinelMode), Extra: collx.M{"nodes": []string{"s1:26379"}}}},
		{"sentinel without nodes", &resentity.Resource{Variant: string(rdm.SentinelMode), Extra: collx.M{"masterName": "m"}}},
	} {
		if err := n.NormalizeSave(ctx, nil, tc.r, &resourceapp.SaveContext{}); !errors.Is(err, resourceapp.ErrInvalidAttr) {
			t.Fatalf("%s: want ErrInvalidAttr, got %v", tc.name, err)
		}
	}
}

func TestRedisHydrateFormByVariant(t *testing.T) {
	h := redisHydrator{}

	// cluster：host 拆回 nodes，清理 masterName
	extra := map[string]any{"nodes": []string{"stale"}, "masterName": "stale"}
	h.HydrateForm(&resentity.Resource{Variant: string(rdm.ClusterMode), Host: "h1:6379, h2:6379"}, extra)
	if got := extra["nodes"]; !reflect.DeepEqual(got, []string{"h1:6379", "h2:6379"}) {
		t.Fatalf("cluster nodes = %#v", got)
	}
	if _, ok := extra["masterName"]; ok {
		t.Fatalf("cluster masterName should be removed: %#v", extra)
	}

	// sentinel：masterName + nodes
	extra = map[string]any{}
	h.HydrateForm(&resentity.Resource{Variant: string(rdm.SentinelMode), Host: "mymaster=s1:26379,s2:26379"}, extra)
	if extra["masterName"] != "mymaster" {
		t.Fatalf("sentinel masterName = %v", extra["masterName"])
	}
	if got := extra["nodes"]; !reflect.DeepEqual(got, []string{"s1:26379", "s2:26379"}) {
		t.Fatalf("sentinel nodes = %#v", got)
	}

	// sentinel 历史数据无 masterName 前缀时仅拆出节点
	extra = map[string]any{}
	h.HydrateForm(&resentity.Resource{Variant: string(rdm.SentinelMode), Host: "s1:26379"}, extra)
	if extra["masterName"] != "" || !reflect.DeepEqual(extra["nodes"], []string{"s1:26379"}) {
		t.Fatalf("legacy sentinel hydrate = %#v", extra)
	}

	// standalone：仅 host 列，清理结构化键
	extra = map[string]any{"nodes": []string{"stale"}, "masterName": "stale"}
	h.HydrateForm(&resentity.Resource{Variant: string(rdm.StandaloneMode), Host: "10.0.0.1:6379"}, extra)
	if len(extra) != 0 {
		t.Fatalf("standalone extra should not contain structured keys: %#v", extra)
	}
}

// 端点必须带端口：缺端口不会在保存时报错，而是延到建连时以「连接失败」暴露，
// 用户已保存成功且看不出原因（旧编辑页有这条拦截，随页面下线一起丢失）
func TestRedisValidateSaveRequiresPort(t *testing.T) {
	ctx := context.Background()
	v := redisValidator{}

	// 放行形态：单机 host:port、集群多节点、集群 ip:port@busPort、IPv6 带括号
	for _, ok := range []struct{ variant, host string }{
		{string(rdm.StandaloneMode), "10.0.0.1:6379"},
		{string(rdm.StandaloneMode), "[::1]:6379"},
		{string(rdm.ClusterMode), "h1:6379,h2:6380"},
		{string(rdm.ClusterMode), "10.0.0.1:6379@16379,10.0.0.2:6380@16380"},
		{string(rdm.SentinelMode), "mymaster=s1:26379,s2:26380"},
	} {
		r := &resentity.Resource{Variant: ok.variant, Host: ok.host}
		if err := v.ValidateSave(ctx, nil, r, &resourceapp.SaveContext{}); err != nil {
			t.Errorf("variant %q host %q 应放行, got %v", ok.variant, ok.host, err)
		}
	}

	// 拒绝形态：无端口、空端口、端口非数字、越界端口、裸 IPv6
	for _, bad := range []struct{ variant, host string }{
		{string(rdm.StandaloneMode), "localhost"},
		{string(rdm.StandaloneMode), "10.0.0.1:"},
		{string(rdm.StandaloneMode), "10.0.0.1:abc"},
		{string(rdm.StandaloneMode), "10.0.0.1:70000"},
		{string(rdm.StandaloneMode), "::1"},
		{string(rdm.ClusterMode), "h1:6379,h2"},
		{string(rdm.ClusterMode), "h1:6379@abc"},
		{string(rdm.SentinelMode), "mymaster=s1:26379,s2"},
	} {
		r := &resentity.Resource{Variant: bad.variant, Host: bad.host}
		if err := v.ValidateSave(ctx, nil, r, &resourceapp.SaveContext{}); err == nil {
			t.Errorf("variant %q host %q 应被拒绝", bad.variant, bad.host)
		}
	}
}

// 拒绝时报错要带具体缺端口的条目：只说「格式错误」用户不知道该改哪一段
func TestRedisValidateSavePortErrorListsEntries(t *testing.T) {
	r := &resentity.Resource{Variant: string(rdm.ClusterMode), Host: "h1:6379,h2,h3"}
	err := redisValidator{}.ValidateSave(context.Background(), nil, r, &resourceapp.SaveContext{})
	if err == nil {
		t.Fatal("缺端口的集群节点必须被拒绝")
	}
	if !errors.Is(err, resourceapp.ErrInvalidAttr) {
		t.Fatalf("必须是属性级错误, got %T: %v", err, err)
	}
	// 技术细节（Error()）只列缺端口的条目，合法节点不应被一并抹进去
	if msg := err.Error(); !strings.Contains(msg, "h2") || !strings.Contains(msg, "h3") || strings.Contains(msg, "h1:6379") {
		t.Fatalf("报错应只列出缺端口的条目, got %q", msg)
	}
}
