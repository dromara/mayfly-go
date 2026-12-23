package application

import (
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/pkg/resmodel"
	"strings"
	"testing"
)

// 内置类型身份声明与 resmodel 冻结表分叉必须在启动自检就被拦下：数据迁移按冻结表写入
// identity_key，运行时用另一套属性列或另一个归一化器就会把存量资源算成不同指纹——
// 保存时对旧数据误判重复、或漏判真重复，且只在升级后才暴露。

// builtinTypeDef 构造一个与冻结表口径一致的内置类型声明（测试在此之上做单点变异）
func builtinTypeDef(typ int8) TypeDef {
	return TypeDef{
		Type:          typ,
		ModelVersion:  1,
		Label:         "tag.machine",
		CodePrefix:    "machine_",
		IdentityAttrs: resmodel.BuiltinIdentityAttrs(resmodel.CurrentIdentityVersion)[typ],
		Perm:          Perm{Save: "resource:machine:save", Delete: "resource:machine:del"},
	}
}

// resetWithBuiltinType 只注册一个内置类型（其余受管类型缺失不影响身份比对：
// validateBuiltinIdentityDeclarations 对未注册类型直接跳过）
func resetWithBuiltinType(t *testing.T, def TypeDef) {
	t.Helper()
	resetRegistryForTest()
	t.Cleanup(resetRegistryForTest)
	registry[def.Type] = &typeRuntime{def: def}
}

func TestValidateBuiltinIdentityAttrsDivergence(t *testing.T) {
	resetWithBuiltinType(t, builtinTypeDef(consts.ResourceTypeMachine))
	if err := validateBuiltinIdentityDeclarations(); err != nil {
		t.Fatalf("consistent declaration must pass, got %v", err)
	}

	// 漏掉隧道机器列：同主机同端口的直连与经隧道机器会被判成同一身份
	def := builtinTypeDef(consts.ResourceTypeMachine)
	def.IdentityAttrs = []string{resmodel.AttrKeyHost, resmodel.AttrKeyPort}
	resetWithBuiltinType(t, def)
	err := validateBuiltinIdentityDeclarations()
	if err == nil || !strings.Contains(err.Error(), "IdentityAttrs") {
		t.Fatalf("attrs divergence must be reported, got %v", err)
	}
}

func TestValidateBuiltinIdentityNormalizerDivergence(t *testing.T) {
	// 给内置类型新加归一化器声明：属性列仍与冻结表一致，只有归一化列分叉
	def := builtinTypeDef(consts.ResourceTypeMachine)
	def.IdentityNormalizer = "host_list"
	resetWithBuiltinType(t, def)
	err := validateBuiltinIdentityDeclarations()
	if err == nil || !strings.Contains(err.Error(), "IdentityNormalizer") {
		t.Fatalf("normalizer divergence must be reported, got %v", err)
	}
}
