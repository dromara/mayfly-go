// Package resmodel 是运维资源模型的与业务无关的算法单源。
//
// 运行时（internal/resource）与数据迁移（migration/migrations）共用本包的：
//   - 身份归一化与 identity_key 哈希（按 IdentityVersion 冻结发布，旧版本不可修改）
//   - 可检索/唯一属性索引的 uniq_hash
//   - 连接配置类敏感值的加解密（与 utils.PwdAesEncrypt 兼容的 AES 格式）
//
// 迁移代码禁止复制这里的算法：一旦两边实现分叉，迁移写入的派生值会与运行时重算值不一致，
// 唯一索引冲突或去重漏判都会在升级后才暴露。
package resmodel

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"mayfly-go/internal/pkg/config"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/pkg/utils"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// 身份归一化算法版本。已发布版本冻结，禁止修改其行为；算法调整必须新增版本。
//
// 数据迁移写入 identity_key 时必须按「该迁移落库时使用的版本」调用（如 v1.13 固定
// IdentityVersion1），不得读取 CurrentIdentityVersion：版本常量一旦推进，已记账迁移的
// 行为就会跟着漂移，已写入的指纹与重算值不再一致。
const (
	IdentityVersion1       = 1
	CurrentIdentityVersion = IdentityVersion1
	normalizerDefault      = "default"
	normalizerHostList     = "host_list"
	normalizerMongoURI     = "mongo_uri"
	normalizerRedisMaster  = "redis_master"
	identityFieldSeparator = "\x1f"
)

// 身份属性键常量：与 resource/application 的 AttrHost/AttrPort/AttrSshTunnelMachineCode 取值一致，
// 在此单源声明供冻结表与数据迁移共用（业务模块仍用自己的常量，字符串值即契约）。
const (
	AttrKeyHost   = "host"
	AttrKeyPort   = "port"
	AttrKeyTunnel = "sshTunnelMachineCode"
)

// BuiltinIdentityAttrs 返回指定身份算法版本下，内置资源类型参与去重指纹的属性 key 集合
// （key 顺序即哈希顺序，随版本冻结）。数据迁移（v1.13 资源合并）与运行时注册表共用这张表：
// 两边一旦分叉，迁移写入的 identity_key 与运行时重算值不一致，保存时会对存量资源误判重复
// 或漏判真重复，且只在升级后才暴露。新增/调整内置类型的身份属性必须递增 IdentityVersion 并新增条目。
func BuiltinIdentityAttrs(version int) map[int8][]string {
	if version != IdentityVersion1 {
		return nil
	}
	return map[int8][]string{
		consts.ResourceTypeMachine:    {AttrKeyHost, AttrKeyPort, AttrKeyTunnel},
		consts.ResourceTypeDbInstance: {AttrKeyHost, AttrKeyPort, AttrKeyTunnel},
		consts.ResourceTypeRedis:      {AttrKeyHost, AttrKeyTunnel},
		consts.ResourceTypeMongo:      {AttrKeyHost, AttrKeyTunnel},
		consts.ResourceTypeEsInstance: {AttrKeyHost, AttrKeyPort, AttrKeyTunnel},
		consts.ResourceTypeContainer:  {AttrKeyHost},
		consts.ResourceTypeMqKafka:    {AttrKeyHost, AttrKeyTunnel},
		consts.ResourceTypeMilvus:     {AttrKeyHost, AttrKeyTunnel},
	}
}

// BuiltinIdentityNormalizers 返回指定身份算法版本下，内置资源类型声明的归一化器名
// （空串 = 未声明，走默认归一化器）。与 BuiltinIdentityAttrs 同一张冻结表的两个维度：
// 只比属性列而比归一化列，运行时与迁移仍会算出两个不同的指纹。迁移写入与
// ValidateStartup 均从此表取值；给内置类型改声明归一化器必须递增 IdentityVersion 并新增条目。
func BuiltinIdentityNormalizers(version int) map[int8]string {
	attrs := BuiltinIdentityAttrs(version)
	if attrs == nil {
		return nil
	}
	// 内置类型在本版本下均未声明具名归一化器（host_list/mongo_uri/redis_master 只服务于
	// 后续版本的新增声明），全部走默认归一化器
	out := make(map[int8]string, len(attrs))
	for typ := range attrs {
		out[typ] = ""
	}
	return out
}

// normalizerFunc 归一化函数：attrKey 为当前参与身份计算的属性 key，value 为原始值。
type normalizerFunc func(attrKey, value string) string

// normalizers 已发布版本的命名归一化器表：version -> name -> func。
// 版本冻结：只允许为新的 version 增加条目，不允许修改既有版本的函数。
var normalizers = map[int]map[string]normalizerFunc{
	IdentityVersion1: {
		normalizerDefault: func(attrKey, value string) string {
			v := strings.TrimSpace(value)
			// AttrHost 仅当取值是逗号分隔的 host[:port] 列表时转小写、去空项、排序；
			// 单个地址或带语义的串（mongo URI / redis master=）保持原样，避免语义被破坏
			if attrKey == AttrKeyHost && strings.Contains(v, ",") {
				return normalizeHostList(v)
			}
			return v
		},
		normalizerHostList: func(_, value string) string {
			return normalizeHostList(value)
		},
		normalizerMongoURI: func(_, value string) string {
			return strings.TrimSpace(value)
		},
		normalizerRedisMaster: func(_, value string) string {
			return strings.TrimSpace(value)
		},
	},
}

// KnownIdentityVersion 判断版本是否已发布
func KnownIdentityVersion(version int) bool {
	_, ok := normalizers[version]
	return ok
}

// KnownNormalizer 判断指定版本下是否存在该命名归一化器
func KnownNormalizer(version int, name string) bool {
	if name == "" {
		name = normalizerDefault
	}
	_, ok := normalizers[version][name]
	return ok
}

// Normalize 按指定版本与命名归一化器归一化单个身份属性值。
// name 为空时使用默认归一化器（trim；host 列表转小写去空排序）。
func Normalize(version int, name, attrKey, value string) (string, error) {
	table, ok := normalizers[version]
	if !ok {
		return "", fmt.Errorf("unknown identity version: %d", version)
	}
	if name == "" {
		name = normalizerDefault
	}
	fn, ok := table[name]
	if !ok {
		return "", fmt.Errorf("unknown identity normalizer: %s (version %d)", name, version)
	}
	return fn(attrKey, value), nil
}

// HashIdentity 计算去重指纹 identity_key。
//
// 公式：sha256(type + "\x1f" + 归一化(值1) + "\x1f" + 归一化(值2) ...)。
// values 的顺序由 TypeDef.IdentityAttrs 决定，调用方需保证顺序稳定。
func HashIdentity(resourceType int8, version int, normalizer string, attrKeys []string, values []string) (string, error) {
	if len(attrKeys) != len(values) {
		return "", fmt.Errorf("identity attrs/values length mismatch: %d != %d", len(attrKeys), len(values))
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("%d", resourceType))
	for i := range values {
		normalized, err := Normalize(version, normalizer, attrKeys[i], values[i])
		if err != nil {
			return "", err
		}
		b.WriteString(identityFieldSeparator)
		b.WriteString(normalized)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:]), nil
}

// NormalizeIndexValueByType 按属性数据类型归一化可检索/唯一属性的值：
//   - int/decimal：定点化到 6 位小数（与索引列 decimal(24,6) 精度一致，避免 1 与 1.0 穿透）
//   - bool：归一为 "1"/"0"
//   - date/datetime：去首尾空白（校验期已限定定长格式）
//   - 其余：去首尾空白
//
// 写入索引行与按属性筛选查询值必须共用本函数，否则同一逻辑值会因表示差异匹配不到。
func NormalizeIndexValueByType(dataType string, value string) string {
	v := strings.TrimSpace(value)
	switch dataType {
	case "int":
		if i, err := strconv.ParseInt(v, 10, 64); err == nil {
			return strconv.FormatInt(i, 10) + ".000000"
		}
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return strconv.FormatFloat(f, 'f', 6, 64)
		}
	case "decimal":
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return strconv.FormatFloat(f, 'f', 6, 64)
		}
	case "bool":
		switch strings.ToLower(v) {
		case "1", "true":
			return "1"
		case "0", "false":
			return "0"
		}
	}
	return v
}

// SplitMongoUserinfo 拆分 mongo 连接串：返回去掉 userinfo 的连接串与 URL 解码后的账号口令
// （hasUser 标记是否携带 userinfo）。运行时归一化与数据迁移共用：host 列、详情回显、变更 diff
// 与身份指纹都不得落入明文凭证。无 scheme 的简易形态：不含 @ 时原样返回，含 @ 时报错。
func SplitMongoUserinfo(uri string) (host, username, password string, hasUser bool, err error) {
	idx := strings.Index(uri, "://")
	if idx < 0 {
		if strings.Contains(uri, "@") {
			return "", "", "", false, fmt.Errorf("invalid mongo uri: %s", uri)
		}
		return uri, "", "", false, nil
	}
	rest := uri[idx+3:]
	end := len(rest)
	if i := strings.IndexAny(rest, "/?"); i >= 0 {
		end = i
	}
	authority := rest[:end]
	at := strings.LastIndex(authority, "@")
	if at < 0 {
		return uri, "", "", false, nil
	}
	userinfo := authority[:at]
	hostPart := authority[at+1:]
	host = uri[:idx+3] + hostPart + rest[end:]
	rawUser, rawPass := userinfo, ""
	if i := strings.Index(userinfo, ":"); i >= 0 {
		rawUser, rawPass = userinfo[:i], userinfo[i+1:]
	}
	username, err = url.PathUnescape(rawUser)
	if err != nil {
		return "", "", "", false, fmt.Errorf("invalid mongo username encoding: %w", err)
	}
	password, err = url.PathUnescape(rawPass)
	if err != nil {
		return "", "", "", false, fmt.Errorf("invalid mongo password encoding: %w", err)
	}
	return host, username, password, true, nil
}

// UniqHash 计算唯一属性的 uniq_hash：
// sha256(type + "\x1f" + attr_key + "\x1f" + 归一化值)。非唯一属性不调用本函数（索引行写 NULL）。
// 归一化按属性数据类型执行（见 NormalizeIndexValueByType）。
func UniqHash(resourceType int8, attrKey string, dataType string, value string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d%s%s%s%s", resourceType, identityFieldSeparator, attrKey, identityFieldSeparator, NormalizeIndexValueByType(dataType, value))))
	return hex.EncodeToString(sum[:])
}

// EncryptSecret 加密连接配置类敏感值（与历史 PwdAesEncrypt 同格式，保证迁移与运行时互通）。
// 空串原样返回；未配置 aes.key 时与历史行为一致地原样返回（由上层记录告警）。
func EncryptSecret(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	if config.Conf == nil || config.Conf.Aes.Key == "" {
		// 与历史 PwdAesEncrypt 的退化语义一致：未配置密钥时原样返回（由调用方记录告警）
		return plain, nil
	}
	return utils.PwdAesEncrypt(plain)
}

// DecryptSecret 解密连接配置类敏感值。
func DecryptSecret(cipher string) (string, error) {
	if cipher == "" {
		return "", nil
	}
	if config.Conf == nil || config.Conf.Aes.Key == "" {
		return cipher, nil
	}
	return utils.PwdAesDecrypt(cipher)
}

// normalizeHostList 逗号分隔地址列表归一化：去空项、去首尾空白、转小写、排序。
func normalizeHostList(value string) string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		out = append(out, p)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}
