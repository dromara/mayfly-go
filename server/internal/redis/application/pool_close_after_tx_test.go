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

// TestRedisListenerClosesPools 连接池回收必须在资源提交之后由 ChangeListener 触发：
// 监听器经资源模块 base.AfterCommit 执行，事务失败时配置未变、不会误拆活跃会话的池；
// 且必须按资源 code 回收全部指纹池（旧配置池不再被命中）。
func TestRedisListenerClosesPools(t *testing.T) {
	def, err := resourceapp.GetTypeDef(consts.ResourceTypeRedis)
	if err != nil {
		t.Fatalf("redis type not registered: %v", err)
	}
	if def.CodePrefix != "redis_" || def.Perm.Save != "resource:redis:save" || def.Perm.Delete != "resource:redis:del" {
		t.Fatalf("unexpected redis type def: %+v", def)
	}
	if !def.Capabilities.UsesAuthCert || !def.Capabilities.RequireAuthCert {
		t.Fatalf("redis capabilities = %+v", def.Capabilities)
	}

	src, err := os.ReadFile("resource_type.go")
	if err != nil {
		t.Fatalf("read resource_type.go: %v", err)
	}
	body := string(src)
	if !strings.Contains(body, "resourceapp.WithPoolEvictListener(closeRedisPools)") {
		t.Fatalf("必须通过 WithPoolEvictListener(closeRedisPools) 注册连接池回收监听器")
	}
	if !strings.Contains(body, "rdm.CloseResourceConns(") {
		t.Fatal("closeRedisPools 必须按 code 回收全部指纹连接池")
	}

	// 回调不得修改资源实体或 panic（无连接池时回收是空操作）
	l := resourceapp.NewPoolEvictListener(closeRedisPools)
	r := &resentity.Resource{Type: consts.ResourceTypeRedis, Code: "redis_none"}
	l.AfterSave(context.Background(), r)
	l.AfterDelete(context.Background(), r)
}
