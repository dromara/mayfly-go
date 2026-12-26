package config

import (
	"cmp"
	"context"
	sysapp "mayfly-go/internal/sys/application"
	"mayfly-go/pkg/utils/stringx"
)

const (
	ConfigKeyAccountLoginSecurity string = "AccountLoginSecurity" // 账号登录安全配置
	ConfigKeyOauth2Login          string = "Oauth2Login"          // oauth2认证登录配置
	ConfigKeyLdapLogin            string = "LdapLogin"            // ldap登录配置
)

type AccountLoginSecurity struct {
	UseCaptcha     bool   // 是否使用登录验证码
	UseOtp         bool   // 是否双因素校验
	OtpIssuer      string // otp发行人
	LoginFailCount int    // 允许失败次数
	LoginFailMin   int    // 登录失败指定次数后禁止的分钟数
}

// 获取账号登录安全相关配置
func GetAccountLoginSecurity(ctx context.Context) *AccountLoginSecurity {
	c := sysapp.GetConfigApp().GetConfig(ctx, ConfigKeyAccountLoginSecurity)
	jm := c.GetJsonM()
	als := new(AccountLoginSecurity)
	als.UseCaptcha = c.ConvBool(jm.GetStr("useCaptcha"), true)
	als.UseOtp = c.ConvBool(jm.GetStr("useOtp"), false)
	als.LoginFailCount = cmp.Or(jm.GetInt("loginFailCount"), 5)
	als.LoginFailMin = cmp.Or(jm.GetInt("loginFailMin"), 10)
	otpIssuer := jm.GetStr("otpIssuer")
	if otpIssuer == "" {
		otpIssuer = "mayfly-go"
	}
	als.OtpIssuer = otpIssuer
	return als
}

type Oauth2Login struct {
	Enable           bool // 是否启用
	Name             string
	ClientId         string `json:"clientId"`
	ClientSecret     string `json:"clientSecret"`
	AuthorizationURL string `json:"authorizationURL"`
	AccessTokenURL   string `json:"accessTokenURL"`
	RedirectURL      string `json:"redirectURL"`
	Scopes           string `json:"scopes"`
	ResourceURL      string `json:"resourceURL"`
	UserIdentifier   string `json:"userIdentifier"`
	AutoRegister     bool   `json:"autoRegister"` // 是否自动注册
}

// 获取Oauth2登录相关配置
func GetOauth2Login(ctx context.Context) *Oauth2Login {
	c := sysapp.GetConfigApp().GetConfig(ctx, ConfigKeyOauth2Login)
	jm := c.GetJsonM()
	ol := new(Oauth2Login)
	ol.Enable = c.ConvBool(jm.GetStr("enable"), false)
	ol.Name = jm.GetStr("name")
	ol.ClientId = jm.GetStr("clientId")
	ol.ClientSecret = jm.GetStr("clientSecret")
	ol.AuthorizationURL = jm.GetStr("authorizationURL")
	ol.AccessTokenURL = jm.GetStr("accessTokenURL")
	ol.RedirectURL = jm.GetStr("redirectURL")
	ol.Scopes = stringx.Trim(jm.GetStr("scopes"))
	ol.ResourceURL = jm.GetStr("resourceURL")
	ol.UserIdentifier = jm.GetStr("userIdentifier")
	ol.AutoRegister = c.ConvBool(jm.GetStr("autoRegister"), true)
	return ol
}

type LdapLogin struct {
	Enable           bool // 是否启用
	Host             string
	Port             string `json:"port"`
	SkipTLSVerify    bool   `json:"skipTLSVerify"`    // 客户端是否跳过 TLS 证书验证
	SecurityProtocol string `json:"securityProtocol"` // 安全协议（为Null不使用安全协议），如: StartTLS, LDAPS
	BindDN           string `json:"bindDn"`           // LDAP 服务的管理员账号，如: "cn=admin,dc=example,dc=com"
	BindPwd          string `json:"bindPwd"`          // LDAP 服务的管理员密码
	BaseDN           string `json:"baseDN"`           // 用户所在的 base DN, 如: "ou=users,dc=example,dc=com"
	UserFilter       string `json:"userFilter"`       // 过滤用户的方式, 如: "(uid=%s)"
	UidMap           string `json:"UidMap"`           // 用户id和 LDAP 字段名之间的映射关系
	UdnMap           string `json:"UdnMap"`           // 用户姓名(dispalyName)和 LDAP 字段名之间的映射关系
	EmailMap         string `json:"emailMap"`         // 用户email和 LDAP 字段名之间的映射关系
}

// 获取LdapLogin相关配置
func GetLdapLogin(ctx context.Context) *LdapLogin {
	c := sysapp.GetConfigApp().GetConfig(ctx, ConfigKeyLdapLogin)
	jm := c.GetJsonM()
	ll := new(LdapLogin)
	ll.Enable = c.ConvBool(jm.GetStr("enable"), false)
	ll.Host = jm.GetStr("host")
	ll.Port = jm.GetStr("port")
	ll.SkipTLSVerify = c.ConvBool(jm.GetStr("skipTLSVerify"), true)
	ll.SecurityProtocol = jm.GetStr("securityProtocol")
	ll.BindDN = stringx.Trim(jm.GetStr("bindDN"))
	ll.BindPwd = stringx.Trim(jm.GetStr("bindPwd"))
	ll.BaseDN = stringx.Trim(jm.GetStr("baseDN"))
	ll.UserFilter = stringx.Trim(jm.GetStr("userFilter"))
	ll.UidMap = stringx.Trim(jm.GetStr("uidMap"))
	ll.UdnMap = stringx.Trim(jm.GetStr("udnMap"))
	ll.EmailMap = stringx.Trim(jm.GetStr("emailMap"))
	return ll
}
