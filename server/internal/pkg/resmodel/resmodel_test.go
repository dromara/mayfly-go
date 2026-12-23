package resmodel

import (
	"strings"
	"testing"
)

func TestHashIdentityStableAndNormalized(t *testing.T) {
	keys := []string{"host", "sshTunnelMachineCode"}
	h1, err := HashIdentity(3, IdentityVersion1, "", keys, []string{" A:6379 , b:6379 ", "m1"})
	if err != nil {
		t.Fatal(err)
	}
	h2, err := HashIdentity(3, IdentityVersion1, "", keys, []string{"b:6379, a:6379", "m1"})
	if err != nil {
		t.Fatal(err)
	}
	if h1 != h2 {
		t.Fatalf("host list normalization should be order/case-insensitive: %s != %s", h1, h2)
	}
	if len(h1) != 64 {
		t.Fatalf("sha256 hex length = %d", len(h1))
	}
	// 不同隧道必须得到不同身份
	h3, _ := HashIdentity(3, IdentityVersion1, "", keys, []string{"b:6379,a:6379", "m2"})
	if h3 == h1 {
		t.Fatal("tunnel must participate in identity")
	}
}

func TestHashIdentityVersionAndNormalizerValidation(t *testing.T) {
	if _, err := HashIdentity(1, 999, "", []string{"host"}, []string{"a"}); err == nil {
		t.Fatal("unknown version must fail")
	}
	if _, err := HashIdentity(1, IdentityVersion1, "nope", []string{"host"}, []string{"a"}); err == nil {
		t.Fatal("unknown normalizer must fail")
	}
	if _, err := HashIdentity(1, IdentityVersion1, "", []string{"host", "ip"}, []string{"a"}); err == nil {
		t.Fatal("mismatched attrs/values must fail")
	}
	if !KnownNormalizer(IdentityVersion1, "mongo_uri") || !KnownIdentityVersion(IdentityVersion1) {
		t.Fatal("builtin normalizers must be registered")
	}
}

// 冻结表的两个维度必须覆盖同一批内置类型：数据迁移写入与启动自检都按这两张表取值，
// 类型集合不一致就意味着某类型的指纹只被一半守卫覆盖
func TestBuiltinIdentityTablesAreConsistent(t *testing.T) {
	attrs := BuiltinIdentityAttrs(IdentityVersion1)
	if len(attrs) == 0 {
		t.Fatal("builtin identity attrs must not be empty")
	}
	normalizers := BuiltinIdentityNormalizers(IdentityVersion1)
	if len(normalizers) != len(attrs) {
		t.Fatalf("normalizers(%d) must cover exactly the same types as attrs(%d)", len(normalizers), len(attrs))
	}
	for typ, keys := range attrs {
		if len(keys) == 0 {
			t.Fatalf("type %d must declare at least one identity attr", typ)
		}
		name, ok := normalizers[typ]
		if !ok {
			t.Fatalf("type %d missing in builtin identity normalizers", typ)
		}
		if name != "" && !KnownNormalizer(IdentityVersion1, name) {
			t.Fatalf("type %d declares unknown normalizer %q", typ, name)
		}
	}
	// 未发布版本不返回任何表：调用方据此报错而不是按空表迁移
	if BuiltinIdentityAttrs(IdentityVersion1+1) != nil || BuiltinIdentityNormalizers(IdentityVersion1+1) != nil {
		t.Fatal("unknown identity version must return nil tables")
	}
}

func TestUniqHash(t *testing.T) {
	a := UniqHash(1, "env", "string", " prod ")
	b := UniqHash(1, "env", "string", "prod")
	if a != b {
		t.Fatal("uniq hash must trim value")
	}
	if a == UniqHash(2, "env", "string", "prod") {
		t.Fatal("uniq hash must include resource type")
	}
	if a == UniqHash(1, "env2", "string", "prod") {
		t.Fatal("uniq hash must include attr key")
	}
	// 数字按 decimal(24,6) 定点化：1 与 1.0 必须同哈希
	if UniqHash(1, "num", "int", "1") != UniqHash(1, "num", "int", "1.0") {
		t.Fatal("numeric uniq hash must normalize fixed point")
	}
	if NormalizeIndexValueByType("decimal", "1.5") != "1.500000" {
		t.Fatalf("decimal normalize = %q", NormalizeIndexValueByType("decimal", "1.5"))
	}
	if NormalizeIndexValueByType("bool", "true") != "1" || NormalizeIndexValueByType("bool", "false") != "0" {
		t.Fatal("bool normalize must map to 1/0")
	}
	// 字符串类型不按数字归一，01 与 1 必须保持不同
	if UniqHash(1, "code", "string", "01") == UniqHash(1, "code", "string", "1") {
		t.Fatal("string uniq hash must not collapse numeric-like strings")
	}
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	c, err := EncryptSecret("p@ss")
	if err != nil {
		t.Fatal(err)
	}
	p, err := DecryptSecret(c)
	if err != nil {
		t.Fatal(err)
	}
	if p != "p@ss" {
		t.Fatalf("round trip got %q", p)
	}
	if s, _ := EncryptSecret(""); s != "" {
		t.Fatal("empty secret must stay empty")
	}
}

func TestDefaultNormalizerKeepsSingleHostAndSemanticStrings(t *testing.T) {
	v, err := Normalize(IdentityVersion1, "", "host", "  Master=10.0.0.1:26379  ")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(v, "Master=10.0.0.1:26379") {
		t.Fatalf("single host should only be trimmed, got %q", v)
	}
	v, _ = Normalize(IdentityVersion1, "", "uri", "mongodb://u:p@h/?a=1")
	if v != "mongodb://u:p@h/?a=1" {
		t.Fatalf("non-host attrs must not be lowercased: %q", v)
	}
}
