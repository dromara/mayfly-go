package entity

import (
	"time"
)

type AuthCertQuery struct {
	Id         uint64 `json:"id" form:"id"`
	Name       string `json:"name" form:"name"`
	AuthMethod string `json:"authMethod" form:"authMethod"`
}

type MachineTermOpQuery struct {
	StartCreateTime *time.Time
}
