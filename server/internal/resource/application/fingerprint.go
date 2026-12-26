package application

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mayfly-go/internal/resource/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"sort"
	"strconv"
)

// Fingerprint 计算资源的连接配置指纹：仅包含真正影响建连的字段与凭证指纹。
//
// 与名称、备注、自定义属性（extra.custom）解耦：修改这些内容不改变指纹，
// 连接池/隧道池按 (type, code, fingerprint) 组键时不会重建已有连接；
// 连接字段（variant/host/port/sshTunnelMachineCode/内置 extra）、敏感属性密文或凭证变化
// 才改变指纹（口令类 secret 直接参与建连，如机器 SOCKS5 代理口令）。
func Fingerprint(snap *entity.ResourceSnapshot, certs ...*tagentity.ResourceAuthCert) string {
	if snap == nil {
		return ""
	}
	h := sha256.New()
	write := func(v string) {
		// hash.Hash.Write 按接口约定永不返回错误（sha256 摘要恒返回 len(v), nil）
		_, _ = h.Write([]byte(v))
		_, _ = h.Write([]byte{0})
	}
	// writeJSON 按键稳定序列化单个 extra 值；Marshal 失败时写入类型标记而非静默当空串，
	// 避免不同非法值产生相同指纹（正常 extra 来自 JSON，不会走到该分支）
	writeJSON := func(v any) {
		b, err := json.Marshal(v)
		if err != nil {
			write("!invalid:" + fmt.Sprintf("%T", v))
			return
		}
		write(string(b))
	}
	writeExtra := func(extra map[string]any, skipCustom bool) {
		keys := make([]string, 0, len(extra))
		for k := range extra {
			if skipCustom && k == entity.ExtraCustomKey {
				continue
			}
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			write(k)
			writeJSON(extra[k])
		}
	}

	write(strconv.Itoa(int(snap.Type)))
	write(snap.Variant)
	write(snap.Host)
	write(strconv.Itoa(snap.Port))
	write(snap.SshTunnelMachineCode)
	// 敏感属性密文摘要：整体密文列任一 secret 值变化即改变指纹（摘要单向，不回显明文）
	write(snap.SecretHash)
	// 内置 extra 按键排序后稳定序列化（不含 custom）
	writeExtra(snap.Extra, true)
	// 凭证指纹：名称 + 用户名 + 密文 + 密文类型 + 扩展字段（按名称排序，与提交顺序无关）
	if len(certs) > 0 {
		sorted := make([]*tagentity.ResourceAuthCert, 0, len(certs))
		for _, c := range certs {
			if c != nil {
				sorted = append(sorted, c)
			}
		}
		sort.SliceStable(sorted, func(i, j int) bool {
			if sorted[i].Code != sorted[j].Code {
				return sorted[i].Code < sorted[j].Code
			}
			return sorted[i].Username < sorted[j].Username
		})
		for _, c := range sorted {
			write(c.Code)
			write(c.Username)
			write(c.Ciphertext)
			write(strconv.Itoa(int(c.CiphertextType)))
			// 扩展字段（私钥口令、哨兵节点口令等）整体参与指纹：按键排序稳定序列化，
			// 新增敏感扩展字段无需改核心
			writeExtra(c.Extra, false)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}
