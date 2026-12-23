package application

import (
	"fmt"
	"mayfly-go/internal/pkg/resmodel"
	"slices"
)

// 内置类型的身份声明（参与指纹的属性列 + 归一化器）必须与 resmodel 冻结表逐项一致。
//
// 数据迁移按冻结表写入 identity_key：运行时声明一旦分叉，存量资源保存就会误判重复或漏判
// 真重复，且只在升级后才暴露，因此这里 fail-closed 阻断启动。
//
// 两个维度都必须核对：只比属性列时，给内置类型新加一个 IdentityNormalizer 声明仍能通过
// 启动自检，却与迁移按冻结表取到的归一化器算出不同指纹。

// validateBuiltinIdentityDeclarations 逐个内置类型核对身份声明与冻结表一致。
//
// 读取全局注册表，必须在持有 registryMu 读锁的上下文里调用
func validateBuiltinIdentityDeclarations() error {
	frozenAttrs := resmodel.BuiltinIdentityAttrs(resmodel.CurrentIdentityVersion)
	frozenNormalizers := resmodel.BuiltinIdentityNormalizers(resmodel.CurrentIdentityVersion)
	for typ, attrs := range frozenAttrs {
		rt, ok := registry[typ]
		if !ok {
			// 未注册的类型由「受管类型必须全部注册」那条自检负责报错
			continue
		}
		if !slices.Equal(attrs, rt.def.IdentityAttrs) {
			return fmt.Errorf("resource type %d IdentityAttrs %v diverges from resmodel frozen builtin identity attrs %v", typ, rt.def.IdentityAttrs, attrs)
		}
		if frozenNormalizers[typ] != rt.def.IdentityNormalizer {
			return fmt.Errorf("resource type %d IdentityNormalizer %q diverges from resmodel frozen builtin identity normalizer %q", typ, rt.def.IdentityNormalizer, frozenNormalizers[typ])
		}
	}
	return nil
}
