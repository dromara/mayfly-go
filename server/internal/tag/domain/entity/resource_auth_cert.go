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

	Name string `json:"name" gorm:"size:50;comment:账号名称"` // 名称（全局唯一）

	ResourceCode   string                 `json:"resourceCode" gorm:"size:36;index:idx_auth_cert_resource,priority:1;comment:资源编码"`  // 资源编号
	ResourceType   int8                   `json:"resourceType" gorm:"not null;index:idx_auth_cert_resource,priority:2;comment:资源类型"` // 资源类型
	Type           AuthCertType           `json:"type" gorm:"comment:凭证类型"`                                                          // 凭证类型
	Username       string                 `json:"username" gorm:"size:100;comment:用户名"`                                              // 用户名
	Ciphertext     string                 `json:"ciphertext" gorm:"size:5000;comment:密文内容"`                                          // 密文
	CiphertextType AuthCertCiphertextType `json:"ciphertextType" gorm:"not null;comment:密文类型（-1.公共授权凭证 1.密码 2.秘钥）"`                  // 密文类型
	Remark         string                 `json:"remark" gorm:"size:255;comment:备注"`                                                 // 备注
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

// 授权凭证接口，填充资源授权凭证信息
type IAuthCert interface {
	// 获取资源code
	GetCode() string

	// 设置授权信息
	SetAuthCert(ac AuthCert)
}

// 资源关联的标签信息
type AuthCert struct {
	Name           string                 `json:"name" gorm:"-"`           // 名称
	Username       string                 `json:"username" gorm:"-"`       // 用户名
	CiphertextType AuthCertCiphertextType `json:"ciphertextType" gorm:"-"` // 密文类型
	Type           AuthCertType           `json:"type" gorm:"-"`           // 凭证类型
}

func (r *AuthCert) SetAuthCert(ac AuthCert) {
	r.Name = ac.Name
	r.Username = ac.Username
	r.Type = ac.Type
	r.CiphertextType = ac.CiphertextType
}

// 资源标签列表
type AuthCerts struct {
	AuthCerts []AuthCert `json:"authCerts" gorm:"-"`
}

func (r *AuthCerts) SetAuthCert(rt AuthCert) {
	if r.AuthCerts == nil {
		r.AuthCerts = make([]AuthCert, 0)
	}
	r.AuthCerts = append(r.AuthCerts, rt)
}
