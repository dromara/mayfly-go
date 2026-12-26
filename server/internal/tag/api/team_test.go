package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sys_application "mayfly-go/internal/sys/application"
	sys_entity "mayfly-go/internal/sys/domain/entity"
	"mayfly-go/internal/tag/application"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/validatorx"

	"github.com/gin-gonic/gin"
)

func newTeamTestCtx(pathParams map[string]string) *req.Ctx {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodDelete, "/api/teams", nil)
	c.Request.Header.Set("Accept-Language", "zh-cn")
	for k, v := range pathParams {
		c.Params = append(c.Params, gin.Param{Key: k, Value: v})
	}
	return req.NewCtxWithGin(c)
}

func teamPanicErr(fn func()) (thrown error) {
	defer func() {
		if r := recover(); r != nil {
			if err, ok := r.(error); ok {
				thrown = err
			} else {
				thrown = errorx.NewBiz("non-error panic")
			}
		}
	}()
	fn()
	return nil
}

type captureTeamBatchApp struct {
	application.Team
	got []uint64
}

func (a *captureTeamBatchApp) BatchDelete(_ context.Context, ids []uint64) error {
	a.got = ids
	return nil
}

func TestDelTeamParsesDedupedIdsInOrder(t *testing.T) {
	app := &captureTeamBatchApp{}
	handler := &Team{teamApp: app}
	rc := newTeamTestCtx(map[string]string{"id": "2, 1,2"})
	if err := teamPanicErr(func() { handler.DelTeam(rc) }); err != nil {
		t.Fatalf("valid batch delete rejected: %v", err)
	}
	want := []uint64{2, 1}
	if len(app.got) != len(want) || app.got[0] != want[0] || app.got[1] != want[1] {
		t.Fatalf("BatchDelete ids = %v, want %v", app.got, want)
	}
}

func TestTeamRejectsInvalidPathIds(t *testing.T) {
	t.Run("batch id", func(t *testing.T) {
		handler := &Team{}
		rc := newTeamTestCtx(map[string]string{"id": "1,abc"})
		thrown := teamPanicErr(func() { handler.DelTeam(rc) })
		bizErr, ok := thrown.(*errorx.BizError)
		if !ok {
			t.Fatalf("want *errorx.BizError, got %T: %v", thrown, thrown)
		}
		if !strings.Contains(bizErr.Error(), "团队") {
			t.Fatalf("unexpected message: %s", bizErr.Error())
		}
	})
	t.Run("account id", func(t *testing.T) {
		handler := &Team{}
		rc := newTeamTestCtx(map[string]string{"id": "1", "accountId": "abc"})
		thrown := teamPanicErr(func() { handler.DelTeamMember(rc) })
		bizErr, ok := thrown.(*errorx.BizError)
		if !ok {
			t.Fatalf("want *errorx.BizError, got %T: %v", thrown, thrown)
		}
		if !strings.Contains(bizErr.Error(), "账号") {
			t.Fatalf("unexpected message: %s", bizErr.Error())
		}
	})
}

func newTeamPostCtx(body string, pathParams map[string]string) *req.Ctx {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/api/teams/5/members", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("Accept-Language", "zh-cn")
	for k, v := range pathParams {
		c.Params = append(c.Params, gin.Param{Key: k, Value: v})
	}
	return req.NewCtxWithGin(c)
}

type teamSaveStub struct {
	application.Team
	exists      bool
	existsCalls int
	saved       []*entity.TeamMember
	saveCalls   int
}

func (s *teamSaveStub) Exists(_ context.Context, _ any) (bool, error) {
	s.existsCalls++
	return s.exists, nil
}

func (s *teamSaveStub) BatchSaveMembers(_ context.Context, members []*entity.TeamMember) error {
	s.saveCalls++
	s.saved = members
	return nil
}

type accountListStub struct {
	sys_application.Account
	accounts []*sys_entity.Account
	calls    int
	cols     []string
}

func (s *accountListStub) ListByCond(ctx context.Context, _ any, cols ...string) ([]*sys_entity.Account, error) {
	s.calls++
	s.cols = cols
	return s.accounts, nil
}

// 保存成员：路径 id 为准，一次批量查询解析 username，按去重保序的账号 id 落库
func TestSaveTeamMemberResolvesAccountsInOrder(t *testing.T) {
	validatorx.Init()
	teamApp := &teamSaveStub{exists: true}
	// 查询返回顺序与请求相反，验证成员顺序按请求的去重保序而非查询序
	accountApp := &accountListStub{accounts: []*sys_entity.Account{{Id: 1, Username: "alice"}, {Id: 2, Username: "bob"}}}
	handler := &Team{teamApp: teamApp, accountApp: accountApp}
	rc := newTeamPostCtx(`{"teamId":5,"accountIds":[2,1,2]}`, map[string]string{"id": "5"})
	if err := teamPanicErr(func() { handler.SaveTeamMember(rc) }); err != nil {
		t.Fatalf("save team member rejected: %v", err)
	}
	if accountApp.calls != 1 {
		t.Fatalf("account query calls = %d, want 1", accountApp.calls)
	}
	if len(accountApp.cols) != 2 || accountApp.cols[0] != "id" || accountApp.cols[1] != "username" {
		t.Fatalf("account query cols = %v, want [id username]", accountApp.cols)
	}
	if teamApp.saveCalls != 1 || len(teamApp.saved) != 2 {
		t.Fatalf("saved members = %+v (calls=%d), want 2", teamApp.saved, teamApp.saveCalls)
	}
	if teamApp.saved[0].TeamId != 5 || teamApp.saved[0].AccountId != 2 || teamApp.saved[0].Username != "bob" {
		t.Fatalf("first member = %+v, want team 5 account 2 bob", teamApp.saved[0])
	}
	if teamApp.saved[1].AccountId != 1 || teamApp.saved[1].Username != "alice" {
		t.Fatalf("second member = %+v, want account 1 alice", teamApp.saved[1])
	}
}

func TestSaveTeamMemberAcceptsEmptyAccountIds(t *testing.T) {
	validatorx.Init()
	teamApp := &teamSaveStub{exists: true}
	accountApp := &accountListStub{}
	handler := &Team{teamApp: teamApp, accountApp: accountApp}
	rc := newTeamPostCtx(`{"teamId":5,"accountIds":[]}`, map[string]string{"id": "5"})
	if err := teamPanicErr(func() { handler.SaveTeamMember(rc) }); err != nil {
		t.Fatalf("save empty members rejected: %v", err)
	}
	if accountApp.calls != 0 {
		t.Fatalf("empty account ids must skip account query, calls = %d", accountApp.calls)
	}
	if teamApp.saveCalls != 1 || len(teamApp.saved) != 0 {
		t.Fatalf("saved members = %+v (calls=%d), want empty batch", teamApp.saved, teamApp.saveCalls)
	}
}

func TestSaveTeamMemberRejectsInvalidInput(t *testing.T) {
	validatorx.Init()
	cases := []struct {
		name      string
		id        string
		body      string
		exists    bool
		accounts  []*sys_entity.Account
		wantMsg   string
		wantQuery int
		wantSaves int
	}{
		{"invalid path id", "abc", `{"teamId":5,"accountIds":[1]}`, true, nil, "团队", 0, 0},
		{"body team id mismatch", "5", `{"teamId":6,"accountIds":[1]}`, true, nil, "团队", 0, 0},
		{"team not exists", "5", `{"teamId":5,"accountIds":[1]}`, false, nil, "团队", 0, 0},
		{"zero account id", "5", `{"teamId":5,"accountIds":[0]}`, true, nil, "账号", 0, 0},
		{"missing account", "5", `{"teamId":5,"accountIds":[1,9]}`, true, []*sys_entity.Account{{Id: 1, Username: "alice"}}, "账号", 1, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			teamApp := &teamSaveStub{exists: c.exists}
			accountApp := &accountListStub{accounts: c.accounts}
			handler := &Team{teamApp: teamApp, accountApp: accountApp}
			rc := newTeamPostCtx(c.body, map[string]string{"id": c.id})
			thrown := teamPanicErr(func() { handler.SaveTeamMember(rc) })
			bizErr, ok := thrown.(*errorx.BizError)
			if !ok {
				t.Fatalf("want *errorx.BizError, got %T: %v", thrown, thrown)
			}
			if !strings.Contains(bizErr.Error(), c.wantMsg) {
				t.Fatalf("message = %q, want contains %q", bizErr.Error(), c.wantMsg)
			}
			if accountApp.calls != c.wantQuery {
				t.Fatalf("account query calls = %d, want %d", accountApp.calls, c.wantQuery)
			}
			if teamApp.saveCalls != c.wantSaves {
				t.Fatalf("save calls = %d, want %d", teamApp.saveCalls, c.wantSaves)
			}
		})
	}
}
