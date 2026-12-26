package api

import (
	"context"
	"fmt"
	"mayfly-go/internal/tag/api/form"
	"mayfly-go/internal/tag/api/vo"
	"mayfly-go/internal/tag/application"
	"mayfly-go/internal/tag/application/dto"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/internal/tag/imsg"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/collx"
	"strings"

	"github.com/spf13/cast"
)

type TagTree struct {
	tagTreeApp application.TagTree `inject:"T"`
}

func (t *TagTree) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		// 获取标签树列表
		req.NewGet("", t.GetTagTree),

		// 根据条件获取标签
		req.NewGet("query", t.ListByQuery),

		req.NewPost("", t.SaveTagTree).Log(req.NewLogSaveI(imsg.LogTagSave)).RequiredPermissionCode("tag:save"),

		req.NewDelete(":id", t.DelTagTree).Log(req.NewLogSaveI(imsg.LogTagDelete)).RequiredPermissionCode("tag:del"),
	}

	return req.NewConfs("/tag-trees", reqs[:]...)
}

func (p *TagTree) GetTagTree(rc *req.Ctx) {
	tagTypesStr := rc.Query("type")

	var typePaths []entity.TypePath
	if tagTypes := splitQueryList(tagTypesStr); len(tagTypes) > 0 {
		typePaths = collx.ArrayMap(tagTypes, func(val string) entity.TypePath {
			return entity.TypePath(val)
		})
	}

	accountTags := p.tagTreeApp.GetAccountTags(rc.MetaCtx, rc.GetLoginAccount().Id, &entity.TagTreeQuery{TypePaths: typePaths})
	if len(accountTags) == 0 {
		rc.ResData = []any{}
		return
	}

	allTags, err := p.completeTags(rc.MetaCtx, accountTags)
	biz.ErrIsNil(err)
	tagTrees := make(vo.TagTreeVOS, 0)
	for _, tag := range allTags {
		tagTrees = append(tagTrees, tag)
	}

	rc.ResData = tagTrees.ToTrees()
}

// completeTags 补全标签信息，使其能构造为树结构
func (p *TagTree) completeTags(ctx context.Context, resourceTags []*dto.SimpleTagTree) ([]*dto.SimpleTagTree, error) {
	codePath2Tag := collx.ArrayToMap(resourceTags, func(tag *dto.SimpleTagTree) string {
		return tag.CodePath
	})

	// 如tagPath = tag1/tag2/tag3/ 需要转为该路径所关联的所有标签路径即 tag1/  tag1/tag2/  tag1/tag2/tag3/三个相关联标签，才可以构造成一棵树
	allTagPaths := make([]string, 0)
	for _, tagPath := range collx.MapKeys(codePath2Tag) {
		allTagPaths = append(allTagPaths, entity.CodePath(tagPath).GetAllPath()...)
	}
	allTagPaths = collx.ArrayDeduplicate(allTagPaths)

	notExistCodePaths := make([]string, 0)
	for _, tagPath := range allTagPaths {
		if _, ok := codePath2Tag[tagPath]; !ok {
			notExistCodePaths = append(notExistCodePaths, tagPath)
		}
	}
	// 未存在需要补全的标签信息，则返回
	if len(notExistCodePaths) == 0 {
		return resourceTags, nil
	}

	var tags []*dto.SimpleTagTree
	if err := p.tagTreeApp.ListByQuery(ctx, &entity.TagTreeQuery{CodePaths: notExistCodePaths}, &tags); err != nil {
		return nil, err
	}
	// 完善需要补充的标签信息
	return append(resourceTags, tags...), nil
}

func (p *TagTree) ListByQuery(rc *req.Ctx) {
	cond := new(entity.TagTreeQuery)

	cond.Id = cast.ToUint64(rc.Query("id"))

	cond.CodePaths = splitQueryList(rc.Query("tagPaths"))
	if tagType := rc.QueryInt("type"); tagType > 0 {
		cond.Types = collx.AsArray(entity.TagType(tagType))
	}
	cond.Codes = splitQueryList(rc.Query("codes"))

	tagTrees, err := p.tagTreeApp.ListVisibleByQuery(rc.MetaCtx, cond)
	biz.ErrIsNil(err)
	rc.ResData = tagTrees
}

func (p *TagTree) SaveTagTree(rc *req.Ctx) {
	tagForm := rc.BindJson[form.TagTree]()
	tagTree := &entity.TagTree{Name: tagForm.Name, Remark: tagForm.Remark}
	tagTree.Id = tagForm.Id

	rc.ReqParam = fmt.Sprintf("tagTreeId: %d, tagName: %s", tagTree.Id, tagTree.Name)

	biz.ErrIsNil(p.tagTreeApp.SaveTag(rc.MetaCtx, tagForm.ParentCodePath, tagTree))
}

func (p *TagTree) DelTagTree(rc *req.Ctx) {
	biz.ErrIsNil(p.tagTreeApp.Delete(rc.MetaCtx, cast.ToUint64(rc.PathParam("id"))))
}

// splitQueryList 解析逗号分隔的查询参数：逐项去空白并跳过空项，避免逗号尾随/重复产生空条件
func splitQueryList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
