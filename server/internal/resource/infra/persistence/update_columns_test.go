package persistence

import (
	"mayfly-go/internal/resource/domain/entity"
	"reflect"
	"testing"

	"gorm.io/gorm/schema"
)

// 保存更新列与实体公开列的一致性守卫。
//
// 读取走公开列投影（新增字段自动进 SELECT），但写入是显式列清单：
// 新增公开列却忘了加进 resourceUpdateColumns 不会报错，只会让该列在保存时静默保持旧值。
// 这里按 GORM 命名策略逐字段校验，把「漏写」变成测试失败。
func TestResourceUpdateColumnsCoverEditablePublicFields(t *testing.T) {
	ns := schema.NamingStrategy{}
	cols := resourceUpdateColumns(&entity.Resource{}, true)

	// 不随保存写入的列：type/code 创建后不可变，status 只走启停接口，alive_token 只在软删时写
	skip := map[string]bool{"Type": true, "Code": true, "Status": true, "AliveToken": true}

	pub := reflect.TypeOf(entity.ResourcePublic{})
	for i := 0; i < pub.NumField(); i++ {
		f := pub.Field(i)
		if f.Anonymous || skip[f.Name] {
			continue
		}
		col := ns.ColumnName("", f.Name)
		if _, ok := cols[col]; !ok {
			t.Errorf("公开字段 %s（列 %s）未包含在保存更新列中：新增字段必须同步 resourceUpdateColumns", f.Name, col)
		}
	}

	// 嵌入的 extra 列同样必须写入
	if _, ok := cols["extra"]; !ok {
		t.Error("extra 列必须随保存写入")
	}
	// 密文列按需落库：未变化时不重写
	if _, ok := cols["secret_attrs"]; !ok {
		t.Error("secretChanged=true 时必须落 secret_attrs")
	}
	if _, ok := resourceUpdateColumns(&entity.Resource{}, false)["secret_attrs"]; ok {
		t.Error("密文未变化时不应重写 secret_attrs")
	}
}
