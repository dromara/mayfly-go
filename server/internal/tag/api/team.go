package api

import (
	"fmt"
	sys_application "mayfly-go/internal/sys/application"
	sys_entity "mayfly-go/internal/sys/domain/entity"
	"mayfly-go/internal/tag/api/form"
	"mayfly-go/internal/tag/api/vo"
	"mayfly-go/internal/tag/application"
	"mayfly-go/internal/tag/application/dto"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/internal/tag/imsg"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/collx"
)

type Team struct {
	teamApp          application.Team          `inject:"T"`
	tagTreeRelateApp application.TagTreeRelate `inject:"T"`
	accountApp       sys_application.Account   `inject:"T"`
}

func (t *Team) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		// 获取团队列表
		req.NewGet("", t.GetTeams),

		req.NewPost("", t.SaveTeam).Log(req.NewLogSaveI(imsg.LogTeamSave)).RequiredPermissionCode("team:save"),

		req.NewDelete(":id", t.DelTeam).Log(req.NewLogSaveI(imsg.LogTeamDelete)).RequiredPermissionCode("team:del"),

		// 获取团队的成员信息列表
		req.NewGet("/:id/members", t.GetTeamMembers),

		req.NewPost("/:id/members", t.SaveTeamMember).Log(req.NewLogSaveI(imsg.LogTeamAddMember)).RequiredPermissionCode("team:member:save"),

		req.NewDelete("/:id/members/:accountId", t.DelTeamMember).Log(req.NewLogSaveI(imsg.LogTeamRemoveMember)).RequiredPermissionCode("team:member:del"),
	}

	return req.NewConfs("/teams", reqs[:]...)
}

func (p *Team) GetTeams(rc *req.Ctx) {
	queryCond := rc.BindQuery[entity.TeamQuery]()

	res, err := p.teamApp.GetPageList(rc.MetaCtx, queryCond)
	biz.ErrIsNil(err)
	resVo := model.PageResultConv[*entity.Team, *vo.Team](res)
	teams := resVo.List
	biz.ErrIsNil(p.tagTreeRelateApp.FillTagInfo(rc.MetaCtx, entity.TagRelateTypeTeam, collx.ArrayMap(teams, func(mvo *vo.Team) entity.IRelateTag {
		return mvo
	})...))

	rc.ResData = resVo
}

func (p *Team) SaveTeam(rc *req.Ctx) {
	team := rc.BindJson[dto.SaveTeam]()
	rc.ReqParam = team
	biz.ErrIsNil(p.teamApp.SaveTeam(rc.MetaCtx, team))
}

func (p *Team) DelTeam(rc *req.Ctx) {
	rc.ReqParam = rc.PathParam("id")
	biz.ErrIsNil(p.teamApp.BatchDelete(rc.MetaCtx, rc.PathIds("id", imsg.ErrTeamNotFound)))
}

// 获取团队的成员信息
func (p *Team) GetTeamMembers(rc *req.Ctx) {
	condition := &entity.TeamMember{TeamId: rc.PathId("id", imsg.ErrTeamNotFound)}
	condition.Username = rc.Query("username")

	res, err := p.teamApp.GetMemberPage(rc.MetaCtx, condition, rc.GetPageParam())
	biz.ErrIsNil(err)
	rc.ResData = res
}

// 保存团队信息
func (p *Team) SaveTeamMember(rc *req.Ctx) {
	teamMems := rc.BindJson[form.TeamMember]()
	teamId := rc.PathId("id", imsg.ErrTeamNotFound)
	if teamMems.TeamId != teamId {
		panic(errorx.NewBizI(rc.MetaCtx, imsg.ErrTeamNotFound))
	}
	exists, err := p.teamApp.Exists(rc.MetaCtx, &entity.Team{Id: teamId})
	biz.ErrIsNil(err)
	if !exists {
		panic(errorx.NewBizI(rc.MetaCtx, imsg.ErrTeamNotFound))
	}

	ids := make([]uint64, 0, len(teamMems.AccountIds))
	seen := make(map[uint64]struct{}, len(teamMems.AccountIds))
	for _, accountId := range teamMems.AccountIds {
		if accountId == 0 {
			panic(errorx.NewBizI(rc.MetaCtx, imsg.ErrAccountNotExist))
		}
		if _, ok := seen[accountId]; ok {
			continue
		}
		seen[accountId] = struct{}{}
		ids = append(ids, accountId)
	}
	members := make([]*entity.TeamMember, 0, len(ids))
	if len(ids) > 0 {
		// 一次批量查询校验账号存在性并取出 username，避免逐个查库
		accounts, err := p.accountApp.ListByCond(rc.MetaCtx, model.NewCond().In(model.IdColumn, ids), "id", "username")
		biz.ErrIsNil(err)
		accountMap := make(map[uint64]*sys_entity.Account, len(accounts))
		for _, account := range accounts {
			accountMap[account.Id] = account
		}
		for _, accountId := range ids {
			account, ok := accountMap[accountId]
			if !ok {
				panic(errorx.NewBizI(rc.MetaCtx, imsg.ErrAccountNotExist))
			}
			members = append(members, &entity.TeamMember{TeamId: teamId, AccountId: accountId, Username: account.Username})
		}
	}

	biz.ErrIsNil(p.teamApp.BatchSaveMembers(rc.MetaCtx, members))
	rc.ReqParam = teamMems
}

// 删除团队成员
func (p *Team) DelTeamMember(rc *req.Ctx) {
	tid := rc.PathId("id", imsg.ErrTeamNotFound)
	aid := rc.PathId("accountId", imsg.ErrAccountNotExist)
	rc.ReqParam = fmt.Sprintf("teamId: %d, accountId: %d", tid, aid)

	biz.ErrIsNil(p.teamApp.DeleteMember(rc.MetaCtx, tid, aid))
}
