package application

import (
	"context"
	"mayfly-go/internal/resource/application/dto"
	"mayfly-go/internal/resource/domain/entity"
	"mayfly-go/internal/resource/imsg"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"strings"
	"time"
)

// 资源测试连接：按请求（不落库）构造资源并走 ConnTester，返回诊断明细。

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
	ac := s.resolveTestAuthCert(ctx, req, old)
	// 归一化器看到的有效凭证集合与 resolved 凭证同口径：按名称选已有凭证（AuthCertName）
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
		// 已有资源测试连接会合并库中参数与密文，要求对象可达
		if err := s.checkAccess(ctx, typ, req.Code, true); err != nil {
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
	if req.Host != "" {
		nr.Host = strings.TrimSpace(req.Host)
	}
	if req.Port != 0 {
		nr.Port = req.Port
	}
	if req.SshTunnelMachineCode != "" {
		nr.SshTunnelMachineCode = strings.TrimSpace(req.SshTunnelMachineCode)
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

// resolveTestAuthCert 解析测试连接使用的凭证：新建时凭证随请求明文提交；已存在资源可按名称指定
// 或取默认凭证（解密后的真实凭证），同名凭证留空的扩展敏感字段沿用库中旧值。
func (s *resourceAppImpl) resolveTestAuthCert(ctx context.Context, req *dto.TestConnReq, old *entity.Resource) *tagentity.ResourceAuthCert {
	if len(req.AuthCerts) > 0 {
		ac := req.AuthCerts[0]
		if ac == nil {
			return nil
		}
		// 公共凭证按名称解析；留空口令的同名凭证沿用库中旧值（均已解密）
		if ac.CiphertextType == tagentity.AuthCertCiphertextTypePublic {
			if s.authCertApp == nil {
				return ac
			}
			if got, err := s.authCertApp.GetAuthCert(ac.Ciphertext); err == nil {
				return got
			}
			return ac
		}
		if ac.Ciphertext == "" && ac.Name != "" && s.authCertApp != nil {
			if got, err := s.authCertApp.GetAuthCert(ac.Name); err == nil {
				// 同名凭证：请求里留空的扩展敏感字段（私钥口令、哨兵节点口令等）沿用库中已解密旧值，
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
			}
		}
		return ac
	}
	if req.AuthCertName != "" && s.authCertApp != nil {
		if got, err := s.authCertApp.GetAuthCert(req.AuthCertName); err == nil {
			return got
		}
	}
	if old != nil && s.authCertApp != nil {
		if got, err := s.authCertApp.GetResourceAuthCert(tagentity.TagType(old.Type), old.Code); err == nil {
			return got
		}
	}
	return nil
}
