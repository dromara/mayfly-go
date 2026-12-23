package entity

import (
	"mayfly-go/pkg/model"
)

// DbSQL 用户保存的数据库sql
type DbSQL struct {
	model.Model

	DbCode string `json:"dbCode" gorm:"size:32;not null;index:idx_db_sql_code"`
	Db     string `json:"db" gorm:"size:100;not null;"`
	Type   int    `json:"type" gorm:"not null;"` // 类型
	SQL    string `json:"sql" gorm:"column:sql;size:16777217;comment:sql语句"`
	Name   string `json:"name" gorm:"size:255;not null;comment:sql模板名"`
}
