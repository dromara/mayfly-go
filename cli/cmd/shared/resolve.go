package shared

import (
	"fmt"
	"mayfly-go/cli/client"
	"mayfly-go/cli/i18n"
	"strings"

	"github.com/spf13/cast"
	"github.com/spf13/cobra"
)

// FlagCode 资源编码（统一资源模型的唯一对外标识）
const FlagCode = "code"

const (
	// flagID / flagIDs 是旧脚本的隐藏兼容别名：仅把旧标志名映射到资源编码，不再接受数字 id。
	flagID  = "id"
	flagIDs = "ids"
)

// --- 资源注册表 ---

// resourceResolver 描述一种可通过名称解析资源编码的资源
type resourceResolver struct {
	listFn func(c *client.ApiClient) ([]map[string]interface{}, error)
}

// resourceRegistry 资源类型 → 列表解析器映射（列表接口统一走 /resources 或数据库列表接口，记录以 code 标识）
var resourceRegistry = map[string]resourceResolver{
	"machine": {listFn: func(c *client.ApiClient) ([]map[string]interface{}, error) {
		pr, err := c.ListMachines()
		if err != nil {
			return nil, err
		}
		return pr.List, nil
	}},
	"db": {listFn: func(c *client.ApiClient) ([]map[string]interface{}, error) {
		pr, err := c.ListDbs()
		if err != nil {
			return nil, err
		}
		return pr.List, nil
	}},
	"redis": {listFn: func(c *client.ApiClient) ([]map[string]interface{}, error) {
		pr, err := c.ListRedis()
		if err != nil {
			return nil, err
		}
		return pr.List, nil
	}},
	"mongo": {listFn: func(c *client.ApiClient) ([]map[string]interface{}, error) {
		pr, err := c.ListMongo()
		if err != nil {
			return nil, err
		}
		return pr.List, nil
	}},
}

// ResolveCodeByName 通过资源编码或名称解析资源编码（支持 machine/db/redis/mongo）
func ResolveCodeByName(cmd *cobra.Command, resourceType, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", nil
	}

	resolver, ok := resourceRegistry[resourceType]
	if !ok {
		return "", fmt.Errorf("%s", i18n.T(i18n.MsgResolveUnsupported, "type", resourceType))
	}

	apiClient := NewClient(cmd)
	items, err := resolver.listFn(apiClient)
	if err != nil {
		return "", err
	}

	// 精确匹配编码或名称
	var matched []map[string]interface{}
	for _, item := range items {
		if cast.ToString(item["code"]) == name || cast.ToString(item["name"]) == name {
			matched = append(matched, item)
		}
	}

	// 模糊匹配名称（唯一时才使用）
	if len(matched) == 0 {
		for _, item := range items {
			if strings.Contains(cast.ToString(item["name"]), name) {
				matched = append(matched, item)
			}
		}
	}

	if len(matched) == 0 {
		return "", fmt.Errorf("%s", i18n.T(i18n.MsgResolveNotFound, "type", resourceType, "name", name))
	}
	if len(matched) > 1 {
		return "", fmt.Errorf("%s", i18n.T(i18n.MsgResolveMultiple, "type", resourceType, "name", name))
	}

	code := cast.ToString(matched[0]["code"])
	if code == "" {
		return "", fmt.Errorf("%s", i18n.T(i18n.MsgResolveCannotParse, "type", resourceType))
	}
	return code, nil
}

// registerCodeCompletion 为指定标志注册智能补全（编码 → 名称）
func registerCodeCompletion(cmd *cobra.Command, flag, resourceType string) {
	_ = cmd.RegisterFlagCompletionFunc(flag, func(c *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		resolver, ok := resourceRegistry[resourceType]
		if !ok {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}

		apiClient := NewClient(c)
		items, err := resolver.listFn(apiClient)
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}

		var completions []string
		lowerToComplete := strings.ToLower(toComplete)
		for _, item := range items {
			code := cast.ToString(item["code"])
			name := cast.ToString(item["name"])
			if code == "" {
				continue
			}
			if toComplete == "" || strings.HasPrefix(code, toComplete) || strings.Contains(strings.ToLower(name), lowerToComplete) {
				completions = append(completions, fmt.Sprintf("%s\t%s (%s)", code, name, resourceType))
			}
		}
		return completions, cobra.ShellCompDirectiveNoFileComp
	})
}

// AddResourceCodeFlags 为命令添加资源编码标志 --code（隐藏兼容别名 --id），并注册按名称模糊匹配的动态补全。
// 两个标志共享同一取值变量，--id 的值同样按资源编码解析。
func AddResourceCodeFlags(cmd *cobra.Command, resourceType, usage string) {
	var code string
	cmd.Flags().StringVar(&code, FlagCode, "", usage)
	cmd.Flags().StringVar(&code, flagID, "", usage)
	_ = cmd.Flags().MarkHidden(flagID)
	registerCodeCompletion(cmd, FlagCode, resourceType)
	registerCodeCompletion(cmd, flagID, resourceType)
}

// MarkResourceCodeRequired 要求命令至少提供 --code 或隐藏兼容别名 --id 之一。
func MarkResourceCodeRequired(cmd *cobra.Command) {
	cmd.MarkFlagsOneRequired(FlagCode, flagID)
}

// AddResourceCodesFlags 为支持批量操作命令添加多个资源编码标志 --codes（逗号分隔，隐藏兼容别名 --ids）。
func AddResourceCodesFlags(cmd *cobra.Command, usage string) {
	var codes string
	cmd.Flags().StringVar(&codes, "codes", "", usage)
	cmd.Flags().StringVar(&codes, flagIDs, "", usage)
	_ = cmd.Flags().MarkHidden(flagIDs)
}

// HasResourceCodeFlag 判断命令是否显式指定了资源编码（含隐藏兼容别名 --id）
func HasResourceCodeFlag(cmd *cobra.Command) bool {
	return flagChanged(cmd, FlagCode) || flagChanged(cmd, flagID)
}

func flagChanged(cmd *cobra.Command, name string) bool {
	f := cmd.Flags().Lookup(name)
	return f != nil && f.Changed
}

// GetCodeFromFlags 从 --code（含隐藏别名 --id）/ --name 标志解析资源编码：
// --code 优先；未给则用 --name 通过列表接口按名称解析编码。
func GetCodeFromFlags(cmd *cobra.Command, resourceType string) (string, error) {
	var code string
	if HasResourceCodeFlag(cmd) {
		// --code 与 --id 共享同一取值变量，任一标志被设置都能从 FlagCode 读回最终值。
		code, _ = cmd.Flags().GetString(FlagCode)
	}
	if code = strings.TrimSpace(code); code != "" {
		return code, nil
	}

	if cmd.Flags().Lookup("name") != nil && cmd.Flags().Changed("name") {
		name, _ := cmd.Flags().GetString("name")
		if strings.TrimSpace(name) != "" {
			return ResolveCodeByName(cmd, resourceType, name)
		}
	}

	return "", nil
}

// AddNameFlag 为命令添加 --name 标志
func AddNameFlag(cmd *cobra.Command, usage string) {
	cmd.Flags().String("name", "", usage)
}

// ParseCodes 解析逗号分隔的资源编码字符串
func ParseCodes(codesStr string) []string {
	if codesStr == "" {
		return nil
	}
	parts := strings.Split(codesStr, ",")
	codes := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		codes = append(codes, p)
	}
	return codes
}

// GetCodesFromFlags 从 --codes（含隐藏兼容别名 --ids）标志获取多个资源编码。
func GetCodesFromFlags(cmd *cobra.Command) []string {
	if cmd.Flags().Lookup("codes") == nil {
		return nil
	}
	if !flagChanged(cmd, "codes") && !flagChanged(cmd, flagIDs) {
		return nil
	}
	v, _ := cmd.Flags().GetString("codes")
	return ParseCodes(strings.TrimSpace(v))
}

// Pagination 分页参数
type Pagination struct {
	Page     int
	PageSize int
}

// GetPagination 从命令标志获取分页参数
func GetPagination(cmd *cobra.Command) Pagination {
	page, _ := cmd.Flags().GetInt("page")
	pageSize, _ := cmd.Flags().GetInt("page-size")
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return Pagination{Page: page, PageSize: pageSize}
}

// AddPaginationFlags 为命令添加统一的分页标志
func AddPaginationFlags(cmd *cobra.Command) {
	cmd.Flags().Int("page", 1, i18n.T(i18n.MsgFlagPage))
	cmd.Flags().Int("page-size", 20, i18n.T(i18n.MsgFlagPageSize))
}
