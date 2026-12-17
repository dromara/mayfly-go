package application

import (
	"context"

	"mayfly-go/internal/access/domain/entity"
	"mayfly-go/internal/access/imsg"
	"mayfly-go/pkg/errorx"
)

// 试算入参上限：一次试算是同步的 模式数 × 对象名数 匹配，且 regex 命中会读编译缓存。
// 界面自身按候选清单规模发请求（表清单上限远小于此），超限说明是直连 API 的异常输入，
// 直接报错而不是静默截断——截断会让「命中 N 张表」变成一个偏小的假数字。
const (
	maxProbePatterns = 100
	maxProbeNames    = 2000
)

// MatchProbe 试算对象名模式会命中哪些对象名（配置面预览，不落库、不参与判定）。
func (a *policyAppImpl) MatchProbe(ctx context.Context, kindKey, matcher string, patterns []entity.PatternFields, names []string) (*entity.PatternProbeResult, error) {
	if len(patterns) > maxProbePatterns || len(names) > maxProbeNames {
		return nil, errorx.NewBizI(ctx, imsg.ErrPolicyProbeListTooLarge, "maxPatterns", maxProbePatterns, "maxNames", maxProbeNames, "patterns", len(patterns), "names", len(names))
	}
	kind, ok := entity.GetKind(kindKey)
	if !ok {
		return nil, errorx.NewBizI(ctx, imsg.ErrPolicyKindNotRegistered, "kind", kindKey)
	}
	if matcher != "" && !entity.MatcherRegistered(matcher) {
		return nil, errorx.NewBizI(ctx, imsg.ErrPolicyMatcherNotRegistered, "matcher", matcher)
	}
	return entity.ProbePatterns(kind, matcher, patterns, names), nil
}
