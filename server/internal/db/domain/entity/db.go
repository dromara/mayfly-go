package entity

import (
	"strings"

	"mayfly-go/pkg/model"
)

type Db struct {
	model.Model

	Code            string            `json:"code" gorm:"size:32;not null;index:idx_db_code"`
	Name            string            `json:"name" gorm:"size:255;not null;"`
	GetDatabaseMode DbGetDatabaseMode `json:"getDatabaseMode" gorm:"comment:库名获取方式（-1.实时获取、1.指定库名）"` // 获取数据库方式
	Database        string            `json:"database" gorm:"size:2000;"`
	Remark          string            `json:"remark" gorm:"size:255;"`
	InstanceCode    string            `json:"instanceCode" gorm:"size:32;not null;default:'';index:idx_db_instance_code"`
	AuthCertCode    string            `json:"authCertCode" gorm:"size:255;"`
}

type DbGetDatabaseMode int8

const (
	DbGetDatabaseModeAuto   DbGetDatabaseMode = -1 // 自动获取（根据凭证获取对应所有库名）
	DbGetDatabaseModeAssign DbGetDatabaseMode = 1  // 指定库名
)

// AllowsDatabase 判断资源是否允许访问指定物理库名。空库名表示资源下全部物理库。
func (d *Db) AllowsDatabase(dbName string) bool {
	if dbName == "" || d.GetDatabaseMode == DbGetDatabaseModeAuto {
		return true
	}
	for _, name := range strings.Fields(d.Database) {
		if name == dbName {
			return true
		}
	}
	return false
}
