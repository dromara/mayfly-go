package persistence

import (
	"mayfly-go/pkg/ioc"
)

func InitIoc() {
	// 实例已并入统一资源模型（t_resource），不再有独立仓储
	ioc.Register(newDbRepo())
	ioc.Register(newDbSQLRepo())
	ioc.Register(newDbSQLExecRepo())
	ioc.Register(newDataSyncTaskRepo())
	ioc.Register(newDataSyncLogRepo())
	ioc.Register(newDbTransferTaskRepo())
	ioc.Register(newDbTransferCheckpointRepo())
	ioc.Register(newDbTransferFileRepo())
	ioc.Register(newDbTransferLogRepo())
	ioc.Register(newMaskRuleRepo())
	ioc.Register(newMaskColumnRepo())
	ioc.Register(newSchemaBaselineRepo())
	ioc.Register(newDbAiTermRepo())
	ioc.Register(newDbMetricSampleRepo())
}
