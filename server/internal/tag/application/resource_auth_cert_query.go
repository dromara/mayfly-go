package application

import (
	"context"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/internal/tag/imsg"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/model"
	"sort"
	"strings"
)

// ListVisibleByQuery 按当前账号可见范围分页查询授权凭证：公共凭证始终可见，
// 私有凭证限账号标签树可达的 (凭证编码, 宿主资源编码) 对（与资源 VO 的凭证裁剪同口径，避免列出无权资源的凭证元信息）
func (r *resourceAuthCertAppImpl) ListVisibleByQuery(ctx context.Context, cond *entity.ResourceAuthCert, pageParam model.PageParam) (*model.PageResult[*entity.ResourceAuthCert], error) {
	if cond == nil {
		cond = &entity.ResourceAuthCert{}
	}
	cond.Code = strings.ToLower(strings.TrimSpace(cond.Code))
	cond.ResourceCode = strings.ToLower(strings.TrimSpace(cond.ResourceCode))
	la := contextx.GetLoginAccount(ctx)
	if la == nil || la.Id == consts.AdminId {
		return r.GetRepo().PageByCond(ctx, cond, pageParam)
	}
	conds := model.NewCond().
		Eq("resource_code", cond.ResourceCode).
		Eq("resource_type", cond.ResourceType).
		Eq("type", cond.Type).
		Eq("ciphertext_type", cond.CiphertextType).
		Eq("code", cond.Code)
	scopeSQL, scopeArgs := visibleAuthCertScopeExpr(r.visibleAuthCertScopes(ctx, la.Id))
	conds.And(scopeSQL, scopeArgs...)
	return r.GetRepo().PageByCond(ctx, conds, pageParam)
}

// visibleAuthCertScopeExpr 生成「公共凭证全局可见，私有凭证限 (code, 宿主 resource_code) 均在可见范围内」的 SQL 片段。
// 每个编码都显式绑定其可见宿主集合：同名编码挂在其它不可见宿主下时不会借可见编码放行。
func visibleAuthCertScopeExpr(scopes map[string][]string) (string, []any) {
	codes := make([]string, 0, len(scopes))
	for code := range scopes {
		codes = append(codes, code)
	}
	sort.Strings(codes)

	orParts := make([]string, 0, len(codes)+1)
	args := make([]any, 0, len(codes)+1)
	orParts = append(orParts, "type = ?")
	args = append(args, entity.AuthCertTypePublic)

	for _, code := range codes {
		hosts := scopes[code]
		if len(hosts) == 0 {
			continue
		}
		orParts = append(orParts, "(code = ? AND resource_code IN ?)")
		args = append(args, code, hosts)
	}
	return "(" + strings.Join(orParts, " OR ") + ")", args
}

// visibleAuthCertScopes 当前账号标签树可达的私有凭证可见范围：凭证编码 -> 可见宿主资源编码列表（均小写）。
// 提取口径统一走 TagTreeReader.GetVisibleAuthCertHosts，避免资源模块与凭证模块重复解析 codePath。
func (r *resourceAuthCertAppImpl) visibleAuthCertScopes(ctx context.Context, accountId uint64) map[string][]string {
	if r.tagTreeReader == nil {
		return map[string][]string{}
	}
	return r.tagTreeReader.GetVisibleAuthCertHosts(ctx, accountId)
}

// getUniqueByCode 按编码唯一定位一行凭证：编码重复导致无法确定唯一归属时拒绝返回，
// 避免盲取首行把另一资源的连接参数或密文当成目标凭证。
func (r *resourceAuthCertAppImpl) getUniqueByCode(ctx context.Context, authCertCode string) (*entity.ResourceAuthCert, error) {
	code := strings.ToLower(strings.TrimSpace(authCertCode))
	if code == "" {
		return nil, errorx.NewBizI(ctx, imsg.ErrAuthCertNotFound)
	}
	list, err := r.GetRepo().SelectByCond(ctx, &entity.ResourceAuthCert{Code: code})
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, errorx.NewBizI(ctx, imsg.ErrAuthCertNotFound)
	}
	if len(list) > 1 {
		return nil, errorx.NewBizI(ctx, imsg.ErrAuthCertCodeNotUnique, "acCode", code)
	}
	return list[0], nil
}

func (r *resourceAuthCertAppImpl) GetAuthCert(authCertCode string) (*entity.ResourceAuthCert, error) {
	authCert, err := r.getUniqueByCode(context.Background(), authCertCode)
	if err != nil {
		return nil, err
	}
	return r.decryptAuthCert(context.Background(), authCert)
}

// GetCompleteAuthCert 获取授权凭证完整信息（含明文密文）：先按账号可见性校验，再解密返回。
// 公共凭证全局可见；私有凭证限账号标签树可达的 (凭证编码, 宿主资源编码) 对（与凭证列表/资源 VO 裁剪同口径），
// 管理员与无登录账号(系统内部调用)不裁剪。
func (r *resourceAuthCertAppImpl) GetCompleteAuthCert(ctx context.Context, authCertCode string) (*entity.ResourceAuthCert, error) {
	res, err := r.getUniqueByCode(ctx, authCertCode)
	if err != nil {
		return nil, err
	}
	if err := r.checkVisible(ctx, res); err != nil {
		return nil, err
	}
	return r.decryptAuthCert(ctx, res)
}

// checkVisible 校验当前登录账号是否可见指定凭证（公共凭证不校验；私有凭证须为账号可达的该 (code, 宿主) 凭证行）
func (r *resourceAuthCertAppImpl) checkVisible(ctx context.Context, rac *entity.ResourceAuthCert) error {
	if rac == nil || rac.Type == entity.AuthCertTypePublic {
		return nil
	}
	la := contextx.GetLoginAccount(ctx)
	if la == nil || la.Id == consts.AdminId {
		return nil
	}
	code := strings.ToLower(rac.Code)
	hostCode := strings.ToLower(rac.ResourceCode)
	for _, host := range r.visibleAuthCertScopes(ctx, la.Id)[code] {
		if host == hostCode {
			return nil
		}
	}
	return errorx.NewBizI(ctx, imsg.ErrNoPermissionOpResource)
}

func (r *resourceAuthCertAppImpl) ListResourceAuthCerts(ctx context.Context, resourceType entity.TagType, resourceCode string) ([]*entity.ResourceAuthCert, error) {
	return r.GetRepo().SelectByCond(ctx, &entity.ResourceAuthCert{
		ResourceType: int8(resourceType),
		ResourceCode: strings.ToLower(resourceCode),
	})
}

// ListResourceAuthCertsByResources 批量列出多个资源名下的全部授权凭证（不脱敏）：
// resources 为资源类型 -> 资源 code 列表，返回资源类型 -> code -> 凭证列表。
// 与 ListResourceAuthCerts 同口径，结果按 (type, code) 精确归属过滤，
// 不会把类型集合与 code 集合笛卡尔积带出的无关行返回给调用方。
func (r *resourceAuthCertAppImpl) ListResourceAuthCertsByResources(ctx context.Context, resources map[int8][]string) (map[int8]map[string][]*entity.ResourceAuthCert, error) {
	out := make(map[int8]map[string][]*entity.ResourceAuthCert)
	wanted, types, codes := collectResourceTypeCodes(resources)
	if len(types) == 0 || len(codes) == 0 {
		return out, nil
	}
	certs, err := r.GetRepo().SelectByCond(ctx, model.NewCond().In("resource_type", types).In("resource_code", codes))
	if err != nil {
		return nil, err
	}
	for _, ac := range certs {
		if ac == nil {
			continue
		}
		set, ok := wanted[ac.ResourceType]
		if !ok {
			continue
		}
		if _, ok := set[ac.ResourceCode]; !ok {
			continue
		}
		group := out[ac.ResourceType]
		if group == nil {
			group = make(map[string][]*entity.ResourceAuthCert)
			out[ac.ResourceType] = group
		}
		group[ac.ResourceCode] = append(group[ac.ResourceCode], ac)
	}
	return out, nil
}

// GetPublicAuthCertNames 按编码批量解析公共授权凭证的可读显示名（username，空则备注）。
// 编码归一为小写去重；不存在或非公共类型的编码不返回（调用方按缺省展示兜底）。
func (r *resourceAuthCertAppImpl) GetPublicAuthCertNames(ctx context.Context, codes []string) (map[string]string, error) {
	normalized := make([]string, 0, len(codes))
	seen := make(map[string]struct{}, len(codes))
	for _, code := range codes {
		code = strings.ToLower(strings.TrimSpace(code))
		if code == "" {
			continue
		}
		if _, ok := seen[code]; ok {
			continue
		}
		seen[code] = struct{}{}
		normalized = append(normalized, code)
	}
	names := make(map[string]string, len(normalized))
	if len(normalized) == 0 {
		return names, nil
	}
	certs, err := r.GetRepo().SelectByCond(ctx, model.NewCond().
		Eq("type", entity.AuthCertTypePublic).
		In("code", normalized))
	if err != nil {
		return nil, err
	}
	for _, cert := range certs {
		if cert == nil {
			continue
		}
		display := authCertDisplayName(cert)
		if display != "" {
			names[strings.ToLower(cert.Code)] = display
		}
	}
	return names, nil
}

func (r *resourceAuthCertAppImpl) GetResourceAuthCert(ctx context.Context, resourceType entity.TagType, resourceCode string) (*entity.ResourceAuthCert, error) {
	resourceAuthCert, err := r.FindResourceAuthCert(ctx, resourceType, resourceCode)
	if err != nil {
		return nil, err
	}
	if resourceAuthCert == nil {
		return nil, errorx.NewBizI(context.Background(), imsg.ErrAuthCertAccountNotExist)
	}
	return resourceAuthCert, nil
}

// FindResourceAuthCert 获取资源授权凭证（优先默认账号，其次特权账号，否则第一个）。
// 资源未绑定任何凭证时返回 (nil, nil)；查询或解密失败返回 error，调用方不得把失败当「无凭证」
func (r *resourceAuthCertAppImpl) FindResourceAuthCert(ctx context.Context, resourceType entity.TagType, resourceCode string) (*entity.ResourceAuthCert, error) {
	resourceAuthCerts, err := r.ListByCond(ctx, &entity.ResourceAuthCert{
		ResourceType: int8(resourceType),
		ResourceCode: strings.ToLower(resourceCode),
	})
	if err != nil {
		return nil, err
	}

	if len(resourceAuthCerts) == 0 {
		return nil, nil
	}

	for _, resourceAuthCert := range resourceAuthCerts {
		if resourceAuthCert.Type == entity.AuthCertTypePrivateDefault {
			return r.decryptAuthCert(context.Background(), resourceAuthCert)
		}
	}

	for _, resourceAuthCert := range resourceAuthCerts {
		if resourceAuthCert.Type == entity.AuthCertTypePrivileged {
			return r.decryptAuthCert(context.Background(), resourceAuthCert)
		}
	}

	return r.decryptAuthCert(context.Background(), resourceAuthCerts[0])
}

// decryptAuthCert 解密授权凭证信息；引用公共凭证时按 ctx 事务连接解析唯一目标
func (r *resourceAuthCertAppImpl) decryptAuthCert(ctx context.Context, authCert *entity.ResourceAuthCert) (*entity.ResourceAuthCert, error) {
	if authCert.CiphertextType == entity.AuthCertCiphertextTypePublic {
		// 引用行的密文列存公共凭证编码：必须命中唯一公共凭证，防止同码私有凭证脏数据被误当公共凭证解密
		refCode := strings.ToLower(strings.TrimSpace(authCert.Ciphertext))
		if refCode == "" {
			return nil, errorx.NewBizI(ctx, imsg.ErrPublicAcRefCodeEmpty)
		}
		pubCerts, err := r.GetRepo().SelectByCond(ctx, model.NewCond().Eq("code", refCode).Eq("type", entity.AuthCertTypePublic))
		if err != nil {
			return nil, err
		}
		if len(pubCerts) != 1 {
			return nil, errorx.NewBizI(ctx, imsg.ErrPublicAcNotExist, "acCode", refCode)
		}
		realAuthCert := pubCerts[0]

		// 使用该凭证关联的公共凭证进行密文等内容覆盖
		authCert.Username = realAuthCert.Username
		authCert.Ciphertext = realAuthCert.Ciphertext
		authCert.CiphertextType = realAuthCert.CiphertextType
		authCert.Extra = realAuthCert.Extra.Clone()
	}

	if err := authCert.CiphertextDecrypt(); err != nil {
		return nil, err
	}
	return authCert, nil
}
