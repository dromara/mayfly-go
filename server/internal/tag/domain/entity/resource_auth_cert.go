package entity

import (
	"errors"
	"mayfly-go/internal/pkg/utils"
	"mayfly-go/pkg/model"
)

const (
	ExtraKeyPassphrase = "passphrase"
	// ExtraKeyRedisNodePassword redis 哨兵节点口令（凭证扩展敏感字段，落库前加密、读取时解密）
	ExtraKeyRedisNodePassword = "redisNodePassword"
)

// 资源授权凭证
type ResourceAuthCert struct {
	model.Model
	model.ExtraData

	Code string `json:"code" form:"code" binding:"max=50" msg:"max=授权凭证编码长度不能超过50个字符" gorm:"size:50;index:idx_auth_cert_code;comment:凭证编码"` // 凭证编码（全局唯一，codePath 凭证段）

	ResourceCode   string                 `json:"resourceCode" gorm:"size:36;index:idx_auth_cert_resource,priority:1;comment:资源编码"`  // 资源编号
	ResourceType   int8                   `json:"resourceType" gorm:"not null;index:idx_auth_cert_resource,priority:2;comment:资源类型"` // 资源类型
	Type           AuthCertType           `json:"type" gorm:"comment:凭证类型"`                                                          // 凭证类型
	Username       string                 `json:"username" gorm:"size:100;comment:用户名"`                                              // 用户名
	Ciphertext     string                 `json:"ciphertext" gorm:"size:5000;comment:密文内容"`                                          // 密文
	CiphertextType AuthCertCiphertextType `json:"ciphertextType" gorm:"not null;comment:密文类型（-1.公共授权凭证 1.密码 2.秘钥）"`                  // 密文类型
	Remark         string                 `json:"remark" gorm:"size:255;comment:备注"`                                                 // 备注
}

// ApplyCreateDefaults 新增凭证时统一补齐缺省枚举值（凭证类型、密文类型）：
// 调用方未显式传值时落库为普通私有凭证 + 密码密文，不依赖前端/导入口/内部调用传值。
func (m *ResourceAuthCert) ApplyCreateDefaults() {
	if m.Type == 0 {
		m.Type = AuthCertTypePrivate
	}
	if m.CiphertextType == 0 {
		m.CiphertextType = AuthCertCiphertextTypePassword
	}
}

// CiphertextEncrypt 密文加密
func (m *ResourceAuthCert) CiphertextEncrypt() error {
	return m.applyCiphertext(utils.PwdAesEncrypt, "加密")
}

// CiphertextDecrypt 密文解密
func (m *ResourceAuthCert) CiphertextDecrypt() error {
	return m.applyCiphertext(utils.PwdAesDecrypt, "解密")
}

// applyCiphertext 对密文与扩展敏感字段（私钥口令、redis 哨兵节点口令）执行同口径加/解密处理。
// verb 为错误文案前缀（"加密"/"解密"），用于区分失败方向。
func (m *ResourceAuthCert) applyCiphertext(transform func(string) (string, error), verb string) error {
	// 密码替换为加/解密后的密码
	password, err := transform(m.Ciphertext)
	if err != nil {
		return errors.New(verb + "密文失败")
	}
	m.Ciphertext = password

	// 处理秘钥口令（仅私钥类型）
	if m.CiphertextType == AuthCertCiphertextTypePrivateKey {
		if passphrase := m.GetExtraString(ExtraKeyPassphrase); passphrase != "" {
			passphrase, err := transform(passphrase)
			if err != nil {
				return errors.New(verb + "秘钥口令失败")
			}
			m.SetExtraValue(ExtraKeyPassphrase, passphrase)
		}
	} else {
		// 非私钥类型不携带私钥口令：避免密文类型切换后残留的明文/密文口令落库
		m.SetExtraValue(ExtraKeyPassphrase, "")
	}

	// 处理 redis 哨兵节点口令（扩展敏感字段与密文同口径处理，避免明文落库）
	if nodePwd := m.GetExtraString(ExtraKeyRedisNodePassword); nodePwd != "" {
		enc, err := transform(nodePwd)
		if err != nil {
			return errors.New(verb + "redis节点口令失败")
		}
		m.SetExtraValue(ExtraKeyRedisNodePassword, enc)
	}
	return nil
}

// CiphertextClear 密文清除（列表等对外接口返回前的脱敏动作）
func (m *ResourceAuthCert) CiphertextClear() {
	// 如果密文类型非公共授权凭证，则清空
	if m.CiphertextType != AuthCertCiphertextTypePublic {
		m.Ciphertext = ""
	}
	m.SetExtraValue(ExtraKeyPassphrase, "")
	// 哨兵节点口令同为敏感扩展字段，必须一并从 extra 中删除，否则密文随列表接口外泄
	m.SetExtraValue(ExtraKeyRedisNodePassword, "")
}

// 密文类型
type AuthCertCiphertextType int8

// 凭证类型
type AuthCertType int8

const (
	AuthCertCiphertextTypePublic     AuthCertCiphertextType = -1 // 公共授权凭证密文
	AuthCertCiphertextTypePassword   AuthCertCiphertextType = 1  // 密码
	AuthCertCiphertextTypePrivateKey AuthCertCiphertextType = 2  // 私钥

	AuthCertTypePrivate        AuthCertType = 1  // 普通私有凭证
	AuthCertTypePrivileged     AuthCertType = 11 // 特权私有凭证
	AuthCertTypePrivateDefault AuthCertType = 12 // 默认私有凭证
	AuthCertTypePublic         AuthCertType = 2  // 公共凭证（可多个资源共享该授权凭证）
)
