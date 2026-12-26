package application

import (
	"context"
	"errors"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/resource/application/dto"
	"mayfly-go/internal/resource/domain/entity"
	"mayfly-go/internal/resource/imsg"
	tagentity "mayfly-go/internal/tag/domain/entity"
	tagimsg "mayfly-go/internal/tag/imsg"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/model"
	reqpkg "mayfly-go/pkg/req"
	"strings"
	"time"
)

// 资源测试连接：按请求（不落库）构造资源并走 ConnTester，返回诊断明细。

// permCodeAuthCertShowCiphertext 授权凭证明文查看权限码（与凭证详情接口权限码一致）
const permCodeAuthCertShowCiphertext = "authcert:showciphertext"

func (s *resourceAppImpl) TestConn(ctx context.Context, req *dto.TestConnReq) (*ConnTestResult, error) {
	start := time.Now()
	if req == nil {
		return nil, ErrInvalidAttr
	}
	old, typ, err := s.resolveTestTarget(ctx, req)
	if err != nil {
		return nil, err
	}
	rt, err := getRuntime(typ)
	if err != nil {
		return nil, err
	}
	tester := rt.tester.get()
	if tester == nil {
		return nil, NewAttrErr(ErrInvalidAttr, imsg.ErrConnTesterNotRegistered, "conn tester not registered")
	}
	customDefs, err := s.customDefs(ctx, typ)
	if err != nil {
		return nil, err
	}
	// dry-run 合并：以旧行为底，覆盖层字段非空时替换；不落库
	nr, secretsPlain, err := buildTestResource(old, req, typ, rt, customDefs)
	if err != nil {
		return nil, err
	}
	ac, stored, err := s.resolveTestAuthCert(ctx, req, old)
	if err != nil {
		return nil, err
	}
	// 归一化器看到的有效凭证集合与 resolved 凭证同口径：按编码选已有凭证（AuthCertCode）
	// 时同样算「提供了凭证」，否则 mongo 等新建场景会误判为未提供凭证而拒绝
	sc := &SaveContext{AuthCerts: req.AuthCerts}
	if len(sc.AuthCerts) == 0 && ac != nil {
		sc.AuthCerts = []*tagentity.ResourceAuthCert{ac}
	}
	secretsPlain, _, err = applyNormalizer(ctx, rt, old, nr, sc, secretsPlain, false)
	if err != nil {
		return nil, err
	}
	// 归一化后以最终状态复核属性（如条件属性清理、敏感值必填）
	if err := validateResource(nr, rt, customDefs, secretsPlain); err != nil {
		return nil, err
	}
	if v := rt.validator.get(); v != nil {
		if err := v.ValidateSave(ctx, old, nr, sc); err != nil {
			return nil, err
		}
	}
	// 凭证必填由能力位统一把关：各类型 tester 不再各写一份「缺凭证」结果
	if rt.def.Capabilities.RequireAuthCert && ac == nil {
		return ConnTestAuthCertMissing(start), nil
	}
	// 库中凭证的中继防护：最终目标地址确定后再校验，防止无明文查看权限的账号借测试连接外带密文
	if stored != nil {
		if err := s.guardStoredSecretRelay(ctx, nr, old, stored); err != nil {
			return nil, err
		}
	}
	return tester.TestConn(ctx, nr, ac)
}

// resolveTestTarget 解析测试连接目标：已有资源时读取旧行并校验对象可达，否则校验请求类型
func (s *resourceAppImpl) resolveTestTarget(ctx context.Context, req *dto.TestConnReq) (*entity.Resource, int8, error) {
	var old *entity.Resource
	typ := req.Type
	if req.Code != "" {
		o, err := s.loadLiveResource(ctx, req.Code)
		if err != nil {
			return nil, 0, err
		}
		if req.Type != 0 && req.Type != o.Type {
			return nil, 0, NewAttrErr(ErrInvalidAttr, imsg.ErrResTypeMismatch, "type mismatch with existing resource")
		}
		old = o
		typ = o.Type
		// 已有资源测试连接会合并库中参数与密文，要求对象可达（按库中规范 code 校验）
		if err := s.checkAccess(ctx, typ, o.Code, true); err != nil {
			return nil, 0, err
		}
	}
	if !IsManagedType(typ) {
		return nil, 0, ErrTypeNotRegistered
	}
	return old, typ, nil
}

// buildTestResource 以旧行为底合并请求覆盖层（dry-run 不落库），并返回解码后的敏感值明文
func buildTestResource(old *entity.Resource, req *dto.TestConnReq, typ int8, rt *typeRuntime, customDefs []*entity.ResourceAttrDef) (*entity.Resource, map[string]string, error) {
	nr := &entity.Resource{ResourcePublic: entity.ResourcePublic{Type: typ, Status: entity.StatusEnable}}
	if old != nil {
		cp := *old
		cp.Extra = old.Extra.Clone()
		nr = &cp
	}
	if req.Name != "" {
		nr.Name = strings.TrimSpace(req.Name)
	}
	if req.Variant != "" {
		nr.Variant = strings.TrimSpace(req.Variant)
	}
	if req.Host != nil {
		nr.Host = strings.TrimSpace(*req.Host)
	}
	if req.Port != nil {
		nr.Port = *req.Port
	}
	if req.SshTunnelMachineCode != nil {
		nr.SshTunnelMachineCode = strings.ToLower(strings.TrimSpace(*req.SshTunnelMachineCode))
	}
	if req.Remark != "" {
		nr.Remark = req.Remark
	}
	secretsPlain, _, err := applyExtraAndSecrets(old, nr, req.Extra, req.Secrets, req.SecretsClear, rt, customDefs)
	if err != nil {
		return nil, nil, err
	}
	return nr, secretsPlain, nil
}

// storedTestCredential 描述本次测试连接中来自库中的凭证密文（需要中继防护）
type storedTestCredential struct {
	cert         *tagentity.ResourceAuthCert
	publicSecret bool
}

// resolveTestAuthCert 解析测试连接使用的凭证：新建时凭证随请求明文提交；已存在资源可按编码指定
// 或取默认凭证（解密后的真实凭证），同编码凭证留空的扩展敏感字段沿用库中旧值。
//
// 所有按编码取库中凭证的分支都必须走 GetCompleteAuthCert（含当前账号可见性校验）：
// 任何解析失败都要返回错误，不能静默回落到旧默认凭证或当作无凭证。
func (s *resourceAppImpl) resolveTestAuthCert(ctx context.Context, req *dto.TestConnReq, old *entity.Resource) (*tagentity.ResourceAuthCert, *storedTestCredential, error) {
	if req.AuthCerts != nil {
		// 显式空数组表示本次不用凭证，不能回落旧默认凭证或 AuthCertCode
		if len(req.AuthCerts) == 0 {
			return nil, nil, nil
		}
		ac := req.AuthCerts[0]
		if ac == nil {
			return nil, nil, nil
		}
		// 公共凭证按引用编码解析；留空口令的同编码凭证沿用库中旧值（均已解密）
		if ac.CiphertextType == tagentity.AuthCertCiphertextTypePublic {
			if s.authCertApp == nil {
				return ac, nil, nil
			}
			refCode := strings.ToLower(strings.TrimSpace(ac.Ciphertext))
			if refCode == "" {
				return nil, nil, newAttrErr(ErrInvalidAttr, imsg.ErrAuthCertRefCodeEmpty, "public auth cert reference code is empty")
			}
			resolved, err := s.authCertApp.GetCompleteAuthCert(ctx, refCode)
			if err != nil {
				return nil, nil, err
			}
			return resolved, &storedTestCredential{cert: resolved, publicSecret: true}, nil
		}
		if ac.Ciphertext == "" && ac.Code != "" && s.authCertApp != nil {
			got, err := s.authCertApp.GetCompleteAuthCert(ctx, ac.Code)
			if err != nil {
				return nil, nil, err
			}
			// 同编码凭证：请求里留空的扩展敏感字段（私钥口令、哨兵节点口令等）沿用库中已解密旧值，
			// 本次新填写的值保留；扩展字段集合由凭证实体定义，核心不感知具体键名
			for k, v := range got.Extra {
				if _, isStr := v.(string); !isStr {
					continue
				}
				if ac.GetExtraString(k) == "" {
					ac.SetExtraValue(k, v)
				}
			}
			ac.Ciphertext = got.Ciphertext
			return ac, &storedTestCredential{cert: got, publicSecret: got.Type == tagentity.AuthCertTypePublic}, nil
		}
		return ac, nil, nil
	}
	if req.AuthCertCode != "" {
		if s.authCertApp == nil {
			return nil, nil, nil
		}
		got, err := s.authCertApp.GetCompleteAuthCert(ctx, req.AuthCertCode)
		if err != nil {
			return nil, nil, err
		}
		return got, &storedTestCredential{cert: got, publicSecret: got.Type == tagentity.AuthCertTypePublic}, nil
	}
	if old != nil && s.authCertApp != nil {
		// 资源未绑定任何凭证返回 (nil, nil)；查询或解密失败必须上抛，不能当作无凭证
		ac, err := s.authCertApp.FindResourceAuthCert(ctx, tagentity.TagType(old.Type), old.Code)
		if err != nil {
			return nil, nil, err
		}
		if ac == nil {
			return nil, nil, nil
		}
		return ac, &storedTestCredential{cert: ac}, nil
	}
	return nil, nil, nil
}

// guardStoredSecretRelay 防止无明文查看权限的账号借测试连接把库中凭证密文外带到任意目标：
// 公共凭证只允许测试既有资源的原地址；私有凭证只允许测试凭证归属宿主的原地址，
// 且要求账号对宿主资源具有浏览型可达权限。
func (s *resourceAppImpl) guardStoredSecretRelay(ctx context.Context, target, old *entity.Resource, stored *storedTestCredential) error {
	la := contextx.GetLoginAccount(ctx)
	if la == nil || la.Id == consts.AdminId || testConnHasPermissionCode(la.Id, permCodeAuthCertShowCiphertext) {
		return nil
	}
	if stored.publicSecret {
		if old == nil || !testConnEndpointEqual(target, old) {
			return errorx.NewBizI(ctx, tagimsg.ErrNoPermissionOpResource)
		}
		return nil
	}
	host, err := s.testConnCredentialHost(ctx, stored.cert, old)
	if err != nil {
		return err
	}
	if host == nil || !testConnEndpointEqual(target, host) {
		return errorx.NewBizI(ctx, tagimsg.ErrNoPermissionOpResource)
	}
	if err := s.checkAccess(ctx, host.Type, host.Code, false); err != nil {
		return err
	}
	return nil
}

// testConnCredentialHost 定位库中凭证的归属宿主：优先凭证行上的资源归属，缺失时回落到本次测试的已有资源
func (s *resourceAppImpl) testConnCredentialHost(ctx context.Context, ac *tagentity.ResourceAuthCert, old *entity.Resource) (*entity.Resource, error) {
	if ac != nil {
		code := strings.ToLower(strings.TrimSpace(ac.ResourceCode))
		if code != "" && code != "-" {
			host, err := resByCode(ctx, s.resourceRepo, code)
			if err != nil {
				if errors.Is(err, model.ErrNotFound) {
					return nil, nil
				}
				return nil, err
			}
			return host, nil
		}
	}
	return old, nil
}

// testConnEndpointEqual 比较测试目标与宿主资源是否为同一连接端点
func testConnEndpointEqual(a, b *entity.Resource) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(a.Host), strings.TrimSpace(b.Host)) && a.Port == b.Port
}

// testConnHasPermissionCode 查询账号是否拥有指定权限码（fail-closed：注册器/码缺失按无权限处理）
func testConnHasPermissionCode(accountId uint64, code string) bool {
	registry := reqpkg.GetPermissionCodeRegistery()
	return registry != nil && registry.HasCode(accountId, code)
}
