package application

import (
	"context"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/internal/tag/domain/repository"
	"mayfly-go/internal/tag/imsg"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/model"
	"strings"
	"time"
)

type ResourceOpLog interface {
	base.App[*entity.ResourceOpLog]

	// AddResourceOpLog 新增资源操作记录
	AddResourceOpLog(ctx context.Context, codePath string) error
}

// resourceOpLogTagQuery 操作日志所需的最小标签树读能力（ISP）
type resourceOpLogTagQuery interface {
	ListByQuery(ctx context.Context, condition *entity.TagTreeQuery, toEntity any) error
}

type resourceOpLogAppImpl struct {
	base.AppImpl[*entity.ResourceOpLog, repository.ResourceOpLog]

	tagTreeApp resourceOpLogTagQuery `inject:"T"`
}

var _ ResourceOpLog = (*resourceOpLogAppImpl)(nil)

func (rol *resourceOpLogAppImpl) AddResourceOpLog(ctx context.Context, codePath string) error {
	loginAccount := contextx.GetLoginAccount(ctx)
	if loginAccount == nil {
		return errorx.NewBizI(ctx, imsg.ErrLoginAccountNotFound)
	}
	codePath = strings.ToLower(strings.TrimSpace(codePath))
	if codePath == "" {
		return errorx.NewBizI(ctx, imsg.ErrOpLogTagNotFound)
	}

	qc := model.NewCond().Ge("create_time", time.Now().Add(-5*time.Minute)).Eq("creator_id", loginAccount.Id).Eq("code_path", codePath)
	logs, err := rol.GetRepo().SelectByCond(ctx, qc)
	if err != nil {
		return err
	}
	// 指定时间内多次操作则不记录
	if len(logs) > 0 {
		return nil
	}
	var tags []*entity.TagTree
	if err := rol.tagTreeApp.ListByQuery(ctx, &entity.TagTreeQuery{CodePaths: []string{codePath}}, &tags); err != nil {
		return err
	}
	if len(tags) == 0 || tags[0] == nil {
		return errorx.NewBizI(ctx, imsg.ErrOpLogTagNotFound)
	}
	tagTree := tags[0]
	resourceType := tagTree.Type
	resourceCode := tagTree.Code
	// 取首个资源段作为资源类型与编码，保证两者出自同一路径段
	for _, ps := range entity.CodePath(tagTree.CodePath).GetPathSections() {
		if ps.Type == entity.TagTypeTag {
			continue
		}
		resourceType = ps.Type
		resourceCode = ps.Code
		break
	}
	return rol.Save(ctx, &entity.ResourceOpLog{
		ResourceCode: resourceCode,
		ResourceType: int8(resourceType),
		CodePath:     tagTree.CodePath,
	})
}
