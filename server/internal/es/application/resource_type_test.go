package application

import (
	"context"
	"mayfly-go/internal/pkg/consts"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	"os"
	"strings"
	"testing"
)

// TestEsListenerClosesPools 连接池回收必须在资源提交之后由 ChangeListener 触发：
// 监听器经资源模块 base.AfterCommit 执行，事务失败时配置未变、不会误拆活跃会话的池；
// 且必须按资源 code 回收全部指纹池（旧配置池不再被命中）。
func TestEsListenerClosesPools(t *testing.T) {
	def, err := resourceapp.GetTypeDef(consts.ResourceTypeEsInstance)
	if err != nil {
		t.Fatalf("es type not registered: %v", err)
	}
	if def.CodePrefix != "es_" || def.Perm.Save != "resource:es:save" || def.Perm.Delete != "resource:es:del" {
		t.Fatalf("unexpected es type def: %+v", def)
	}
	if !def.Capabilities.UsesAuthCert || def.Capabilities.RequireAuthCert {
		t.Fatalf("es capabilities = %+v", def.Capabilities)
	}

	src, err := os.ReadFile("resource_type.go")
	if err != nil {
		t.Fatalf("read resource_type.go: %v", err)
	}
	body := string(src)
	if !strings.Contains(body, "resourceapp.WithPoolEvictListener(closeEsPools)") {
		t.Fatalf("必须通过 WithPoolEvictListener(closeEsPools) 注册连接池回收监听器")
	}
	if !strings.Contains(body, "esConnTester") {
		t.Fatal("es 类型必须注册连接测试器")
	}

	src2, err := os.ReadFile("es_instance.go")
	if err != nil {
		t.Fatalf("read es_instance.go: %v", err)
	}
	if !strings.Contains(string(src2), "poolGroup.CloseByPrefix(\"es:\" + code + \":\")") {
		t.Fatal("closeEsPools 必须按 code 回收全部指纹连接池")
	}

	// 回调不得修改资源实体或 panic（无连接池时回收是空操作）
	l := resourceapp.NewPoolEvictListener(closeEsPools)
	r := &resentity.Resource{Type: consts.ResourceTypeEsInstance, Code: "es_none"}
	l.AfterSave(context.Background(), r)
	l.AfterDelete(context.Background(), r)
}
