package application

import (
	"context"
	"strconv"

	"mayfly-go/internal/db/domain/entity"
	resourceapp "mayfly-go/internal/resource/application"
	resentity "mayfly-go/internal/resource/domain/entity"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"
)

// AI 资源目录使用的 Extra 键名，与 ai/application/resource 的 ExtraKey* 常量保持一致
const (
	catalogExtraKeyAuthCertCode    = "authCertCode"
	catalogExtraKeyGetDatabaseMode = "getDatabaseMode"
	catalogExtraKeyDatabase        = "database"
)

// catalogTargetPageSize 单个实例下数据库资产拉取分页大小
const catalogTargetPageSize = 500

// 目录展开依赖的全局服务（测试可替换注入）
var (
	catalogTagTreeApp = tagapp.GetTagTreeReader
	getCatalogDbApp   = GetDbApp
)

// ---------- ResourceDescriber ----------

type dbDescriber struct{}

// Describe 数据库实例资源描述（不含敏感值）
func (dbDescriber) Describe(r *resentity.Resource) (string, map[string]any) {
	return r.Name, map[string]any{
		"type":    "db",
		"code":    r.Code,
		"host":    r.Host,
		"port":    r.Port,
		"variant": r.Variant,
		"remark":  r.Remark,
	}
}

// ---------- OperationTargetProvider ----------

type dbTargetProvider struct{}

// ListTargets 把一条数据库实例资源展开为该实例下当前账号可见的数据库资产（t_db）目标。
// 账号权限口径与 /api/dbs 列表一致：按「实例+授权凭证+库」标签树的可达库过滤；
// 无可见库资产的实例不产出目标。
func (dbTargetProvider) ListTargets(ctx context.Context, r *resentity.Resource, accountId uint64) ([]*resourceapp.OperationTarget, error) {
	if r == nil || r.Code == "" || r.Status != resentity.StatusEnable {
		return nil, nil
	}
	tagTreeApp := catalogTagTreeApp()
	if tagTreeApp == nil {
		return nil, nil
	}
	tags := tagTreeApp.GetAccountTags(ctx, accountId, &tagentity.TagTreeQuery{
		TypePaths: collx.AsArray(tagentity.NewTypePaths(
			tagentity.TagTypeDbInstance, tagentity.TagTypeAuthCert, tagentity.TagTypeDb)),
	})
	if len(tags) == 0 {
		return nil, nil
	}
	visibleDbCodes, visibleAssets := visibleDbAssets(tags.GetCodePaths(), r.Code)
	if len(visibleDbCodes) == 0 {
		return nil, nil
	}

	dbApp := getCatalogDbApp()
	if dbApp == nil {
		return nil, nil
	}
	out := make([]*resourceapp.OperationTarget, 0)
	fetched := 0
	for pageNum := 1; ; pageNum++ {
		page, err := dbApp.GetPageList(ctx, &entity.DbQuery{
			PageParam:    model.PageParam{PageNum: pageNum, PageSize: catalogTargetPageSize},
			InstanceCode: r.Code,
			Codes:        visibleDbCodes,
		})
		if err != nil {
			return nil, err
		}
		fetched += len(page.List)
		for _, d := range page.List {
			if d == nil || d.Code == "" || d.Name == nil {
				continue
			}
			// 按 (库code, 凭证名) 精确匹配账号标签路径，防止同实例下其他凭证的同名库被误放行
			if !visibleAssets[dbAssetKey{code: d.Code, authCertCode: d.AuthCertCode}] {
				continue
			}
			database := ""
			if d.Database != nil {
				database = *d.Database
			}
			target := &resourceapp.OperationTarget{
				Id:          r.Code + ":" + d.Code,
				Code:        d.Code,
				Name:        *d.Name,
				Description: d.Code,
				Extra: map[string]string{
					catalogExtraKeyAuthCertCode:    d.AuthCertCode,
					catalogExtraKeyGetDatabaseMode: strconv.Itoa(int(d.GetDatabaseMode)),
					catalogExtraKeyDatabase:        database,
				},
			}
			// 指定库名模式下透出可连接库名，供 LLM 直接填充 dbName 参数
			if d.GetDatabaseMode == entity.DbGetDatabaseModeAssign && database != "" {
				target.Detail = map[string]string{"databases": database}
			}
			out = append(out, target)
		}
		// 只按空页或已取满终止：服务端若压缩单页大小，按 len(list) < pageSize 提前终止会静默丢页
		if len(page.List) == 0 || int64(fetched) >= page.Total {
			break
		}
	}
	return out, nil
}

// dbAssetKey 库资产在标签路径中的唯一标识（库 code + 授权凭证名）
type dbAssetKey struct {
	code         string
	authCertCode string
}

// visibleDbAssets 从账号「实例 → 授权凭证 → 库」标签路径中提取指定实例下可见的
// (库code, 凭证名) 集合，返回去重后的库 code 列表用于查询与精确匹配集合。
// 缺少任一段或实例不匹配的路径一律忽略，避免把其他实例/同实例其他凭证下的同名库误当成可见库。
func visibleDbAssets(codePaths []string, instanceCode string) ([]string, map[dbAssetKey]bool) {
	codes := make([]string, 0)
	seenCodes := make(map[string]bool)
	assets := make(map[dbAssetKey]bool)
	for _, codePath := range codePaths {
		cp := tagentity.CodePath(codePath)
		if cp.GetCode(tagentity.TagTypeDbInstance) != instanceCode {
			continue
		}
		authCertCode := cp.GetCode(tagentity.TagTypeAuthCert)
		dbCode := cp.GetCode(tagentity.TagTypeDb)
		if authCertCode == "" || dbCode == "" {
			continue
		}
		assets[dbAssetKey{code: dbCode, authCertCode: authCertCode}] = true
		if seenCodes[dbCode] {
			continue
		}
		seenCodes[dbCode] = true
		codes = append(codes, dbCode)
	}
	return codes, assets
}
