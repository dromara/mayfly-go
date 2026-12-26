package application

import (
	"context"
	accessapp "mayfly-go/internal/access/application"
	flowapp "mayfly-go/internal/flow/application"
	flowentity "mayfly-go/internal/flow/domain/entity"
	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/pkg/utils"
	"mayfly-go/internal/redis/application/dto"
	"mayfly-go/internal/redis/domain/entity"
	"mayfly-go/internal/redis/imsg"
	"mayfly-go/internal/redis/rdm"
	resourceapp "mayfly-go/internal/resource/application"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/jsonx"
	"strings"

	"github.com/redis/go-redis/v9"
	"github.com/spf13/cast"
)

// Redis redis 资源应用服务：资源的增删改查/启停/列表由资源模块统一提供，
// 本模块保留运行期能力（按 code 获取连接、命令执行与审批流程联动）。
type Redis interface {
	flowapp.FlowBizHandler

	// GetRedisConn 获取数据库连接实例（code 为资源编码）
	GetRedisConn(ctx context.Context, code string, db int) (*rdm.RedisConn, error)

	// RunCmd 执行redis命令
	RunCmd(ctx context.Context, redisConn *rdm.RedisConn, cmdParam *dto.RunCmd) (any, error)

	// CheckCmdFlow 按已绑定流程定义的触发策略判定该命令能否直接执行：命令名与完整命令文本作为策略字段，
	// 所有会改动 redis 数据的入口（控制台命令、类型化数据操作）都必须先过这道校验。
	//
	// ack 由**调用入口**声明：命令控制台与 key 面板是两个不同的入口，谁能弹确认在这里各写各的
	//（数据库侧相反——同一个 exec-sql 端点既服务单条也服务批量选区，只有客户端知道这次是不是一批，
	// 所以那边改由请求声明）。提醒命中时命令尚未执行，此刻转审批才是「只执行一次」；
	// 不能追问的入口保持「不阻断、只回显」
	CheckCmdFlow(ctx context.Context, redisConn *rdm.RedisConn, cmdArgs []any, ack WarnAck) error

	// TriggerProcdefOf / CheckCmdTrigger 是给批量命令的两段式入口：先解析一次流程定义，再逐条判定
	TriggerProcdefOf(ctx context.Context, redisConn *rdm.RedisConn) (*flowentity.Procdef, error)
	CheckCmdTrigger(ctx context.Context, procdef *flowentity.Procdef, cmdArgs []any, ack WarnAck) error
}

// WarnAck 「仅提醒」命中的处理方式，由每个操作入口显式声明，不从请求形状推断
// （曾按「一条请求=单条执行」推断，而前端批量是逐条发请求的，结果批量一条都没执行）。
// Ask = 该入口能否弹确认框（取决于有没有操作者在等这次结果）；
// Acknowledged = 操作者已经选过「直接执行」
// WarnAckMode 「仅提醒」命中时该入口的处置能力：能不能问，以及问完之后有没有路可走
type WarnAckMode int

const (
	// WarnNoAsk 无法弹确认（结果会被广播给所有客户端，或没人在界面上等这次操作）：只回显不阻断
	WarnNoAsk WarnAckMode = iota
	// WarnAskTicketable 能弹确认，且拦截处可以就地转工单审批（命令控制台）
	WarnAskTicketable
	// WarnAskDirect 能弹确认，但该入口没有提单表单（key 面板的类型化操作）
	WarnAskDirect
)

type WarnAck struct {
	Mode         WarnAckMode
	Acknowledged bool
}

// askable 该入口是否需要操作者先确认
func (a WarnAck) askable() bool { return a.Mode != WarnNoAsk }

// warnNoAsk 不弹确认的入口：提醒只回显/落日志、不阻断。
// 用于结果会被广播给所有客户端、或没有人在界面上等这次操作的路径（如订阅 key 变更后的批量处理）
var warnNoAsk = WarnAck{}

// WarnAckOf 能弹确认，且该入口给得出提单（命令控制台的一键提单、key 面板读内容的「申请查看」）
func WarnAckOf(acknowledged bool) WarnAck {
	return WarnAck{Mode: WarnAskTicketable, Acknowledged: acknowledged}
}

// WarnAckDirectOf key 面板的类型化写操作：能弹确认，但没有提单表单，话术要另配
func WarnAckDirectOf(acknowledged bool) WarnAck {
	return WarnAck{Mode: WarnAskDirect, Acknowledged: acknowledged}
}

var _ Redis = (*redisAppImpl)(nil)

type redisAppImpl struct {
	resourceApp         resourceapp.Resource    `inject:"T"`
	tagApp              tagapp.TagTreeReader    `inject:"T"`
	accessApp           accessapp.Access        `inject:"T"`
	procdefApp          flowapp.Procdef         `inject:"T"`
	resourceAuthCertApp tagapp.ResourceAuthCert `inject:"T"`
}

// GetRedisConn 按资源 code 获取连接（含数据权限校验与连接配置指纹）。
func (r *redisAppImpl) GetRedisConn(ctx context.Context, code string, db int) (*rdm.RedisConn, error) {
	// 连接层统一进行数据权限校验，避免各操作接口遗漏鉴权
	if err := r.accessApp.CheckByCode(ctx, consts.ResourceTypeRedis, code); err != nil {
		return nil, err
	}
	snap, err := r.resourceApp.GetSnapshotByCode(ctx, consts.ResourceTypeRedis, code)
	if err != nil {
		return nil, err
	}
	authCert, err := r.resourceAuthCertApp.GetResourceAuthCert(ctx, tagentity.TagTypeRedis, code)
	if err != nil {
		return nil, err
	}
	re, err := entity.NewRedis(snap)
	if err != nil {
		return nil, err
	}
	fp := resourceapp.Fingerprint(snap, authCert)
	codePaths, err := r.tagApp.ListTagPathByTypeAndCode(ctx, consts.ResourceTypeRedis, code)
	if err != nil {
		return nil, err
	}
	return rdm.GetRedisConn(ctx, code, fp, db, func() (*rdm.RedisInfo, error) {
		return re.ToRedisInfo(db, authCert, fp, codePaths...), nil
	})
}

func (r *redisAppImpl) RunCmd(ctx context.Context, redisConn *rdm.RedisConn, cmdParam *dto.RunCmd) (any, error) {
	if redisConn == nil {
		return nil, errorx.NewBiz("redis connection not exist")
	}

	if err := r.CheckCmdFlow(ctx, redisConn, cmdParam.Cmd, WarnAckOf(cmdParam.AckWarn)); err != nil {
		return nil, err
	}

	res, err := redisConn.RunCmd(ctx, cmdParam.Cmd...)
	// 获取的key不存在，不报错
	if err == redis.Nil {
		return nil, nil
	}
	return res, err
}

// CheckCmdFlow 判定单条命令能否直接执行：解析流程定义 + 求值，给「一次只发一条命令」的入口用
func (r *redisAppImpl) CheckCmdFlow(ctx context.Context, redisConn *rdm.RedisConn, cmdArgs []any, ack WarnAck) error {
	if redisConn == nil {
		return errorx.NewBiz("redis connection not exist")
	}
	procdef, err := r.TriggerProcdefOf(ctx, redisConn)
	if err != nil {
		return err
	}
	return r.CheckCmdTrigger(ctx, procdef, cmdArgs, ack)
}

// TriggerProcdefOf 该连接生效的流程定义（未绑定流程时返回 nil）。
//
// 同一连接上的多条命令解析结果相同，所以批量入口只需解析一次；
// 每条命令都解析等于每条命令多查两趟库（曾经如此：key 面板一次改十几个 key 就是二十几趟查询）
func (r *redisAppImpl) TriggerProcdefOf(ctx context.Context, redisConn *rdm.RedisConn) (*flowentity.Procdef, error) {
	if redisConn == nil {
		return nil, nil
	}
	return r.procdefApp.GetProcdefByCodePath(ctx, redisConn.Info.CodePath...)
}

// CheckCmdTrigger 用已解析好的流程定义判定单条命令，与 CheckCmdFlow 同一套判定口径，只是省掉重复解析
func (r *redisAppImpl) CheckCmdTrigger(ctx context.Context, procdef *flowentity.Procdef, cmdArgs []any, ack WarnAck) error {
	if len(cmdArgs) == 0 {
		return errorx.NewBiz("redis cmd cannot be empty")
	}
	if procdef == nil {
		return nil
	}
	return r.checkCmdTrigger(ctx, procdef, cast.ToString(cmdArgs[0]), redisCmdText(cmdArgs), ack)
}

type FlowRedisRunCmdBizForm struct {
	Code string `json:"code"` // redis 资源 code（迁移已将历史工单 biz_form 的 id 改写为 code）
	Db   int    `json:"db"`   // redis db
	Cmd  string `json:"cmd"`  // redis cmd
}

func (r *redisAppImpl) FlowBizHandle(ctx context.Context, bizHandleParam *flowapp.BizHandleParam) (any, error) {
	procinst := bizHandleParam.Procinst
	bizKey := procinst.BizKey
	procinstStatus := procinst.Status

	logx.Debugf("RedisRunWriteCmd FlowBizHandle -> bizKey: %s, procinstStatus: %s", bizKey, flowentity.ProcinstStatusEnum.GetDesc(procinstStatus))
	// 流程非完成状态，不处理
	if procinstStatus != flowentity.ProcinstStatusCompleted {
		return nil, nil
	}

	runCmdParam, err := jsonx.ToByStr[FlowRedisRunCmdBizForm](procinst.BizForm)
	if err != nil {
		return nil, errorx.NewBizf("failed to parse the business form information: %s", err.Error())
	}

	// 回放以工单发起人身份执行：审批人未必有这台实例的运维权限，用审批人身份会在鉴权处失败，
	// 留下「审批通过却执行失败」的结果；执行归属也应记在发起人身上
	ctx = flowapp.BizOperatorContext(ctx, bizHandleParam)

	redisConn, err := r.GetRedisConn(ctx, runCmdParam.Code, runCmdParam.Db)
	if err != nil {
		return nil, err
	}

	handleRes := make([]map[string]any, 0)
	hasErr := false

	if err := utils.SplitStmts(strings.NewReader(runCmdParam.Cmd), ';', func(stmt string) error {
		cmd := strings.TrimSpace(stmt)
		runRes := collx.Kvs("cmd", cmd)
		if res, err := redisConn.RunCmd(ctx, collx.ArrayMap[string, any](parseRedisCommand(cmd), func(val string) any { return val })...); err != nil {
			runRes["res"] = err.Error()
			hasErr = true
		} else {
			runRes["res"] = res
		}
		handleRes = append(handleRes, runRes)
		return nil
	}); err != nil {
		return nil, err
	}

	if hasErr {
		return handleRes, errorx.NewBizI(ctx, imsg.ErrHasRunFailCmd)
	}
	return handleRes, nil
}

// parseRedisCommand 解析 Redis 命令字符串到数组
func parseRedisCommand(commandStr string) []string {
	var args []string
	inSingleQuote := false
	inDoubleQuote := false
	currentArg := ""

	for _, char := range commandStr {
		switch char {
		case '\'':
			if !inDoubleQuote && !inSingleQuote {
				inSingleQuote = true
			} else if inSingleQuote && !inDoubleQuote {
				inSingleQuote = false
				args = append(args, strings.TrimSpace(currentArg))
				currentArg = ""
			}
		case '"':
			if !inSingleQuote && !inDoubleQuote {
				inDoubleQuote = true
			} else if !inSingleQuote && inDoubleQuote {
				inDoubleQuote = false
				args = append(args, strings.TrimSpace(currentArg))
				currentArg = ""
			}
		case ' ':
			if !inSingleQuote && !inDoubleQuote {
				if strings.TrimSpace(currentArg) != "" {
					args = append(args, strings.TrimSpace(currentArg))
					currentArg = ""
				}
			} else {
				currentArg += string(char)
			}
		default:
			currentArg += string(char)
		}
	}

	if strings.TrimSpace(currentArg) != "" {
		args = append(args, strings.TrimSpace(currentArg))
	}

	return args
}
