package application

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	"mayfly-go/internal/flow/domain/entity"
	"mayfly-go/internal/flow/domain/repository"
	msgapp "mayfly-go/internal/msg/application"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/gormx"
	"mayfly-go/pkg/model"
)

// 本文件钉住流程定义删除的级联口径：删定义必须同时摘掉资源分组绑定与待办通知模板绑定。
//
// 此前删除只软删定义行，两类绑定留下悬空——资源分组绑定悬空会让 GetProcdefByCodePath 拿
// 悬空 id 取定义行报 record not found，fail-closed 把该标签路径下所有 SQL/Redis/机器执行
// 整体拒掉（线上就是「查数据报找不到」）；模板绑定悬空则在定义 id 复用后让新定义串到旧模板。
// 这类缺口不会报错、只会静默悬空，靠数据断言钉住：清理一旦被删掉或改成吞错，本文件必须红。

// deleteProcdefRepoStub 只实现删除路径触达的两个仓储方法；其余方法一旦被调到就 panic——
// 那说明删除路径走偏了（比如开始读策略历史表），比返回零值静默通过更有信号
type deleteProcdefRepoStub struct {
	repository.Procdef

	def     *entity.Procdef
	deleted []uint64
}

func (s *deleteProcdefRepoStub) GetById(context.Context, uint64, ...string) (*entity.Procdef, error) {
	return s.def, nil
}

func (s *deleteProcdefRepoStub) DeleteById(_ context.Context, id ...uint64) error {
	s.deleted = append(s.deleted, id...)
	return nil
}

// deleteProcdefPolicyHisStub 删除留痕的替身：留痕与级联清理是两件事，这里只记次数
type deleteProcdefPolicyHisStub struct {
	repository.ProcdefPolicyHis

	inserted int
}

func (s *deleteProcdefPolicyHisStub) Insert(_ context.Context, _ *entity.ProcdefPolicyHis) error {
	s.inserted++
	return nil
}

// deleteProcdefProcinstStub 在途实例判定：本组用例都按「没有在途实例」放行删除
type deleteProcdefProcinstStub struct {
	Procinst
}

func (s *deleteProcdefProcinstStub) Exists(context.Context, any) (bool, error) {
	return false, nil
}

// deleteProcdefRelateStub 记录资源分组绑定清理的入参：断言「清的是流程定义类型、且是被删的那条」
type deleteProcdefRelateStub struct {
	tagapp.TagTreeRelate

	err        error
	calls      int
	relateType tagentity.TagRelateType
	relateId   uint64
}

func (s *deleteProcdefRelateStub) DeleteByCond(_ context.Context, cond any) error {
	s.calls++
	if c, ok := cond.(*tagentity.TagTreeRelate); ok {
		s.relateType = c.RelateType
		s.relateId = c.RelateId
	}
	return s.err
}

// deleteProcdefMsgTmplStub 记录待办通知模板绑定清理的入参
type deleteProcdefMsgTmplStub struct {
	msgapp.MsgTmplBiz

	err     error
	calls   int
	bizType string
	bizId   uint64
}

func (s *deleteProcdefMsgTmplStub) DeleteByBiz(_ context.Context, bizType string, bizId uint64) error {
	s.calls++
	s.bizType = bizType
	s.bizId = bizId
	return s.err
}

// deleteProcdefHarness 装配一条删除链：定义行、留痕、在途判定、两类绑定清理
type deleteProcdefHarness struct {
	app   *procdefAppImpl
	repo  *deleteProcdefRepoStub
	his   *deleteProcdefPolicyHisStub
	rel   *deleteProcdefRelateStub
	tmpl  *deleteProcdefMsgTmplStub
	defId uint64
}

func newDeleteProcdefHarness(defId uint64) *deleteProcdefHarness {
	repo := &deleteProcdefRepoStub{def: &entity.Procdef{}}
	repo.def.Id = defId
	repo.def.Name = "e2e-procdef"
	his := &deleteProcdefPolicyHisStub{}
	rel := &deleteProcdefRelateStub{}
	tmpl := &deleteProcdefMsgTmplStub{}

	app := &procdefAppImpl{
		procinstApp:      &deleteProcdefProcinstStub{},
		policyHisRepo:    his,
		msgTmplBizApp:    tmpl,
		tagTreeRelateApp: rel,
	}
	app.Repo = repo
	return &deleteProcdefHarness{app: app, repo: repo, his: his, rel: rel, tmpl: tmpl, defId: defId}
}

// deleteCtx 绑定登录账号与空事务对象：Tx 见 ctx 已在事务中就直接依次执行各段，
// 不需要真实数据库也能走完删除链（与 machine_delete_test 同法）
func deleteCtx() context.Context {
	ctx := contextx.WithLoginAccount(context.Background(), &model.LoginAccount{Id: 7, Username: "member"})
	return gormx.WithTx(ctx, new(gorm.DB))
}

// TestDeleteProcdefCascadesBindings 删除定义必须同时摘掉两类绑定，且入参精确到「谁的绑定」
func TestDeleteProcdefCascadesBindings(t *testing.T) {
	h := newDeleteProcdefHarness(42)

	if err := h.app.DeleteProcdef(deleteCtx(), h.defId); err != nil {
		t.Fatalf("删除流程定义应成功，实际=%v", err)
	}

	if len(h.repo.deleted) != 1 || h.repo.deleted[0] != h.defId {
		t.Fatalf("定义行应被删除一次，实际=%v", h.repo.deleted)
	}
	if h.his.inserted != 1 {
		t.Fatalf("删除必须留策略变更痕迹，实际=%d", h.his.inserted)
	}
	if h.rel.calls != 1 || h.rel.relateType != tagentity.TagRelateTypeFlowDef || h.rel.relateId != h.defId {
		t.Fatalf("资源分组绑定清理不正确: calls=%d type=%d id=%d", h.rel.calls, h.rel.relateType, h.rel.relateId)
	}
	if h.tmpl.calls != 1 || h.tmpl.bizType != FlowTaskNotifyBizKey || h.tmpl.bizId != h.defId {
		t.Fatalf("待办通知模板绑定清理不正确: calls=%d bizType=%q id=%d", h.tmpl.calls, h.tmpl.bizType, h.tmpl.bizId)
	}
}

// TestDeleteProcdefFailsWhenCascadeFails 级联清理失败时删除必须整体失败：
// 「定义删了但绑定还挂着」正是悬空事故的成因，绝不能被当成删除成功
func TestDeleteProcdefFailsWhenCascadeFails(t *testing.T) {
	cascadeErr := errors.New("relate delete failed")
	h := newDeleteProcdefHarness(42)
	h.rel.err = cascadeErr

	err := h.app.DeleteProcdef(deleteCtx(), h.defId)
	if !errors.Is(err, cascadeErr) {
		t.Fatalf("级联清理失败必须上抛为删除失败，实际=%v", err)
	}
}
