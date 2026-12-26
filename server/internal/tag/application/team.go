package application

import (
	"context"
	"mayfly-go/internal/tag/application/dto"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/internal/tag/domain/repository"
	"mayfly-go/internal/tag/imsg"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"strings"
	"time"
)

type Team interface {
	base.App[*entity.Team]

	// 分页获取项目团队信息列表
	GetPageList(ctx context.Context, condition *entity.TeamQuery, orderBy ...string) (*model.PageResult[*entity.Team], error)

	// SaveTeam 保存团队信息
	SaveTeam(ctx context.Context, team *dto.SaveTeam) error

	Delete(ctx context.Context, id uint64) error

	//--------------- 团队成员相关接口 ---------------

	GetMemberPage(ctx context.Context, condition *entity.TeamMember, pageParam model.PageParam) (*model.PageResult[*entity.TeamMemberPO], error)

	SaveMember(ctx context.Context, tagTeamMember *entity.TeamMember) error

	// BatchSaveMembers 批量保存团队成员：同一事务内跳过已存在成员，提交后统一失效新增成员的账号标签缓存
	BatchSaveMembers(ctx context.Context, members []*entity.TeamMember) error

	DeleteMember(ctx context.Context, teamId, accountId uint64) error

	// BatchDelete 批量删除团队：同一事务内逐个删除，提交后统一失效受影响成员的账号标签缓存
	BatchDelete(ctx context.Context, ids []uint64) error

	IsExistMember(ctx context.Context, teamId, accounId uint64) (bool, error)

	// GetTeamIdsByAccountId 账号当前有效的团队 id（授权主体解析入口）。
	// 只返回仍在有效期内的团队：过期团队不再授予任何资源，不能作为策略主体继续生效。
	GetTeamIdsByAccountId(ctx context.Context, accountId uint64) ([]uint64, error)
}

type teamAppImpl struct {
	base.AppImpl[*entity.Team, repository.Team]

	teamMemberRepo   repository.TeamMember `inject:"T"`
	tagTreeRelateApp TagTreeRelate         `inject:"T"`
}

var _ Team = (*teamAppImpl)(nil)

func (p *teamAppImpl) GetPageList(ctx context.Context, condition *entity.TeamQuery, orderBy ...string) (*model.PageResult[*entity.Team], error) {
	return p.GetRepo().GetPageList(ctx, condition, orderBy...)
}

// toTeamValidity 将请求侧的可选有效期转换为落库值：缺省或空串（JsonTime 零值）
// 保持 NULL，既不访问 nil 指针，也不把零值时间写成 0001-01-01 这种脏有效期
func toTeamValidity(jt *model.JsonTime) *time.Time {
	if jt == nil || jt.IsZero() {
		return nil
	}
	t := jt.Time
	return &t
}

func (p *teamAppImpl) SaveTeam(ctx context.Context, saveParam *dto.SaveTeam) error {
	name := strings.TrimSpace(saveParam.Name)
	if name == "" {
		return errorx.NewBizI(ctx, imsg.ErrTagNameEmpty)
	}
	validityStart := toTeamValidity(saveParam.ValidityStartDate)
	validityEnd := toTeamValidity(saveParam.ValidityEndDate)
	if validityStart != nil && validityEnd != nil && !validityStart.Before(*validityEnd) {
		return errorx.NewBizI(ctx, imsg.ErrTeamValidityInvalid)
	}
	team := &entity.Team{
		Name:              name,
		ValidityStartDate: validityStart,
		ValidityEndDate:   validityEnd,
		Remark:            saveParam.Remark,
	}
	team.Id = saveParam.Id

	return p.Tx(ctx, func(ctx context.Context) error {
		if team.Id == 0 {
			loginAccount := contextx.GetLoginAccount(ctx)
			if loginAccount == nil {
				return errorx.NewBizI(ctx, imsg.ErrLoginAccountNotFound)
			}
			// 存在性判断走带 ctx 的 Exists：复用本事务连接，能看见本事务尚未提交的写入
			exists, err := p.Exists(ctx, &entity.Team{Name: team.Name})
			if err != nil {
				return err
			}
			if exists {
				return errorx.NewBizI(ctx, imsg.ErrNameExist)
			}

			if err := p.Insert(ctx, team); err != nil {
				return err
			}

			logx.InfoContext(ctx, "Add [%s] to the [%s] team by default", loginAccount.Username, team.Name)

			teamMem := &entity.TeamMember{}
			teamMem.AccountId = loginAccount.Id
			teamMem.Username = loginAccount.Username
			teamMem.TeamId = team.Id
			if err := p.SaveMember(ctx, teamMem); err != nil {
				return err
			}
		} else {
			// 更新前确认团队存在：否则补丁更新 0 行后仍会写入悬空的标签关联/成员缓存失效
			exists, err := p.Exists(ctx, &entity.Team{Id: team.Id})
			if err != nil {
				return err
			}
			if !exists {
				return errorx.NewBizI(ctx, imsg.ErrTeamNotFound)
			}
			// 名称不可修改；显式补丁写入 remark 与有效期（含零值/nil），支持清空备注、移除有效期（落 NULL）
			if err := p.UpdateColsByCond(ctx,
				base.NewPatch().
					Set("remark", team.Remark).
					Set("validity_start_date", team.ValidityStartDate).
					Set("validity_end_date", team.ValidityEndDate),
				model.NewCond().Eq(model.IdColumn, team.Id)); err != nil {
				return err
			}
		}

		// 保存团队关联的标签信息
		if err := p.tagTreeRelateApp.RelateTag(ctx, entity.TagRelateTypeTeam, team.Id, saveParam.CodePaths...); err != nil {
			return err
		}

		// 团队关联账号的标签路径缓存提交后失效：事务内读不到本事务新成员，且提交前清缓存会在回滚时留下脏读窗口。
		// 清理失败只记日志不返回错误：团队已提交成功，缓存陈旧可由下次加载或 TTL 自然纠正，
		// 返回失败反而会让用户以为没保存而重复提交
		return base.AfterCommit(ctx, func(runCtx context.Context) error {
			teamMembers, err := p.teamMemberRepo.SelectByCond(runCtx, &entity.TeamMember{TeamId: team.Id})
			if err != nil {
				logx.ErrorfContext(runCtx, "failed to list team members for tag cache invalidation, team %d: %v", team.Id, err)
				return nil
			}
			for _, tm := range teamMembers {
				delAccountTagPaths(tm.AccountId)
			}
			return nil
		})
	})
}

func (p *teamAppImpl) Delete(ctx context.Context, id uint64) error {
	if id == 0 {
		return errorx.NewBizI(ctx, imsg.ErrTeamNotFound)
	}
	return p.Tx(ctx, func(ctx context.Context) error {
		exists, err := p.Exists(ctx, &entity.Team{Id: id})
		if err != nil {
			return err
		}
		if !exists {
			return errorx.NewBizI(ctx, imsg.ErrTeamNotFound)
		}
		// 先取成员列表用于提交后失效账号标签缓存（成员随团队删除，不失效会让成员继续用旧权限直到缓存过期）
		members, err := p.teamMemberRepo.SelectByCond(ctx, &entity.TeamMember{TeamId: id})
		if err != nil {
			return err
		}
		if err := p.DeleteById(ctx, id); err != nil {
			return err
		}
		return base.AfterCommit(ctx, func(context.Context) error {
			for _, tm := range members {
				delAccountTagPaths(tm.AccountId)
			}
			return nil
		})
	}, func(ctx context.Context) error {
		return p.teamMemberRepo.DeleteByCond(ctx, &entity.TeamMember{TeamId: id})
	}, func(ctx context.Context) error {
		return p.tagTreeRelateApp.DeleteByCond(ctx, &entity.TagTreeRelate{RelateType: entity.TagRelateTypeTeam, RelateId: id})
	})
}

// --------------- 团队成员相关接口 ---------------

func (p *teamAppImpl) GetMemberPage(ctx context.Context, condition *entity.TeamMember, pageParam model.PageParam) (*model.PageResult[*entity.TeamMemberPO], error) {
	return p.teamMemberRepo.GetPageList(ctx, condition, pageParam)
}

// ensureTeamExists 校验团队 id 非零且团队存在，避免写入悬空成员行/无效关联
func (p *teamAppImpl) ensureTeamExists(ctx context.Context, teamId uint64) error {
	if teamId == 0 {
		return errorx.NewBizI(ctx, imsg.ErrTeamNotFound)
	}
	exists, err := p.Exists(ctx, &entity.Team{Id: teamId})
	if err != nil {
		return err
	}
	if !exists {
		return errorx.NewBizI(ctx, imsg.ErrTeamNotFound)
	}
	return nil
}

// 保存团队成员信息
func (p *teamAppImpl) SaveMember(ctx context.Context, teamMember *entity.TeamMember) error {
	if teamMember == nil || teamMember.AccountId == 0 {
		return errorx.NewBizI(ctx, imsg.ErrAccountNotExist)
	}
	if err := p.ensureTeamExists(ctx, teamMember.TeamId); err != nil {
		return err
	}
	teamMember.Id = 0
	exist, err := p.teamMemberRepo.IsExist(ctx, teamMember.TeamId, teamMember.AccountId)
	if err != nil {
		return err
	}
	if exist {
		return errorx.NewBizI(ctx, imsg.ErrMemeberExist)
	}
	if err := p.teamMemberRepo.Insert(ctx, teamMember); err != nil {
		return err
	}
	// 新成员已提交后失效其账号标签缓存：否则账号登录后才被拉进团队时，旧缓存（无/不同标签）会继续生效
	return base.AfterCommit(ctx, func(context.Context) error {
		delAccountTagPaths(teamMember.AccountId)
		return nil
	})
}

// BatchSaveMembers 批量保存团队成员：单事务内逐个跳过已存在成员后插入，提交后一次失效新增成员的账号标签缓存
func (p *teamAppImpl) BatchSaveMembers(ctx context.Context, members []*entity.TeamMember) error {
	if len(members) == 0 {
		return nil
	}
	return p.Tx(ctx, func(ctx context.Context) error {
		// 先整体校验归属（一次批次只查一次团队存在性），再逐个跳过已存在成员后插入
		teamId := uint64(0)
		for _, member := range members {
			if member == nil {
				continue
			}
			if teamId == 0 {
				teamId = member.TeamId
			}
			if member.TeamId != teamId {
				return errorx.NewBizI(ctx, imsg.ErrTeamNotFound)
			}
			if member.AccountId == 0 {
				return errorx.NewBizI(ctx, imsg.ErrAccountNotExist)
			}
		}
		if err := p.ensureTeamExists(ctx, teamId); err != nil {
			return err
		}
		inserted := make([]*entity.TeamMember, 0, len(members))
		for _, member := range members {
			if member == nil {
				continue
			}
			exist, err := p.teamMemberRepo.IsExist(ctx, member.TeamId, member.AccountId)
			if err != nil {
				return err
			}
			if exist {
				continue
			}
			member.Id = 0
			if err := p.teamMemberRepo.Insert(ctx, member); err != nil {
				return err
			}
			inserted = append(inserted, member)
		}
		if len(inserted) == 0 {
			return nil
		}
		return base.AfterCommit(ctx, func(context.Context) error {
			for _, member := range inserted {
				delAccountTagPaths(member.AccountId)
			}
			return nil
		})
	})
}

// 删除团队成员信息
func (p *teamAppImpl) DeleteMember(ctx context.Context, teamId, accountId uint64) error {
	if teamId == 0 {
		return errorx.NewBizI(ctx, imsg.ErrTeamNotFound)
	}
	if accountId == 0 {
		return errorx.NewBizI(ctx, imsg.ErrAccountNotExist)
	}
	if err := p.teamMemberRepo.DeleteByCond(ctx, &entity.TeamMember{TeamId: teamId, AccountId: accountId}); err != nil {
		return err
	}
	// 被移除成员的标签缓存提交后失效，确保失去团队授权立即生效而不再等 2 分钟 TTL
	return base.AfterCommit(ctx, func(context.Context) error {
		delAccountTagPaths(accountId)
		return nil
	})
}

// BatchDelete 批量删除团队：外层单事务内复用 Delete 的成员/关联清理，提交后统一失效受影响成员的标签缓存
func (p *teamAppImpl) BatchDelete(ctx context.Context, ids []uint64) error {
	if len(ids) == 0 {
		return nil
	}
	return p.Tx(ctx, func(ctx context.Context) error {
		for _, id := range ids {
			if err := p.Delete(ctx, id); err != nil {
				return err
			}
		}
		return nil
	})
}

func (p *teamAppImpl) IsExistMember(ctx context.Context, teamId, accounId uint64) (bool, error) {
	return p.teamMemberRepo.IsExist(ctx, teamId, accounId)
}

func (p *teamAppImpl) GetTeamIdsByAccountId(ctx context.Context, accountId uint64) ([]uint64, error) {
	if accountId == 0 {
		return nil, nil
	}
	return p.GetRepo().SelectTeamIdsByAccountId(ctx, accountId)
}
