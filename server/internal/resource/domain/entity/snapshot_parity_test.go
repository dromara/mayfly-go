package entity

import (
	"mayfly-go/pkg/utils/collx"
	"reflect"
	"testing"
)

// 快照与公开列的一致性守卫。
//
// ResourceSnapshot 是业务模块唯一读取资源语义的入口：新增公开列却忘了同步快照，
// 业务模块就永远读不到这一列（连接配置、指标、AI 目录都受影响），且不会有任何报错。
func TestResourceSnapshotMirrorsPublicColumns(t *testing.T) {
	// 快照刻意不含：审计/逻辑删除基座、extra 容器（快照用独立的 Extra 字段）、内部列
	skip := map[string]bool{
		"Model":       true,
		"ExtraData":   true,
		"IdentityKey": true,
		"AliveToken":  true,
		"SecretKeys":  true,
	}

	pub := reflect.TypeOf(ResourcePublic{})
	snap := reflect.TypeOf(ResourceSnapshot{})
	for i := 0; i < pub.NumField(); i++ {
		f := pub.Field(i)
		if f.Anonymous || skip[f.Name] {
			continue
		}
		sf, ok := snap.FieldByName(f.Name)
		if !ok {
			t.Errorf("公开列 %s 未同步到 ResourceSnapshot：业务模块将读不到该列", f.Name)
			continue
		}
		if sf.Type != f.Type {
			t.Errorf("ResourceSnapshot.%s 类型 = %v, 公开列类型 = %v", f.Name, sf.Type, f.Type)
		}
	}
}

func TestToSnapshotCopiesPublicColumnsAndExcludesInternals(t *testing.T) {
	r := &Resource{
		ResourcePublic: ResourcePublic{
			Type:                 3,
			Code:                 "redis_x",
			Name:                 "n",
			Variant:              "cluster",
			Host:                 "h",
			Port:                 6379,
			SshTunnelMachineCode: "machine_1",
			Status:               StatusEnable,
			Remark:               "remark",
			IdentityKey:          "identity",
			AliveToken:           7,
			SecretKeys:           "password",
		},
		SecretAttrs: "cipher",
	}
	r.Extra = collx.M{"db": "0", ExtraCustomKey: map[string]any{"env": "prod"}}

	snap := r.ToSnapshot()

	if snap.Type != r.Type || snap.Code != r.Code || snap.Name != r.Name || snap.Variant != r.Variant ||
		snap.Host != r.Host || snap.Port != r.Port || snap.SshTunnelMachineCode != r.SshTunnelMachineCode ||
		snap.Status != r.Status || snap.Remark != r.Remark {
		t.Fatalf("快照未完整复制公开列: %+v", snap)
	}
	if snap.SecretHash == "" {
		t.Fatal("有密文时快照必须带密文摘要（连接指纹依赖它）")
	}
	if _, ok := snap.Extra[ExtraCustomKey]; ok {
		t.Fatal("快照不得携带自定义属性（业务模块不应感知用户自定义字段）")
	}
	if snap.Extra["db"] != "0" {
		t.Fatalf("内置属性必须保留在快照 extra 中: %+v", snap.Extra)
	}
	// 深拷贝：调用方改快照不得影响实体
	snap.Extra["db"] = "9"
	if r.Extra["db"] != "0" {
		t.Fatal("快照 extra 必须深拷贝，不能与实体共享引用")
	}
}
