package agent

import (
	"context"
	"fmt"
	"sync"

	"mayfly-go/internal/ai/agent/contributor"
	"mayfly-go/internal/ai/agent/ext"
	aiconfig "mayfly-go/internal/ai/config"
	"mayfly-go/internal/ai/memory"
	"mayfly-go/internal/ai/session"
	"mayfly-go/internal/ai/tools"
	"mayfly-go/pkg/logx"
)

// DefaultRuntime 默认运行时装配结果（进程级唯一，Build 后只读、并发共享）
//
// 这里只放「装配结构」：会话/记忆存储、贡献者注册中心、上下文管理器、checkpoint 存储。
// 模型本身不在此列 —— 它由 modelRuntime 单独持有并可整体热替换（见 model_runtime.go），
// 因此模型配置变更不会重建注册中心与存储（扩展激活、中断注册表冻结都是进程级动作，
// 重建会带来语义漂移：被禁用的扩展在中断注册表里删不掉）。
type DefaultRuntime struct {
	// ContextManager 默认上下文管理器（持有 Registry）
	ContextManager *ContextManager
	// Registry 默认贡献者注册中心（内置扩展 + 宿主扩展 + 配置裁剪后）
	Registry *contributor.Registry
	// CheckPointStore 中断恢复 checkpoint 存储（多实例部署可注入共享后端如 Redis；
	// 未显式注入时使用进程内 cache 后端，适用于单实例部署）
	CheckPointStore CheckPointStore
}

var (
	defaultRuntimeMu sync.Mutex
	defaultRuntime   *DefaultRuntime
)

// AssembleDefault 装配 AI 模块默认运行时（进程级一次性，并发安全）
//
// 统一宿主装配点（宿主经 DI 组装）：
//
//	存储 → 会话/记忆管理器 → 贡献者注册中心（内置 InstallAll + 宿主扩展
//	追加 + 配置 WithFilter 裁剪）→ ContextManager
//
// newAgent 与 GetDefaultContextManager 均依赖本函数，且工具聚合发生在
// 装配之后，消除此前「工具聚合先于装配 → 扩展以 nil 依赖装配并永久失效」
// 的初始化时序缺陷（memory / 历史扩展 / mid-turn 压缩在默认链路失效）。
//
// 装配失败不缓存结果，下次调用重试。
func AssembleDefault(ctx context.Context) (*DefaultRuntime, error) {
	defaultRuntimeMu.Lock()
	defer defaultRuntimeMu.Unlock()

	if defaultRuntime != nil {
		return defaultRuntime, nil
	}

	rt, err := assembleDefault(ctx)
	if err != nil {
		return nil, err
	}
	defaultRuntime = rt
	return rt, nil
}

func assembleDefault(ctx context.Context) (*DefaultRuntime, error) {
	agentConf := aiconfig.GetAgentConfig(ctx)

	// 会话存储（未显式注入时使用本地 JSONL 存储，目录可配置）
	var sessionStore session.Store
	var err error
	if session.DefaultSessionStore != nil {
		sessionStore = session.DefaultSessionStore
	} else {
		sessionStore, err = session.NewStoreJSONL(agentConf.SessionDir)
		if err != nil {
			return nil, fmt.Errorf("create session store: %w", err)
		}
		session.DefaultSessionStore = sessionStore
	}

	// 模型运行时：装配期预热（配置缺失 / 模型非法尽早暴露），同时拿到 Provider
	// 注入给长生命周期组件 —— 它们每轮按当前生效配置取模型，配置变更后无需重建
	if _, err := GetModelRuntime(ctx); err != nil {
		return nil, fmt.Errorf("get chat model: %w", err)
	}
	modelProvider := ModelProvider()

	// 会话管理器（摘要 + 上下文窗口）
	sessionManager := session.NewManager(sessionStore)
	summaryConfig := session.DefaultSummaryConfig()
	if llmSummarizer, ok := summaryConfig.Summarizer.(*session.LLMSummarizer); ok {
		llmSummarizer.WithModelProvider(modelProvider)
		logx.Info("model provider injected into LLM Summarizer")
	}
	sessionManager.WithSummaryConfig(summaryConfig)
	sessionManager.WithModelProvider(modelProvider)

	// 记忆存储：application 层装配时注入 DB 后端（t_ai_memory 表，多实例共享）；
	// 未装配时降级本地 JSONL 存储（目录可配置，仅适用于单实例部署/单测）
	var memoryStore memory.Store
	if memory.DefaultStore != nil {
		memoryStore = memory.DefaultStore
	} else {
		var err error
		memoryStore, err = memory.NewJSONLStore(agentConf.MemoryDir)
		if err != nil {
			return nil, fmt.Errorf("create memory store: %w", err)
		}
	}
	memoryManager := memory.NewManager(memoryStore)

	// 贡献者注册中心：内置扩展 → 宿主级扩展追加 → 配置裁剪（WithFilter 生成只读视图）
	b := contributor.NewBuilder()
	ext.InstallAll(b, ext.Deps{
		MemoryManager:  memoryManager,
		SessionManager: sessionManager,
		ModelProvider:  modelProvider,
	})
	ext.RunHostInstallers(b)
	registry := b.Build().WithFilter(agentConf.DisabledExtensionSet())

	// 装配期激活（中断扩展装载、记忆提取装配等）：发生在裁剪后，被裁剪的扩展不激活；
	// 激活后冻结中断扩展注册表 —— 运行期零变更（多实例部署下各实例清单一致）。
	// 激活失败 fail-open（记日志不阻断装配），实现方幂等，装配重试安全
	if err := registry.Activate(ctx); err != nil {
		logx.WarnfContext(ctx, "[agent] contributor activation errors: %v", err)
	}
	tools.FreezeInterruptExtensions()

	// 上下文管理器（持有注册中心，BuildMessages 经通道聚合）
	cm, err := NewContextManager(&ContextManagerConfig{
		SessionManager: sessionManager,
		ModelProvider:  modelProvider,
		Registry:       registry,
	})
	if err != nil {
		return nil, err
	}

	// 长期记忆提取由 memory_extraction 扩展在装配期激活（原副作用装配已移除）

	// checkpoint 存储（多实例部署可经 WithCheckPointStore option 注入共享后端；
	// 默认使用进程内 cache 后端，适用于单实例部署）
	checkPointStore := NewCheckPointStore()

	logx.Infof("[agent] default runtime assembled, summary=[%s], contributors=%v",
		registry.Summary(), registry.ContributorIds())
	return &DefaultRuntime{
		ContextManager:  cm,
		Registry:        registry,
		CheckPointStore: checkPointStore,
	}, nil
}

// GetDefaultContextManager 获取默认上下文管理器（并发安全，装配失败不缓存）
func GetDefaultContextManager() (*ContextManager, error) {
	rt, err := AssembleDefault(context.Background())
	if err != nil {
		return nil, err
	}
	return rt.ContextManager, nil
}

// GetDefaultRegistry 获取默认贡献者注册中心（并发安全，装配失败不缓存）
func GetDefaultRegistry() (*contributor.Registry, error) {
	rt, err := AssembleDefault(context.Background())
	if err != nil {
		return nil, err
	}
	return rt.Registry, nil
}
