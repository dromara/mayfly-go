package application

import (
	"context"
	"errors"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/tag/application/dto"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/internal/tag/domain/repository"
	"mayfly-go/internal/tag/imsg"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/stringx"
	"reflect"
	"strings"
)

type ResourceAuthCert interface {
	base.App[*entity.ResourceAuthCert]

	// RelateAuthCert 关联资源授权凭证信息，并在凭证行变更后重算宿主资源标签子树；
	// 返回归一化后的凭证副本（含生成的编码等），供调用方投影使用
	RelateAuthCert(ctx context.Context, param *dto.RelateAuthCert) ([]*entity.ResourceAuthCert, error)

	// SyncResourceAuthCerts 仅同步资源名下凭证事实行（增删改），不触发宿主标签重投影：
	// 供资源保存/删除在其自身统一投影前调用，避免同一事务内重复重建标签子树；返回归一化副本
	SyncResourceAuthCerts(ctx context.Context, param *dto.RelateAuthCert) ([]*entity.ResourceAuthCert, error)

	// SaveAuthCert 保存授权凭证信息
	SaveAuthCert(ctx context.Context, rac *entity.ResourceAuthCert) error

	DeleteAuthCert(ctx context.Context, id uint64) error

	// ListVisibleByQuery 分页查询当前登录账号可见的授权凭证：公共凭证全局可见，
	// 私有凭证按账号标签树可达的 (凭证编码, 宿主资源编码) 对收窄（管理员与无登录账号不裁剪）
	ListVisibleByQuery(ctx context.Context, cond *entity.ResourceAuthCert, pageParam model.PageParam) (*model.PageResult[*entity.ResourceAuthCert], error)

	// GetAuthCert 根据授权凭证编码获取授权凭证（含解密后的连接密文，供内部连接装配使用）
	GetAuthCert(authCertCode string) (*entity.ResourceAuthCert, error)

	// GetCompleteAuthCert 获取授权凭证完整信息（含明文密文），按当前登录账号的凭证可见性校验
	GetCompleteAuthCert(ctx context.Context, authCertCode string) (*entity.ResourceAuthCert, error)

	// GetResourceAuthCert 获取资源授权凭证，优先获取默认账号，若不存在默认账号则返回特权账号，都不存在则返回第一个
	GetResourceAuthCert(ctx context.Context, resourceType entity.TagType, resourceCode string) (*entity.ResourceAuthCert, error)

	// FindResourceAuthCert 获取资源授权凭证（优先默认账号，其次特权账号，否则第一个）。
	// 资源未绑定任何凭证时返回 (nil, nil)，供凭证可选的资源类型区分「无凭证」与「查询/解密失败」
	FindResourceAuthCert(ctx context.Context, resourceType entity.TagType, resourceCode string) (*entity.ResourceAuthCert, error)

	// ListResourceAuthCerts 列出某资源名下的全部授权凭证（不脱敏：调用方只取编码等元信息）
	// 走 ctx 事务连接：资源保存、凭证增删等事务内的投影对账需要读到未提交的凭证变更
	ListResourceAuthCerts(ctx context.Context, resourceType entity.TagType, resourceCode string) ([]*entity.ResourceAuthCert, error)

	// ListResourceAuthCertsByResources 批量列出多个资源（资源类型 -> code 集合）名下的全部授权凭证（不脱敏）
	ListResourceAuthCertsByResources(ctx context.Context, resources map[int8][]string) (map[int8]map[string][]*entity.ResourceAuthCert, error)

	// GetPublicAuthCertNames 按编码批量解析公共授权凭证的可读显示名（username，空则备注）；
	// 不存在/非公共类型的编码不在结果中，仅供展示面翻译公共引用编码
	GetPublicAuthCertNames(ctx context.Context, codes []string) (map[string]string, error)
}

type resourceAuthCertAppImpl struct {
	base.AppImpl[*entity.ResourceAuthCert, repository.ResourceAuthCert]

	tagTreeChecker TagTreeChecker       `inject:"T"`
	tagTreeReader  TagTreeReader        `inject:"T"`
	tagProjector   ResourceTagProjector `inject:"T"`
}

var _ ResourceAuthCert = (*resourceAuthCertAppImpl)(nil)

func (r *resourceAuthCertAppImpl) SaveAuthCert(ctx context.Context, rac *entity.ResourceAuthCert) error {
	if rac.Id == 0 {
		return r.addAuthCert(ctx, rac)
	}

	return r.updateAuthCert(ctx, rac)
}

func (r *resourceAuthCertAppImpl) DeleteAuthCert(ctx context.Context, id uint64) error {
	existing, err := r.GetRepo().GetById(ctx, id)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return errorx.NewBizI(ctx, imsg.ErrAuthCertNotFound)
		}
		return err
	}

	if existing.Type == entity.AuthCertTypePublic {
		if err := checkPublicAuthCertWritePerm(ctx); err != nil {
			return err
		}
		related, err := r.Exists(ctx, &entity.ResourceAuthCert{Ciphertext: existing.Code, CiphertextType: entity.AuthCertCiphertextTypePublic})
		if err != nil {
			return err
		}
		if related {
			return errorx.NewBizI(ctx, imsg.ErrPublicAcRelated)
		}
		// 公共授权凭证直接删除即可
		return r.DeleteById(ctx, id)
	}

	// 同一宿主资源的凭证删除串行化：避免两个并发删除各自读到「还有 2 个凭证」后同时删掉，
	// 绕开「资源至少保留一个授权凭证」不变量。锁先于事务获取，不占用事务连接
	guardKey := authCertHostGuardKey(existing.ResourceType, existing.ResourceCode)
	runId, err := acquireAuthCertHostGuard(ctx, guardKey)
	if err != nil {
		return err
	}
	defer authCertHostGuard.ReleaseWithRunId(guardKey, runId)

	return r.Tx(ctx, func(txCtx context.Context) error {
		rac, err := r.GetRepo().GetById(txCtx, id)
		if err != nil {
			if errors.Is(err, model.ErrNotFound) {
				return errorx.NewBizI(txCtx, imsg.ErrAuthCertNotFound)
			}
			return err
		}
		// 资源级鉴权：有登录账号（非管理员）时，必须在有权操作的资源下管理凭证
		if err := r.tagTreeChecker.CanAccessByCode(txCtx, rac.ResourceType, rac.ResourceCode); err != nil {
			return err
		}
		bindCount, err := r.GetRepo().CountByCond(txCtx, &entity.ResourceAuthCert{ResourceCode: rac.ResourceCode, ResourceType: rac.ResourceType})
		if err != nil {
			return err
		}
		if bindCount <= 1 {
			return errorx.NewBizI(txCtx, imsg.ErrResourceNoBindAc)
		}
		if err := r.DeleteById(txCtx, id); err != nil {
			return err
		}
		// 凭证行已删，宿主资源重投影将凭证节点及其子树从标签树中收敛掉
		return r.reconcileHost(txCtx, rac.ResourceType, rac.ResourceCode)
	})
}

// addAuthCert 添加授权凭证
func (r *resourceAuthCertAppImpl) addAuthCert(ctx context.Context, rac *entity.ResourceAuthCert) error {
	rac.Code = strings.ToLower(strings.TrimSpace(rac.Code))
	if rac.Code == "" {
		rac.Code = stringx.RandLower(10)
	} else {
		if err := validateAuthCertCode(ctx, rac.Code); err != nil {
			return err
		}
		exists, err := r.Exists(ctx, &entity.ResourceAuthCert{Code: rac.Code})
		if err != nil {
			return err
		}
		if exists {
			return errorx.NewBizI(ctx, imsg.ErrAcCodeExist, "acCode", rac.Code)
		}
	}
	rac.ApplyCreateDefaults()
	if err := validateAuthCertType(ctx, rac.Type); err != nil {
		return err
	}
	if err := validateAuthCertCiphertextType(ctx, rac.CiphertextType); err != nil {
		return err
	}

	// 公共凭证
	if rac.Type == entity.AuthCertTypePublic {
		if err := checkPublicAuthCertWritePerm(ctx); err != nil {
			return err
		}
		if rac.CiphertextType == entity.AuthCertCiphertextTypePublic {
			// 公共授权凭证不允许绑定其他公共授权凭证
			return errorx.NewBizI(ctx, imsg.ErrPublicAcBindPublic)
		}
		rac.ResourceCode = "-"
		// 加密失败必须中断落库：否则会把明文/空密文写进凭证表
		if err := rac.CiphertextEncrypt(); err != nil {
			return err
		}
		rac.ResourceType = -2
		return r.Insert(ctx, rac)
	}

	rac.ResourceCode = strings.ToLower(strings.TrimSpace(rac.ResourceCode))
	resourceCode := rac.ResourceCode
	resourceType := rac.ResourceType
	if resourceCode == "" {
		return errorx.NewBizI(ctx, imsg.ErrAuthCertResourceCodeEmpty)
	}
	if resourceType <= 0 {
		return errorx.NewBizI(ctx, imsg.ErrAuthCertResourceTypeEmpty)
	}
	// 资源级鉴权：有登录账号（非管理员）时，必须在有权操作的资源下新增凭证
	if err := r.tagTreeChecker.CanAccessByCode(ctx, resourceType, resourceCode); err != nil {
		return err
	}

	// 凭证行先落库，再由唯一投影写者按宿主资源重算整棵标签子树（同事务）；
	// 公共引用目标校验与写入同事务，保证校验结果与落库原子
	return r.Tx(ctx, func(txCtx context.Context) error {
		if err := r.normalizePublicRefOrEncrypt(txCtx, rac); err != nil {
			return err
		}
		if err := r.Insert(txCtx, rac); err != nil {
			return err
		}
		return r.reconcileHost(txCtx, resourceType, resourceCode)
	})
}

// updateAuthCert 更新授权凭证
func (r *resourceAuthCertAppImpl) updateAuthCert(ctx context.Context, rac *entity.ResourceAuthCert) error {
	oldRac, err := r.GetRepo().GetById(ctx, rac.Id)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return errorx.NewBizI(ctx, imsg.ErrAuthCertNotFound)
		}
		return err
	}

	if err := validateAuthCertType(ctx, rac.Type); err != nil {
		return err
	}
	if err := validateAuthCertCiphertextType(ctx, rac.CiphertextType); err != nil {
		return err
	}

	if oldRac.Type == entity.AuthCertTypePublic {
		if err := checkPublicAuthCertWritePerm(ctx); err != nil {
			return err
		}
		// 如果旧凭证为公共凭证，则不允许修改凭证类型
		if rac.Type != entity.AuthCertTypePublic {
			return errorx.NewBizI(ctx, imsg.ErrPublicAcNotAllowModifyType)
		}
		if rac.CiphertextType == entity.AuthCertCiphertextTypePublic {
			// 公共授权凭证不允许绑定其他公共授权凭证
			return errorx.NewBizI(ctx, imsg.ErrPublicAcBindPublic)
		}
	} else {
		// 资源级鉴权：有登录账号（非管理员）时，必须在有权操作的资源下修改凭证（公共凭证不受资源归属限制）
		if err := r.tagTreeChecker.CanAccessByCode(ctx, oldRac.ResourceType, oldRac.ResourceCode); err != nil {
			return err
		}
		if rac.Type == entity.AuthCertTypePublic {
			// 非公共授权凭证不允许修改为公共凭证
			return errorx.NewBizI(ctx, imsg.ErrPrivateAcToPublic)
		}
	}

	// 引用公共凭证且密文留空时，仅当旧行同为公共引用才沿用旧引用编码（不能沿用旧密码密文）
	if rac.Ciphertext == "" && rac.CiphertextType == entity.AuthCertCiphertextTypePublic && oldRac.CiphertextType == entity.AuthCertCiphertextTypePublic {
		rac.Ciphertext = oldRac.Ciphertext
	}
	nextCiphertextType := rac.CiphertextType
	if nextCiphertextType == 0 {
		nextCiphertextType = oldRac.CiphertextType
	}
	// 密文类型切换后旧密文不再适用：本次未提供新密文时必须报错，不能沿用旧密文
	// （切换到公共引用且未提供引用编码时由 normalizePublicRefOrEncrypt 报错）
	if oldRac.CiphertextType != 0 && nextCiphertextType != oldRac.CiphertextType && rac.Ciphertext == "" &&
		nextCiphertextType != entity.AuthCertCiphertextTypePublic {
		return errorx.NewBizI(ctx, imsg.ErrAuthCertCiphertextRequired)
	}

	usernameChanged := oldRac.Username != rac.Username
	// 凭证节点显示名来自 username 或公共引用解析后的用户名：用户名/公共引用变化时重投影宿主子树
	hostDisplayChanged := usernameChanged ||
		oldRac.CiphertextType == entity.AuthCertCiphertextTypePublic ||
		nextCiphertextType == entity.AuthCertCiphertextTypePublic

	return r.Tx(ctx, func(txCtx context.Context) error {
		// 密文存的不是公共授权凭证编码，则进行密文加密；公共引用在事务内校验目标存在
		if err := r.normalizePublicRefOrEncrypt(txCtx, rac); err != nil {
			return err
		}
		// 显式补丁只写可变列（空串/零值同样落库），不依赖非零更新语义，也不让请求体夹带 code/resourceCode/resourceType 改写归属
		patch := base.NewPatch().
			Set("username", rac.Username).
			Set("remark", rac.Remark)
		if rac.Type != 0 {
			patch = patch.Set("type", rac.Type)
		}
		if rac.CiphertextType != 0 {
			patch = patch.Set("ciphertext_type", rac.CiphertextType)
		}
		// 密文留空表示不修改（表单不回显既有密文），避免误清空
		if rac.Ciphertext != "" {
			patch = patch.Set("ciphertext", rac.Ciphertext)
		}
		// 扩展字段以旧值为底合并（未回显敏感键沿用旧值，非私钥类型不保留私钥口令），避免整列覆盖丢失
		mergedExtra := mergeAuthCertExtra(oldRac.Extra, rac.Extra, oldRac.CiphertextType, nextCiphertextType)
		if len(mergedExtra) != len(oldRac.Extra) || (len(mergedExtra) > 0 && !reflect.DeepEqual(oldRac.Extra, mergedExtra)) {
			patch = patch.Set("extra", mergedExtra)
		}
		if err := r.UpdateColsByCond(txCtx, patch, model.NewCond().Eq(model.IdColumn, rac.Id)); err != nil {
			return err
		}
		if hostDisplayChanged {
			// 凭证显示名（username）变更反映在宿主资源的标签子树上，由投影写者统一收敛
			if err := r.reconcileHost(txCtx, oldRac.ResourceType, oldRac.ResourceCode); err != nil {
				return err
			}
		}
		if oldRac.Type == entity.AuthCertTypePublic && authCertDisplayName(oldRac) != authCertDisplayName(rac) {
			// 公共凭证可读名变化会改变引用方资源凭证节点的显示名，解析引用宿主并重投影
			if err := r.reconcilePublicRefHosts(txCtx, oldRac.Code); err != nil {
				return err
			}
		}
		return nil
	})
}

// validateAuthCertType 校验凭证类型枚举合法性（0 表示调用方未指定，按各入口语义补缺省或沿用旧值）。
func validateAuthCertType(ctx context.Context, typ entity.AuthCertType) error {
	switch typ {
	case 0, entity.AuthCertTypePrivate, entity.AuthCertTypePrivileged, entity.AuthCertTypePrivateDefault, entity.AuthCertTypePublic:
		return nil
	default:
		return errorx.NewBizI(ctx, imsg.ErrAuthCertTypeInvalid)
	}
}

// validateAuthCertCiphertextType 校验密文类型枚举合法性（0 表示调用方未指定）。
func validateAuthCertCiphertextType(ctx context.Context, typ entity.AuthCertCiphertextType) error {
	switch typ {
	case 0, entity.AuthCertCiphertextTypePublic, entity.AuthCertCiphertextTypePassword, entity.AuthCertCiphertextTypePrivateKey:
		return nil
	default:
		return errorx.NewBizI(ctx, imsg.ErrAuthCertCiphertextTypeInvalid)
	}
}

// checkPublicAuthCertWritePerm 公共授权凭证由管理员统一维护：非管理员登录账号不得新增、修改或删除；
// 无登录账号（系统内部任务）不校验
func checkPublicAuthCertWritePerm(ctx context.Context) error {
	la := contextx.GetLoginAccount(ctx)
	if la != nil && la.Id != consts.AdminId {
		return errorx.NewBizI(ctx, imsg.ErrNoPermissionOpResource)
	}
	return nil
}

// authCertDisplayName 凭证可读展示名口径：username 优先、空则备注（与引用方标签节点显示名解析一致）。
func authCertDisplayName(rac *entity.ResourceAuthCert) string {
	if rac == nil {
		return ""
	}
	if name := strings.TrimSpace(rac.Username); name != "" {
		return name
	}
	return strings.TrimSpace(rac.Remark)
}

// validateAuthCertCode 校验凭证编码形态：编码作为 codePath 凭证段不得包含路径分隔符；
// 长度上限由请求表单与嵌套资源请求的校验框架 binding 约束。
func validateAuthCertCode(ctx context.Context, code string) error {
	if strings.ContainsAny(code, "/|") {
		return errorx.NewBizI(ctx, imsg.ErrAuthCertCodeInvalid)
	}
	return nil
}
