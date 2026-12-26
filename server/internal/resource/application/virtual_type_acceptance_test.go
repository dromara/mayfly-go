package application

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"mayfly-go/internal/resource/application/dto"
	"mayfly-go/internal/resource/domain/entity"
	tagdto "mayfly-go/internal/tag/application/dto"
	tagentity "mayfly-go/internal/tag/domain/entity"
)

// 「新增一类资源」验收（方案 9.5 A01–A05）：
//
// 新增一类资源只需要两步：在 consts 登记类型元数据（受管类型集合的唯一真源）+ 在业务模块
// RegisterType 并按需挂能力接口。核心（internal/resource）与既有资源模块零改动。
//
// 本用例用一个「受管但当前没有任何业务模块实现」的类型（3）模拟新类型：夹具只注册了 7/8，
// 这里用完全自定义的前缀、属性集与能力实现把 注册 → 类型描述 → 保存 → 列表 → 测试连接 →
// 指标采样 → AI 目录能力 → 子树 → 删除 整条链路跑通；任何一环需要改核心才能通过，
// 都说明开闭性退化。

type vtConnTester struct{ calls int }

func (t *vtConnTester) TestConn(_ context.Context, _ *entity.Resource, _ *tagentity.ResourceAuthCert) (*ConnTestResult, error) {
	t.calls++
	return &ConnTestResult{
		DurationMs: 1,
		Message:    "ok",
		Details:    []DiagnosticItem{{Key: "probe", Label: "probe", Value: "ok", Status: "ok"}},
	}, nil
}

type vtDescriber struct{}

func (vtDescriber) Describe(r *entity.Resource) (string, map[string]any) {
	return r.Name, map[string]any{"host": r.Host, "port": r.Port}
}

type vtTargets struct{}

func (vtTargets) ListTargets(_ context.Context, r *entity.Resource, _ uint64) ([]*OperationTarget, error) {
	return []*OperationTarget{{Id: r.Code + ":t1", Code: "t1", Name: "target-1", Description: r.Name}}, nil
}

type vtMetrics struct{ calls int }

func (m *vtMetrics) ResourceName(r *entity.Resource) string { return r.Name }

func (m *vtMetrics) CollectMetrics(_ context.Context, _ *entity.Resource, metrics []string) (*MetricSnapshot, error) {
	m.calls++
	values := map[string]float64{}
	for _, name := range metrics {
		values[name] = 1
	}
	return &MetricSnapshot{Values: values, SampledAt: time.Now()}, nil
}

type vtTagNodeProvider struct{ calls int }

func (p *vtTagNodeProvider) BuildNodes(_ context.Context, r *entity.Resource, host *TagNodeHost) error {
	p.calls++
	host.Root.Children = append(host.Root.Children, &TreeNodeDescriptor{
		Code: r.Code + "-child", Type: r.Type, Name: "child",
	})
	return nil
}

func TestVirtualResourceTypeEndToEnd(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	tester := &vtConnTester{}
	metrics := &vtMetrics{}
	provider := &vtTagNodeProvider{}
	// 3 是受管类型但夹具未注册：等价于「刚在 consts 登记、尚无业务实现」的新类型
	const virtualType int8 = 3
	if !IsManagedType(virtualType) {
		t.Fatalf("类型 %d 必须是受管类型（consts 元数据已登记）", virtualType)
	}

	// A01/A02：无凭证的普通资源类型，仅靠注册即可接入（状态是公共列，不需要任何能力位）
	RegisterType(TypeDef{
		Type:          virtualType,
		ModelVersion:  1,
		Label:         "virtual.type",
		CodePrefix:    "virtual_",
		AttrSets:      []string{AttrSetHost, AttrSetHostPort},
		IdentityAttrs: []string{AttrHost, AttrPort},
		Perm:          Perm{Save: "virtual:save", Delete: "virtual:del"},
	},
		WithConnTester(func() ConnTester { return tester }),
		WithResourceDescriber(func() ResourceDescriber { return vtDescriber{} }),
		WithOperationTargetProvider(func() OperationTargetProvider { return vtTargets{} }),
		WithMetricProvider(func() MetricProvider { return metrics }),
		WithTagNodeProvider("vt.child", 10, func() TagNodeProvider { return provider }),
	)

	// 类型描述：核心按注册信息生成，不认识具体类型
	types, err := env.app.ListTypes(ctx)
	if err != nil {
		t.Fatalf("list types: %v", err)
	}
	found := false
	for _, td := range types {
		if td.Type == virtualType {
			found = true
			if td.Perm.Save != "virtual:save" || len(td.Schema.Fields) == 0 {
				t.Fatalf("类型描述不完整: %+v", td)
			}
		}
	}
	if !found {
		t.Fatal("虚拟类型未出现在 /resources/types")
	}

	// 保存：code 由注册表前缀生成
	// 带标签路径保存：新建且无标签/凭证时核心不构建子树（无父节点可挂），这里显式给一个标签路径
	vo, err := env.app.Save(ctx, &dto.SaveReq{Type: virtualType, Name: "v1", Host: "10.9.0.1", Port: 1234, Tags: []string{"default/"}})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if !strings.HasPrefix(vo.Code, "virtual_") {
		t.Fatalf("code = %q, want virtual_ 前缀", vo.Code)
	}
	if provider.calls == 0 {
		t.Fatal("TagNodeProvider 未被调用（A03 多层子树能力失效）")
	}

	// 列表：按标签树可达收敛，这里把该资源授权给账号 1
	env.tag.accountTags = tagdto.SimpleTagTrees{{
		Type: tagentity.TagType(virtualType), Code: vo.Code,
		CodePath: "tag/" + strconv.Itoa(int(virtualType)) + "|" + vo.Code + "/",
	}}
	page, err := env.app.PageList(ctx, 1, &dto.QueryReq{Type: virtualType, PageNum: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("page list: %v", err)
	}
	if page.Total != 1 || len(page.List) != 1 || page.List[0].Code != vo.Code {
		t.Fatalf("列表结果异常: total=%d list=%d", page.Total, len(page.List))
	}

	// A04 结构化连接测试
	res, err := env.app.TestConn(ctx, &dto.TestConnReq{Type: virtualType, Code: vo.Code})
	if err != nil {
		t.Fatalf("test conn: %v", err)
	}
	if tester.calls != 1 || len(res.Details) != 1 || res.Details[0].Status != "ok" {
		t.Fatalf("连接测试结果异常: %+v", res)
	}

	// A05 批量指标采样
	snap, err := env.app.CollectMetrics(ctx, virtualType, vo.Code, []string{"qps"})
	if err != nil {
		t.Fatalf("collect metrics: %v", err)
	}
	if metrics.calls != 1 || snap.Values["qps"] != 1 {
		t.Fatalf("指标采样异常: %+v", snap)
	}

	// AI 资源目录能力：按注册表懒解析
	if _, ok := GetResourceDescriber(virtualType); !ok {
		t.Fatal("ResourceDescriber 未按注册表解析")
	}
	if _, ok := GetOperationTargetProvider(virtualType); !ok {
		t.Fatal("OperationTargetProvider 未按注册表解析")
	}

	// 删除（软删行退出身份唯一索引）
	if err := env.app.Delete(ctx, vo.Code); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := env.app.GetByCode(ctx, vo.Code); err == nil {
		t.Fatal("删除后仍能读到资源")
	}
}
