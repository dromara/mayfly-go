package main

import (
	"flag"
	"fmt"
	_ "mayfly-go/internal/access/init"
	_ "mayfly-go/internal/agentops/init"
	_ "mayfly-go/internal/ai/init"
	_ "mayfly-go/internal/alert/init"
	_ "mayfly-go/internal/auth/init"
	_ "mayfly-go/internal/common/init"
	_ "mayfly-go/internal/db/init"
	_ "mayfly-go/internal/docker/init"
	_ "mayfly-go/internal/es/init"
	_ "mayfly-go/internal/file/init"
	_ "mayfly-go/internal/flow/init"
	_ "mayfly-go/internal/label/init"
	_ "mayfly-go/internal/machine/init"
	_ "mayfly-go/internal/milvus/init"
	_ "mayfly-go/internal/mongo/init"
	_ "mayfly-go/internal/mq/init"
	_ "mayfly-go/internal/msg/init"
	"mayfly-go/internal/pkg/config"
	_ "mayfly-go/internal/redis/init"
	"mayfly-go/internal/resource/application"
	_ "mayfly-go/internal/resource/init"
	_ "mayfly-go/internal/sys/init"
	_ "mayfly-go/internal/tag/init"
	"mayfly-go/migration"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/starter"
	"mayfly-go/static"
	"net/http"
	_ "net/http/pprof"
	"os"
	"runtime/debug"

	sysapp "mayfly-go/internal/sys/application"

	"gorm.io/gorm"
)

func main() {
	// CLI 解析属 main 的职责，配置包只收路径（可单测、可重入）
	configFilePath := flag.String("e", "./config.yml", "配置文件路径，默认为当前工作目录")
	flag.Parse()
	// 初始化config.yml配置文件映射信息或使用环境变量
	config, err := config.Init(*configFilePath)
	if err != nil {
		logx.Panicf("config init failed: %v", err)
	}
	printBanner()

	// 资源注册表启动自检：所有可统一管理的资源类型必须已注册（缺失即拒绝启动，避免带病运行）
	if err := application.ValidateStartup(); err != nil {
		logx.Panicf("resource registry self-check failed: %v", err)
	}

	go func() {
		// pprof 只是调试辅助：绑定失败（如端口被占）只记日志，绝不能 os.Exit 杀掉主服务；
		// 收敛到回环地址，避免堆/命令行/goroutine 信息随 DefaultServeMux 暴露到全部网卡
		if err := http.ListenAndServe("127.0.0.1:6060", nil); err != nil {
			logx.Errorf("pprof server failed: %v", err)
		}
	}()

	if err = starter.Run(config.Conf,
		starter.WithOnDbReady(func(db *gorm.DB) error {
			// 数据库升级操作
			return migration.RunMigrations(db)
		}),
		starter.WithLogSaver(func() req.SaveLogFunc {
			// 日志保存
			return sysapp.GetSyslogApp().SaveFromReq
		}),
		starter.WithStaticRouter(static.Router()),
		// 依赖注入完成后、对外服务前：输出资源装配摘要（内置类型在包 init 已注册）
		starter.WithOnBeforeStart(application.LogRegistrySummary),
	); err != nil {
		logx.Panicf("starter server failed: %v", err)
	}
}

func printBanner() {
	buildInfo, _ := debug.ReadBuildInfo()
	logx.Print(fmt.Sprintf(`
                        __ _
 _ __ ___   __ _ _   _ / _| |_   _        __ _  ___
| '_ ' _ \ / _' | | | | |_| | | | |_____ / _' |/ _ \
| | | | | | (_| | |_| |  _| | |_| |_____| (_| | (_) |   version: %s | go_version: %s | pid: %d
|_| |_| |_|\__,_|\__, |_| |_|\__, |      \__, |\___/
                 |___/       |___/       |___/       `, config.Version, buildInfo.GoVersion, os.Getpid()))
}
