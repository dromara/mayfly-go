package application

import (
	"context"
	"encoding/json"
	"errors"
	"mayfly-go/internal/resource/application/dto"
	"mayfly-go/internal/resource/domain/entity"
	"mayfly-go/pkg/model"
	"testing"
)

// TestAttrRebuildResumesFromCheckpoint 中断后重新保存定义必须从检查点续跑：
// 已提交前缀不重做（前缀行的既有偏差原样保留即证明跳过、且未整体删旧），
// 检查点之后缺失的索引行按源值补齐
func TestAttrRebuildResumesFromCheckpoint(t *testing.T) {
	old := resourceMaintainBatchSize
	resourceMaintainBatchSize = 2
	t.Cleanup(func() { resourceMaintainBatchSize = old })

	env := newTestEnv(t)
	ctx := context.Background()

	// 建可检索定义（无存量资源，首次重建空转至 ready），再经保存链路写入 4 条资源（各自同步写索引）
	def, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{
		ResourceType: 7, AttrKey: "env", Label: "环境", DataType: entity.AttrTypeString, Searchable: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	codes := make([]string, 0, 4)
	for i, e := range []string{"c1", "c2", "c3", "c4"} {
		vo, err := env.app.Save(ctx, &dto.SaveReq{
			Type: 7, Name: "r-" + e, Host: "10.7.7." + e[1:2], Port: 6400 + i, Variant: "standalone", Tags: []string{"tag/"},
			Extra: map[string]any{"custom": map[string]any{"env": e}},
		})
		if err != nil {
			t.Fatalf("create %s: %v", e, err)
		}
		codes = append(codes, vo.Code)
	}

	// 伪造中断态：批次 [1,2] 已提交后进程被杀 → 检查点落在第 2 行，状态 failed。
	// 前缀第 2 行注入偏差（stale-kept）：续跑若错误重做前缀（含整体删旧），偏差会被覆盖；
	// 检查点之后删掉索引行：模拟末批未提交，续跑必须按源值补齐
	var idx entity.ResourceAttrIndex
	if err := env.db.Where("resource_code = ? AND attr_key = ?", codes[1], "env").First(&idx).Error; err != nil {
		t.Fatal(err)
	}
	if err := env.db.Model(&entity.ResourceAttrIndex{}).Where("id = ?", idx.Id).
		Update("str_val", "stale-kept").Error; err != nil {
		t.Fatal(err)
	}
	if err := env.db.Where("resource_code IN ? AND attr_key = ?", codes[2:], "env").
		Delete(&entity.ResourceAttrIndex{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := env.app.stateRepo.Save(ctx, &entity.ResourceTypeState{
		ResourceType: 7, State: entity.TypeStateFailed,
		TaskKey: rebuildTaskKey(7, &entity.ResourceAttrDef{AttrKey: "env", Searchable: true}),
		Cursor:  "2", LastError: "simulated interruption",
	}); err != nil {
		t.Fatal(err)
	}

	// 重新保存同一可检索定义（能力未变，TaskKey 一致）→ failed 触发重建重试，必须从 id>2 续跑
	if _, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{
		Id: model.Uint64(def.Id), ResourceType: 7, AttrKey: "env", Label: "环境",
		DataType: entity.AttrTypeString, Searchable: true,
	}); err != nil {
		t.Fatalf("resume rebuild: %v", err)
	}

	var rows []entity.ResourceAttrIndex
	if err := env.db.Where("attr_key = ?", "env").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 {
		t.Fatalf("index rows after resume = %d, want 4", len(rows))
	}
	byCode := map[string]string{}
	for _, r := range rows {
		byCode[r.ResourceCode] = r.StrVal
	}
	// 前缀未被重做：第 2 行仍是注入的偏差值；第 1 行原值也在（整体删旧会把前缀清光）
	if byCode[codes[1]] != "stale-kept" {
		t.Fatalf("resume must not rebuild committed prefix, row2 str = %q", byCode[codes[1]])
	}
	if byCode[codes[0]] != "c1" {
		t.Fatalf("row1 str = %q", byCode[codes[0]])
	}
	// 检查点之后按源值补齐
	if byCode[codes[2]] != "c3" || byCode[codes[3]] != "c4" {
		t.Fatalf("rows after checkpoint must be rebuilt from source: %v", byCode)
	}
	st, err := env.app.stateRepo.Get(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if st.State != entity.TypeStateReady || st.Cursor != "" {
		t.Fatalf("state after resume = %+v", st)
	}
}

// TestAttrRebuildCapabilityChangeResetsCheckpoint 能力位变化等于换重建逻辑，旧检查点必须作废：
// 伪造一个「续跑即全跳过」的越界检查点，翻转 unique 后重新保存应触发全量重建并暴露重复值
func TestAttrRebuildCapabilityChangeResetsCheckpoint(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	def, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{
		ResourceType: 7, AttrKey: "env", Label: "环境", DataType: entity.AttrTypeString, Searchable: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	// 两条重复值（无 unique 时允许）
	for i, host := range []string{"10.8.8.1", "10.8.8.2"} {
		if _, err := env.app.Save(ctx, &dto.SaveReq{
			Type: 7, Name: host, Host: host, Port: 6500 + i, Variant: "standalone", Tags: []string{"tag/"},
			Extra: map[string]any{"custom": map[string]any{"env": "same"}},
		}); err != nil {
			t.Fatalf("create %s: %v", host, err)
		}
	}

	// 伪造 failed + 越界检查点：若续跑错误沿用该检查点，重建会零处理并「成功」
	if err := env.app.stateRepo.Save(ctx, &entity.ResourceTypeState{
		ResourceType: 7, State: entity.TypeStateFailed,
		TaskKey: rebuildTaskKey(7, &entity.ResourceAttrDef{AttrKey: "env", Searchable: true}),
		Cursor:  "9999", LastError: "simulated",
	}); err != nil {
		t.Fatal(err)
	}

	// 开启 unique（能力位变化 → TaskKey 变化）：必须重置为全量重建，重复值被暴露
	if _, err := env.attrApp.Save(ctx, &dto.AttrDefSaveReq{
		Id: model.Uint64(def.Id), ResourceType: 7, AttrKey: "env", Label: "环境",
		DataType: entity.AttrTypeString, Searchable: true, UniqueAttr: true,
	}); err == nil {
		t.Fatal("capability change must trigger full rebuild and surface duplicates")
	}
	st, err := env.app.stateRepo.Get(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if st.State != entity.TypeStateFailed {
		t.Fatalf("state after duplicate rebuild = %+v", st)
	}
}

// 坏损检查点必须报错，不得静默猜起点（猜大则静默漏行）
func TestParseRebuildCursorFailClosed(t *testing.T) {
	if v, err := parseRebuildCursor(""); err != nil || v != 0 {
		t.Fatalf("empty cursor = %d, %v", v, err)
	}
	if v, err := parseRebuildCursor(" 42 "); err != nil || v != 42 {
		t.Fatalf("cursor = %d, %v", v, err)
	}
	if _, err := parseRebuildCursor("abc"); !errors.Is(err, ErrInvalidAttr) {
		t.Fatalf("invalid cursor err = %v", err)
	}
	if _, err := parseRebuildCursor("-1"); !errors.Is(err, ErrInvalidAttr) {
		t.Fatalf("negative cursor err = %v", err)
	}
}

// 变更审计判等：数值形态差异（int64 vs JSON float64）不得产生假变更；
// 真类型差异（数字 vs 字符串）与嵌套结构差异必须被检出
func TestNormalizedEqualSemanticDiff(t *testing.T) {
	yes := [][2]any{
		{int64(6379), float64(6379)},
		{int(1), float32(1)},
		{json.Number("10"), int64(10)},
		{map[string]any{"a": int64(1), "b": "x"}, map[string]any{"b": "x", "a": float64(1)}},
		{[]any{int64(1), "a"}, []any{float64(1), "a"}},
		{nil, nil},
	}
	for i, c := range yes {
		if !normalizedEqual(c[0], c[1]) {
			t.Fatalf("case %d must be equal: %#v vs %#v", i, c[0], c[1])
		}
	}
	no := []struct {
		a, b any
		desc string
	}{
		{int64(1), "1", "number vs numeric string"},
		{true, "true", "bool vs string"},
		{float64(1), int64(2), "different numbers"},
		{nil, "", "nil vs empty string"},
		{map[string]any{"a": int64(1)}, map[string]any{"a": "1"}, "nested type change"},
		{[]any{int64(1)}, []any{int64(1), int64(2)}, "slice length"},
		{struct{ X int }{1}, struct{ X int }{1}, "unknown type fail-loud"},
	}
	for _, c := range no {
		if normalizedEqual(c.a, c.b) {
			t.Fatalf("%s must be unequal", c.desc)
		}
	}
}

// buildDiff 端到端：新值来自请求（int64/嵌套），旧值来自库中 JSON 回读（float64），
// 同数值不记变更，真变更（含嵌套）必须记
func TestBuildDiffIgnoresNumericForm(t *testing.T) {
	newTestEnv(t)
	mk := func(extra map[string]any) *entity.Resource {
		return &entity.Resource{ResourcePublic: entity.ResourcePublic{ExtraData: model.ExtraData{Extra: extra}}}
	}
	old := mk(map[string]any{"custom": map[string]any{
		"nodes": []any{"a:6379"}, "replicas": float64(3), "tags": []any{int64(1), int64(2)},
	}})
	nr := mk(map[string]any{"custom": map[string]any{
		"nodes": []any{"a:6379", "b:6380"}, "replicas": int64(3), "tags": []any{"1", 2.0},
	}})
	got := map[string]bool{}
	for _, d := range buildDiff(old, nr) {
		got[d.Key] = true
	}
	if got["custom.replicas"] {
		t.Fatalf("int64 vs float64 same value must not be a change: %v", got)
	}
	if !got["custom.nodes"] || !got["custom.tags"] {
		t.Fatalf("real changes must be recorded: %v", got)
	}

	// 内置标量列仍走精确比较（port 变化必须记录）
	old2, nr2 := mk(nil), mk(nil)
	old2.Port, nr2.Port = 6379, 6380
	found := false
	for _, d := range buildDiff(old2, nr2) {
		if d.Key == "port" {
			found = true
		}
	}
	if !found {
		t.Fatal("port change must be recorded")
	}
}
