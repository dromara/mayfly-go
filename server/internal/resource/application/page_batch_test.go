package application

import (
	"context"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/resource/application/dto"
	tagdto "mayfly-go/internal/tag/application/dto"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"strconv"
	"testing"
)

type seededResource struct {
	typ  int8
	code string
}

// seedBatchResources 创建两类夹具资源（容器无凭证、Kafka 有凭证），并配置标签树与账号可达标签。
func seedBatchResources(t *testing.T, env *testEnv) []seededResource {
	t.Helper()
	ctx := context.Background()
	rows := make([]seededResource, 0, 4)
	for i, host := range []string{"10.2.0.1", "10.2.0.2"} {
		vo, err := env.app.Save(ctx, createReq(7, "c-"+host, host, i+1))
		if err != nil {
			t.Fatalf("create container %d: %v", i, err)
		}
		rows = append(rows, seededResource{typ: 7, code: vo.Code})
	}
	for i, host := range []string{"10.2.0.3:9092", "10.2.0.4:9092"} {
		vo, err := env.app.Save(ctx, &dto.SaveReq{
			Type: 8, Name: "k-" + host, Host: host, Tags: []string{"tag/"},
			AuthCerts: []*tagentity.ResourceAuthCert{{Code: "cert" + host, Username: "u", Ciphertext: "p", CiphertextType: tagentity.AuthCertCiphertextTypePassword}},
		})
		if err != nil {
			t.Fatalf("create kafka %d: %v", i, err)
		}
		rows = append(rows, seededResource{typ: 8, code: vo.Code})
	}
	env.tag.accountTags = tagdto.SimpleTagTrees{}
	for _, row := range rows {
		path := "tag/" + strconv.Itoa(int(row.typ)) + "|" + row.code + "/"
		env.tag.paths[row.code] = []string{path}
		env.tag.accountTags = append(env.tag.accountTags, &tagdto.SimpleTagTree{
			Type: tagentity.TagType(row.typ), Code: row.code, CodePath: path,
		})
	}
	return rows
}

func resetBatchCounters(env *testEnv) {
	env.tag.getAccountTagsCalls = 0
	env.tag.lastAccountTagsQuery = nil
	env.tag.listTagPathsByResourcesCalls = 0
	env.tag.lastTagPathResources = nil
	env.tag.listTagPathCalls = 0
	env.certs.listResourceAuthCertsByResourcesCall = 0
	env.certs.lastCertResources = nil
	env.certs.listResourceAuthCertsCall = 0
}

func containsCode(codes []string, target string) bool {
	for _, code := range codes {
		if code == target {
			return true
		}
	}
	return false
}

// 统一资源列表首屏不得按行/按类型逐条查库：
// 跨类型可达标签、标签路径、授权凭证、类型状态都必须批量加载，否则每次翻页
// 都产生数十次 DB 往返（远程库/大凭证表下首屏会到秒级）。
func TestUnifiedPageListBatchesReachableTagsAndRelations(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	rows := seedBatchResources(t, env)
	resetBatchCounters(env)

	res, err := env.app.PageList(ctx, 1, &dto.QueryReq{Type: 0, PageNum: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("unified page: %v", err)
	}
	if res.Total != 4 || len(res.List) != 4 {
		t.Fatalf("total=%d len=%d, want 4/4", res.Total, len(res.List))
	}
	if env.tag.getAccountTagsCalls != 1 {
		t.Fatalf("GetAccountTags calls = %d, want 1 (batched across types)", env.tag.getAccountTagsCalls)
	}
	if env.tag.listTagPathsByResourcesCalls != 1 {
		t.Fatalf("tag ListTagPathsByResources calls = %d, want 1 (batched tag paths)", env.tag.listTagPathsByResourcesCalls)
	}
	if env.tag.listTagPathCalls != 0 {
		t.Fatalf("per-row ListTagPathByTypeAndCode calls = %d, want 0", env.tag.listTagPathCalls)
	}
	if env.certs.listResourceAuthCertsByResourcesCall != 1 {
		t.Fatalf("auth cert ListResourceAuthCertsByResources calls = %d, want 1 (batched certs)", env.certs.listResourceAuthCertsByResourcesCall)
	}
	if env.certs.listResourceAuthCertsCall != 0 {
		t.Fatalf("per-row ListResourceAuthCerts calls = %d, want 0", env.certs.listResourceAuthCertsCall)
	}

	// 标签路径按整页资源分组请求，两类资源都必须在内
	if len(env.tag.lastTagPathResources) != 2 {
		t.Fatalf("tag resources = %+v, want types 7 and 8", env.tag.lastTagPathResources)
	}
	for _, row := range rows {
		if !containsCode(env.tag.lastTagPathResources[row.typ], row.code) {
			t.Fatalf("tag resources missing %d:%s: %+v", row.typ, row.code, env.tag.lastTagPathResources)
		}
	}
	// 凭证批量请求只包含 UsesAuthCert 的类型（容器类型不得触发凭证查询）
	if len(env.certs.lastCertResources) != 1 || len(env.certs.lastCertResources[8]) != 2 {
		t.Fatalf("cert resources = %+v, want only type 8 with 2 codes", env.certs.lastCertResources)
	}
	if _, ok := env.certs.lastCertResources[7]; ok {
		t.Fatalf("cert resources must not include non-UsesAuthCert type 7: %+v", env.certs.lastCertResources)
	}

	tagged, certed := 0, 0
	for _, vo := range res.List {
		if len(vo.Tags) == 0 {
			t.Fatalf("row %s tags empty, batch preload lost", vo.Code)
		}
		tagged++
		if vo.Type == 8 {
			if len(vo.AuthCerts) != 1 || vo.AuthCerts[0].Ciphertext != "" {
				t.Fatalf("row %s auth certs = %+v", vo.Code, vo.AuthCerts)
			}
			certed++
		} else if len(vo.AuthCerts) != 0 {
			t.Fatalf("row %s type %d must not load auth certs: %+v", vo.Code, vo.Type, vo.AuthCerts)
		}
	}
	if tagged != 4 || certed != 2 {
		t.Fatalf("tagged=%d certed=%d, want 4/2", tagged, certed)
	}

	// Counts 同样按多类型一次取回可达标签，而不是每类型各查一组
	resetBatchCounters(env)
	counts, err := env.app.Counts(ctx, 1, []int8{7, 8, 7}, "")
	if err != nil {
		t.Fatalf("counts: %v", err)
	}
	if env.tag.getAccountTagsCalls != 1 {
		t.Fatalf("Counts GetAccountTags calls = %d, want 1", env.tag.getAccountTagsCalls)
	}
	k7, _ := consts.ResourceTypeKey(7)
	k8, _ := consts.ResourceTypeKey(8)
	if counts[k7] != 2 || counts[k8] != 2 {
		t.Fatalf("counts = %+v, want %s=2 %s=2", counts, k7, k8)
	}
}

// 单类型列表走单类型分支时，标签与凭证同样批量加载，且凭证加载仍按类型能力位收敛。
func TestSingleTypePageListBatchesRelations(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	seedBatchResources(t, env)

	resetBatchCounters(env)
	kafkaPage, err := env.app.PageList(ctx, 1, &dto.QueryReq{Type: 8, PageNum: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("kafka page: %v", err)
	}
	if kafkaPage.Total != 2 {
		t.Fatalf("kafka total = %d, want 2", kafkaPage.Total)
	}
	if env.tag.getAccountTagsCalls != 1 || env.tag.listTagPathsByResourcesCalls != 1 || env.tag.listTagPathCalls != 0 {
		t.Fatalf("kafka tag calls: account=%d batchPaths=%d perRow=%d, want 1/1/0",
			env.tag.getAccountTagsCalls, env.tag.listTagPathsByResourcesCalls, env.tag.listTagPathCalls)
	}
	if env.certs.listResourceAuthCertsByResourcesCall != 1 || env.certs.listResourceAuthCertsCall != 0 {
		t.Fatalf("kafka cert calls: batch=%d perRow=%d, want 1/0",
			env.certs.listResourceAuthCertsByResourcesCall, env.certs.listResourceAuthCertsCall)
	}
	if len(env.tag.lastTagPathResources) != 1 || len(env.tag.lastTagPathResources[8]) != 2 {
		t.Fatalf("kafka tag resources = %+v, want only type 8 with 2 codes", env.tag.lastTagPathResources)
	}
	if len(env.certs.lastCertResources) != 1 || len(env.certs.lastCertResources[8]) != 2 {
		t.Fatalf("kafka cert resources = %+v, want only type 8 with 2 codes", env.certs.lastCertResources)
	}
	for _, vo := range kafkaPage.List {
		if len(vo.Tags) == 0 || len(vo.AuthCerts) != 1 {
			t.Fatalf("kafka row %s tags=%v certs=%d", vo.Code, vo.Tags, len(vo.AuthCerts))
		}
	}

	resetBatchCounters(env)
	containerPage, err := env.app.PageList(ctx, 1, &dto.QueryReq{Type: 7, PageNum: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("container page: %v", err)
	}
	if containerPage.Total != 2 {
		t.Fatalf("container total = %d, want 2", containerPage.Total)
	}
	if env.tag.getAccountTagsCalls != 1 || env.tag.listTagPathsByResourcesCalls != 1 || env.tag.listTagPathCalls != 0 {
		t.Fatalf("container tag calls: account=%d batchPaths=%d perRow=%d, want 1/1/0",
			env.tag.getAccountTagsCalls, env.tag.listTagPathsByResourcesCalls, env.tag.listTagPathCalls)
	}
	if env.certs.listResourceAuthCertsByResourcesCall != 0 {
		t.Fatalf("container must not query auth certs: batch=%d", env.certs.listResourceAuthCertsByResourcesCall)
	}
	for _, vo := range containerPage.List {
		if len(vo.Tags) == 0 || len(vo.AuthCerts) != 0 {
			t.Fatalf("container row %s tags=%v certs=%d", vo.Code, vo.Tags, len(vo.AuthCerts))
		}
	}
}

// 可达 code 必须按返回行自身的 (type, code) 归类：不能把其他类型路径里嵌套的
// 父类型段当作本类型可达资源（与逐类型独立查询结果严格一致）。
func TestReachableCodesByTypesExtractsOnlyOwnTypeRows(t *testing.T) {
	env := newTestEnv(t)
	env.tag.accountTags = tagdto.SimpleTagTrees{
		{Type: 8, Code: "kafka_k1", CodePath: "tag/7|c_ghost/8|kafka_k1/"},
		{Type: 7, Code: "c1", CodePath: "tag/7|c1/"},
	}
	resetBatchCounters(env)

	got := env.app.reachableCodesByTypes(context.Background(), 1, []int8{7, 7, 8}, "")
	if env.tag.getAccountTagsCalls != 1 {
		t.Fatalf("GetAccountTags calls = %d, want 1", env.tag.getAccountTagsCalls)
	}
	if q := env.tag.lastAccountTagsQuery; q == nil || len(q.TypePaths) != 2 || len(q.Types) != 0 {
		t.Fatalf("account tags query = %+v, want 2 unique TypePaths and no Types", env.tag.lastAccountTagsQuery)
	}
	if len(got) != 2 || len(got[7]) != 1 || got[7][0] != "c1" {
		t.Fatalf("type 7 codes = %v, want [c1] (must not extract nested ghost code)", got[7])
	}
	if len(got[8]) != 1 || got[8][0] != "kafka_k1" {
		t.Fatalf("type 8 codes = %v, want [kafka_k1]", got[8])
	}
}

// 计数按类型可达集合收敛：某个类型无任何可达标签时必须统计为 0，
// 不能因缺失 code 集合退化成该类型全量统计。
func TestCountsFailClosedWhenTypeHasNoReachableTags(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	rows := seedBatchResources(t, env)
	env.tag.accountTags = tagdto.SimpleTagTrees{}
	for _, row := range rows {
		if row.typ != 7 {
			continue
		}
		env.tag.accountTags = append(env.tag.accountTags, &tagdto.SimpleTagTree{
			Type: tagentity.TagType(7), Code: row.code, CodePath: "tag/7|" + row.code + "/",
		})
	}
	resetBatchCounters(env)

	counts, err := env.app.Counts(ctx, 1, []int8{7, 8}, "")
	if err != nil {
		t.Fatalf("counts: %v", err)
	}
	if env.tag.getAccountTagsCalls != 1 {
		t.Fatalf("Counts GetAccountTags calls = %d, want 1", env.tag.getAccountTagsCalls)
	}
	k7, _ := consts.ResourceTypeKey(7)
	k8, _ := consts.ResourceTypeKey(8)
	if counts[k7] != 2 || counts[k8] != 0 {
		t.Fatalf("counts = %+v, want %s=2 %s=0", counts, k7, k8)
	}
}
