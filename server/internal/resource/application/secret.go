package application

import (
	"encoding/json"
	"fmt"
	"mayfly-go/internal/pkg/resmodel"
	"mayfly-go/internal/resource/domain/entity"
	"mayfly-go/internal/resource/imsg"
	"sort"
	"strings"
)

// SecretsOf 解密资源内存中的 secret_attrs（不按 code 再查库：持久化行、dry-run 临时资源共用）。
// 返回明文键值表；未配置或密文为空返回空表。
func SecretsOf(r *entity.Resource) (map[string]string, error) {
	return decodeSecrets(r.SecretAttrs)
}

func decodeSecrets(cipher string) (map[string]string, error) {
	out := map[string]string{}
	if strings.TrimSpace(cipher) == "" {
		return out, nil
	}
	plain, err := resmodel.DecryptSecret(cipher)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(plain) == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(plain), &out); err != nil {
		return nil, err
	}
	return out, nil
}

func encodeSecrets(values map[string]string) (string, error) {
	if len(values) == 0 {
		return "", nil
	}
	b, err := json.Marshal(values)
	if err != nil {
		return "", err
	}
	return resmodel.EncryptSecret(string(b))
}

// secretAttrKeys 返回该类型全部 secret 属性 key（内置 secret 属性 + 自定义 secret 属性）
func secretAttrKeys(rt *typeRuntime, customDefs []*entity.ResourceAttrDef) map[string]bool {
	keys := map[string]bool{}
	for k := range rt.builtinSecrets {
		keys[k] = true
	}
	for _, d := range customDefs {
		if d.DataType == entity.AttrTypeSecret {
			keys[d.AttrKey] = true
		}
	}
	return keys
}

// WriteSecrets 用新的明文键值表重写资源的整体密文与键名清单（空表即清空）。
// 供类型的 SaveNormalizer 在改写敏感值后落回 secret_attrs，避免各模块各写一份
// 「按键表构造 allowed + MergeSecrets + 回填」的重复模板。
func WriteSecrets(r *entity.Resource, values map[string]string) error {
	allowed := make(map[string]bool, len(values))
	for k := range values {
		allowed[k] = true
	}
	cipher, keys, _, err := MergeSecrets(nil, values, nil, allowed)
	if err != nil {
		return err
	}
	r.SecretAttrs = cipher
	r.SecretKeys = keys
	return nil
}

// MergeSecrets 按 3.2 语义合并密文：
//   - 留空（incoming 值为空串）= 沿用旧值；
//   - clear 中的键显式清空（未配置的键幂等忽略）；
//   - 同一 key 同时给新值与要求清空 → 报错；
//   - 未知 key（不在该类型 secret 属性定义内）→ 报错。
//
// 返回整体加密后的密文、明文键名清单（逗号分隔）与密文是否发生变化。
func MergeSecrets(old *entity.Resource, incoming map[string]string, clear []string, allowed map[string]bool) (cipher string, keys string, changed bool, err error) {
	oldCipher := ""
	if old != nil {
		oldCipher = old.SecretAttrs
	}
	merged, err := decodeSecrets(oldCipher)
	if err != nil {
		return "", "", false, err
	}
	clearSet := map[string]bool{}
	for _, k := range clear {
		if !allowed[k] {
			return "", "", false, newAttrErr(ErrInvalidAttr, imsg.ErrAttrUnknown, fmt.Sprintf("unknown secret attr %q", k), "key", k)
		}
		clearSet[k] = true
	}
	for k, v := range incoming {
		if !allowed[k] {
			return "", "", false, newAttrErr(ErrInvalidAttr, imsg.ErrAttrUnknown, fmt.Sprintf("unknown secret attr %q", k), "key", k)
		}
		if v == "" {
			// 留空沿用旧值
			continue
		}
		if clearSet[k] {
			return "", "", false, newAttrErr(ErrInvalidAttr, imsg.ErrSecretAttrConflict, fmt.Sprintf("secret attr %q cannot be both set and cleared", k), "key", k)
		}
		merged[k] = v
	}
	for k := range clearSet {
		delete(merged, k)
	}
	// 只保留有值的键
	for k, v := range merged {
		if v == "" {
			delete(merged, k)
		}
	}
	newCipher, err := encodeSecrets(merged)
	if err != nil {
		return "", "", false, err
	}
	keyList := make([]string, 0, len(merged))
	for k := range merged {
		keyList = append(keyList, k)
	}
	sort.Strings(keyList)
	return newCipher, strings.Join(keyList, ","), newCipher != oldCipher, nil
}

// ParseSecretKeys 解析 secret_keys 清单
func ParseSecretKeys(keys string) []string {
	if strings.TrimSpace(keys) == "" {
		return nil
	}
	parts := strings.Split(keys, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
