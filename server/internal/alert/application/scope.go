package application

import (
	"context"
	"encoding/json"
	"mayfly-go/internal/alert/domain/entity"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/utils/collx"
	"strings"
)

// expandResourceScope 将规则的关联范围展开为具体资源 code 列表。
//
// 告警规则与静默规则共用同一套范围语义，避免两处实现随时间漂移：
//   - AlertScopeResource: ScopeValue 为单个资源 code
//   - AlertScopeTagPath:  通过 ruleId 从标签关联表获取标签路径，再展开为资源 code
//   - AlertScopeAll:      不展开，返回 nil（由调用方解释为"该资源类型下全部资源"）
func expandResourceScope(ctx context.Context, tagTreeRelateApp tagapp.TagTreeRelate, tagTreeApp tagapp.TagTreeReader, resourceType int8, ruleId uint64, scopeType entity.AlertScopeType, scopeValue string) []string {
	switch scopeType {
	case entity.AlertScopeResource:
		code := strings.TrimSpace(scopeValue)
		if code == "" {
			logx.Warnf("[alert] empty resource scope value")
			return nil
		}
		return []string{code}
	case entity.AlertScopeTagPath:
		codes := expandByTagPath(ctx, tagTreeRelateApp, tagTreeApp, resourceType, ruleId, scopeValue)
		if len(codes) == 0 {
			return nil
		}
		return codes
	}
	return nil
}

// expandByTagPath 通过标签关联展开资源标签 code 列表（参照计划任务实现）。
//
// 流程：
//  1. GetTagPathsByRelate: 获取规则关联的标签路径（ruleId > 0 时使用）
//  2. 或从 scopeValue 解析标签路径（ruleId = 0 时使用，用于静默规则）
//  3. ListByQuery: 查找这些标签路径下的所有资源标签
//  4. 返回资源标签的 code 列表（即资源 code）
func expandByTagPath(ctx context.Context, tagTreeRelateApp tagapp.TagTreeRelate, tagTreeApp tagapp.TagTreeReader, resourceType int8, ruleId uint64, scopeValue string) []string {
	// 1. 获取标签路径
	var relateCodePaths []string
	if ruleId > 0 {
		// 告警规则：从标签关联表获取
		var err error
		if relateCodePaths, err = tagTreeRelateApp.GetTagPathsByRelate(ctx, tagentity.TagRelateTypeAlertRule, ruleId); err != nil {
			// 查不到范围时按「不覆盖任何资源」处理并留日志：静默当成空集会让规则看似生效实则不匹配
			logx.Errorf("[alert] failed to get tag paths for rule %d: %v", ruleId, err)
			return nil
		}
	} else {
		// 静默规则：从 scopeValue 解析
		if err := json.Unmarshal([]byte(scopeValue), &relateCodePaths); err != nil {
			logx.Errorf("[alert] parse scope value[%s] error: %s", scopeValue, err.Error())
			return nil
		}
	}
	if len(relateCodePaths) == 0 {
		logx.Warnf("[alert] expandByTagPath: no tag paths found (ruleId=%d, scopeValue=%s)", ruleId, scopeValue)
		return nil
	}
	logx.Debugf("[alert] expandByTagPath: found %d tag paths", len(relateCodePaths))

	// 2. 查找这些标签路径下的所有资源标签
	var resourceTags []tagentity.TagTree
	resourceTagType := tagentity.TagType(resourceType)
	if err := tagTreeApp.ListByQuery(ctx, &tagentity.TagTreeQuery{
		CodePathPrefixes: relateCodePaths,
		Types:            []tagentity.TagType{resourceTagType},
	}, &resourceTags); err != nil {
		logx.Errorf("[alert] expandByTagPath: list resource tags error: %s", err.Error())
		return nil
	}
	if len(resourceTags) == 0 {
		logx.Warnf("[alert] expandByTagPath: no resource tags found under paths %v", relateCodePaths)
		return nil
	}
	logx.Debugf("[alert] expandByTagPath: found %d resource tags", len(resourceTags))

	// 3. 返回资源标签的 code 列表
	codes := collx.ArrayMap(resourceTags, func(tag tagentity.TagTree) string {
		return tag.Code
	})
	logx.Debugf("[alert] expandByTagPath: returning %d resource codes", len(codes))
	return collx.ArrayDeduplicate(codes)
}
