package application

// GetDbConn 连接池工厂 ctx 回归：
// 连接池按 key 长期复用建池时捕获的工厂闭包。首轮建连失败（如目标库不可达）后池对象仍在池组里
// 但缓存为空；首请求结束其 ctx 被取消，后续重试复用旧工厂。若工厂回调闭包捕获首请求 ctx，
// 重试会在 ToDbInfo 首条查询（GetSecrets 查 t_resource）立即报 context canceled，
// 把真实建连错误盖掉。此用例锁住应用层闭包确实使用回调入参 ctx。

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	accessapp "mayfly-go/internal/access/application"
	"mayfly-go/internal/db/dbm"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/domain/repository"
	"mayfly-go/internal/pkg/consts"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/base"
)

type factoryCtxKey struct{}

type factoryCtxDbRepo struct {
	repository.Db
	db *entity.Db
}

func (r *factoryCtxDbRepo) GetByCode(ctx context.Context, code string) (*entity.Db, error) {
	return r.db, nil
}

type factoryCtxAccess struct{ accessapp.Access }

func (*factoryCtxAccess) CheckByCode(context.Context, int8, string) error { return nil }

type factoryCtxAuthCert struct{ tagapp.ResourceAuthCert }

func (*factoryCtxAuthCert) GetAuthCert(code string) (*tagentity.ResourceAuthCert, error) {
	return &tagentity.ResourceAuthCert{
		Code:         code,
		ResourceType: consts.ResourceTypeDbInstance,
		ResourceCode: "inst_stale_ctx",
	}, nil
}

type factoryCtxTagReader struct{ tagapp.TagTreeReader }

func (*factoryCtxTagReader) ListTagPathByTypeAndCode(context.Context, int8, string) ([]string, error) {
	return nil, nil
}

type factoryCtxInstance struct {
	Instance
	inst *entity.DbInstance
	fail error

	mu   sync.Mutex
	seen []any
}

func (p *factoryCtxInstance) GetByCode(context.Context, string) (*entity.DbInstance, error) {
	return p.inst, nil
}

func (p *factoryCtxInstance) ToDbInfo(ctx context.Context, _ *entity.DbInstance, _, _ string) (*dbi.DbInfo, error) {
	p.mu.Lock()
	p.seen = append(p.seen, ctx.Value(factoryCtxKey{}))
	p.mu.Unlock()
	// 模拟真实 ToDbInfo 里的查库：ctx 已取消时 IO 之前就会返回 context canceled
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, p.fail
}

func TestGetDbConnFactoryUsesCurrentCallerCtx(t *testing.T) {
	dbCode := fmt.Sprintf("dbname_factory_ctx_%d", time.Now().UnixNano())
	defer dbm.CloseDb(dbCode)

	const instCode = "inst_stale_ctx"
	const authCertCode = "ac_factory_ctx"
	realErr := errors.New("dial tcp 10.210.32.156:3306: connect: connection refused")
	probe := &factoryCtxInstance{
		inst: &entity.DbInstance{ResourceSnapshot: resentity.ResourceSnapshot{
			Type:    consts.ResourceTypeDbInstance,
			Code:    instCode,
			Name:    "instance_5",
			Variant: "mysql",
			Host:    "10.210.32.156",
			Port:    3306,
		}},
		fail: realErr,
	}
	app := &dbAppImpl{
		AppImpl: base.AppImpl[*entity.Db, repository.Db]{Repo: &factoryCtxDbRepo{db: &entity.Db{
			Code:            dbCode,
			Name:            "system",
			InstanceCode:    instCode,
			AuthCertCode:    authCertCode,
			GetDatabaseMode: entity.DbGetDatabaseModeAuto,
		}}},
		dbInstanceApp:       probe,
		accessApp:           &factoryCtxAccess{},
		resourceAuthCertApp: &factoryCtxAuthCert{},
		tagApp:              &factoryCtxTagReader{},
	}

	// 首轮：池已注册但建连失败（模拟库不可达），缓存为空
	firstCtx, cancelFirst := context.WithCancel(context.WithValue(context.Background(), factoryCtxKey{}, "first"))
	if _, err := app.GetDbConn(firstCtx, dbCode, "dev_jrzt_bldb"); !errors.Is(err, realErr) {
		t.Fatalf("首轮应返回真实建连错误，实际: %v", err)
	}
	// 首轮请求结束，请求 ctx 被取消
	cancelFirst()

	// 重试：新请求 ctx 有效，旧工厂里的闭包必须吃本次取连接方的 ctx，返回真实错误而不是 context canceled
	retryCtx := context.WithValue(context.Background(), factoryCtxKey{}, "retry")
	_, err := app.GetDbConn(retryCtx, dbCode, "dev_jrzt_bldb")
	if errors.Is(err, context.Canceled) {
		t.Fatalf("重试吃到了首轮已取消的 ctx，报 context canceled 而非真实建连错误: %v", err)
	}
	if !errors.Is(err, realErr) {
		t.Fatalf("重试应返回真实建连错误，实际: %v", err)
	}

	probe.mu.Lock()
	seen := append([]any(nil), probe.seen...)
	probe.mu.Unlock()
	if len(seen) != 2 || seen[0] != "first" || seen[1] != "retry" {
		t.Fatalf("ToDbInfo 应依次收到本次取连接方的 ctx，实际: %v", seen)
	}
}
