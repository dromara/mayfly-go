package ssh

import (
	"fmt"
	"mayfly-go/cli/client"
	"mayfly-go/cli/cmd/shared"
	"mayfly-go/cli/i18n"
	"mayfly-go/cli/terminal"

	"github.com/spf13/cast"
	"github.com/spf13/cobra"
)

// Cmd SSH 连接管理父命令
var Cmd = &cobra.Command{
	Use:   "ssh",
	Short: i18n.T(i18n.MsgSshShort),
	Long:  i18n.T(i18n.MsgSshLong),
}

var listCmd = &cobra.Command{
	Use:   "list",
	Short: i18n.T(i18n.MsgSshListShort),
	Long:  i18n.T(i18n.MsgSshListLong),
	RunE: func(cmd *cobra.Command, args []string) error {
		apiClient := shared.NewClient(cmd)
		result, err := apiClient.ListMachines()
		if err := shared.HandleError(err, shared.GetServer(cmd)); err != nil {
			return shared.Fail(i18n.MsgSshListFailed, err)
		}

		if result == nil || result.Total == 0 {
			if shared.JsonOutput {
				shared.PrintJSONSuccess(map[string]interface{}{"total": 0, "list": []interface{}{}})
				return nil
			}
			terminal.PrintWarning(i18n.T(i18n.MsgSshNoResource))
			return nil
		}

		if shared.JsonOutput {
			shared.PrintJSONSuccess(result)
			return nil
		}

		var rows []terminal.TableRow
		for i, machine := range result.List {
			code := machine["code"]
			name := machine["name"]
			host := machine["host"]
			port := machine["port"]
			status := machine["status"]

			address := shared.FormatAddress(host, port)
			isOnline := status == float64(1) || status == 1
			statusText := terminal.StatusText(isOnline)

			rows = append(rows, terminal.TableRow{
				Values: []interface{}{i + 1, code, name, address, statusText},
			})
		}

		terminal.PrintTable(terminal.TableConfig{
			Headers: []string{i18n.T(i18n.MsgIndex), i18n.T(i18n.MsgCode), i18n.T(i18n.MsgName), i18n.T(i18n.MsgAddress), i18n.T(i18n.MsgStatus)},
			Widths:  []int{6, 20, 24, 28, 10},
			Tip:     i18n.T(i18n.MsgSshTableTip),
		}, rows)

		return interactiveMachineMenu(cmd, result.List)
	},
}

var statsCmd = &cobra.Command{
	Use:   "stats",
	Short: i18n.T(i18n.MsgSshStatsShort),
	Long:  i18n.T(i18n.MsgSshStatsLong),
	RunE: func(cmd *cobra.Command, args []string) error {
		machineCode, err := shared.GetCodeFromFlags(cmd, "machine")
		if err != nil {
			return shared.Fail(i18n.MsgSshStatsFailed, err)
		}
		codes := shared.GetCodesFromFlags(cmd)

		// 批量模式：--codes code1,code2
		if len(codes) > 0 {
			apiClient := shared.NewClient(cmd)
			results := make([]map[string]interface{}, 0, len(codes))
			for _, code := range codes {
				stats, err := apiClient.GetMachineStats(code)
				if err != nil {
					results = append(results, map[string]interface{}{
						"machine_code": code,
						"error":        err.Error(),
					})
					continue
				}
				stats["machine_code"] = code
				results = append(results, stats)
			}
			if shared.JsonOutput {
				shared.PrintJSONSuccess(results)
			} else {
				for _, r := range results {
					if errMsg, ok := r["error"]; ok {
						fmt.Printf("Machine %v: Error - %v\n", r["machine_code"], errMsg)
					} else {
						fmt.Printf("\n%sMachine %v%s\n", terminal.Cyan, r["machine_code"], terminal.Reset)
						renderMachineStats(r)
					}
				}
			}
			return nil
		}

		// 单个模式：--code mc_xxx
		if machineCode == "" {
			return shared.Fail(i18n.MsgSshStatsRequired, nil)
		}

		apiClient := shared.NewClient(cmd)
		stats, err := apiClient.GetMachineStats(machineCode)
		if err != nil {
			return shared.Fail(i18n.MsgSshStatsFailed, err)
		}

		if shared.JsonOutput {
			shared.PrintJSONSuccess(stats)
			return nil
		}

		fmt.Printf("\n%s%s%s\n", terminal.Cyan, i18n.T(i18n.MsgSshStatsTitle, "code", machineCode), terminal.Reset)
		fmt.Printf("%s─────────────────────────────────────────────────────────────%s\n", terminal.Cyan, terminal.Reset)
		renderMachineStats(stats)
		fmt.Println()
		return nil
	},
}

var processCmd = &cobra.Command{
	Use:   "process",
	Short: i18n.T(i18n.MsgSshProcessShort),
	Long:  i18n.T(i18n.MsgSshProcessLong),
	RunE: func(cmd *cobra.Command, args []string) error {
		machineCode, err := shared.GetCodeFromFlags(cmd, "machine")
		if err != nil {
			return shared.Fail(i18n.MsgSshProcessFailed, err)
		}
		if machineCode == "" {
			return shared.Fail(i18n.MsgSshProcessRequired, nil)
		}
		apiClient := shared.NewClient(cmd)
		processes, err := apiClient.GetMachineProcesses(machineCode)
		if err != nil {
			return shared.Fail(i18n.MsgSshProcessFailed, err)
		}

		if shared.JsonOutput {
			shared.PrintJSONSuccess(processes)
			return nil
		}

		fmt.Printf("\n%s%s%s\n", terminal.Cyan, i18n.T(i18n.MsgSshProcessTitle, "code", machineCode), terminal.Reset)
		fmt.Printf("%s─────────────────────────────────────────────────────────────%s\n", terminal.Cyan, terminal.Reset)
		renderProcessList(processes)
		fmt.Println()
		return nil
	},
}

var usersCmd = &cobra.Command{
	Use:   "users",
	Short: i18n.T(i18n.MsgSshUsersShort),
	Long:  i18n.T(i18n.MsgSshUsersLong),
	RunE: func(cmd *cobra.Command, args []string) error {
		machineCode, err := shared.GetCodeFromFlags(cmd, "machine")
		if err != nil {
			return shared.Fail(i18n.MsgSshUsersFailed, err)
		}
		if machineCode == "" {
			return shared.Fail(i18n.MsgSshUsersRequired, nil)
		}
		apiClient := shared.NewClient(cmd)
		users, err := apiClient.GetMachineUsers(machineCode)
		if err != nil {
			return shared.Fail(i18n.MsgSshUsersFailed, err)
		}

		if shared.JsonOutput {
			shared.PrintJSONSuccess(users)
			return nil
		}

		if len(users) == 0 {
			fmt.Printf("%s%s%s\n", terminal.Yellow, i18n.T(i18n.MsgSshUsersNoData), terminal.Reset)
			return nil
		}

		fmt.Printf("\n%s%s%s\n", terminal.Cyan, i18n.T(i18n.MsgSshUsersTitle, "code", machineCode), terminal.Reset)
		renderUserList(users)
		return nil
	},
}

var execCmd = &cobra.Command{
	Use:     "exec",
	Aliases: []string{"run"},
	Short:   i18n.T(i18n.MsgSshExecShort),
	Long:    i18n.T(i18n.MsgSshExecLong),
	RunE: func(cmd *cobra.Command, args []string) error {
		machineCode, err := shared.GetCodeFromFlags(cmd, "machine")
		if err != nil {
			return shared.Fail(i18n.MsgSshExecFailed, err)
		}
		if machineCode == "" {
			return shared.Fail(i18n.MsgSshExecRequired, nil)
		}
		command, _ := cmd.Flags().GetString("cmd")
		authCert, _ := cmd.Flags().GetString("auth-cert")

		apiClient := shared.NewClient(cmd)

		authCert, err = resolveAuthCert(apiClient, machineCode, authCert)
		if err != nil {
			return shared.Fail(i18n.MsgSshExecNotFound, err)
		}

		res, err := apiClient.RunMachineCmd(machineCode, authCert, command)
		if err != nil {
			return shared.Fail(i18n.MsgSshExecFailed, err)
		}

		if shared.JsonOutput {
			shared.PrintJSONSuccess(res)
			return nil
		}

		if output, ok := res["output"].(string); ok {
			fmt.Printf("\n%s%s%s\n", terminal.Cyan, i18n.T(i18n.MsgSshExecTitle, "code", machineCode), terminal.Reset)
			fmt.Printf("%s─────────────────────────────────────────────────────────────%s\n", terminal.Cyan, terminal.Reset)
			fmt.Print(output)
		}
		if errMsg, ok := res["error"].(string); ok && errMsg != "" {
			fmt.Printf("\n%s%s%s\n", terminal.Yellow, i18n.T(i18n.MsgSshExecErrLabel, "err", errMsg), terminal.Reset)
		}
		fmt.Println()
		return nil
	},
}

var connectCmd = &cobra.Command{
	Use:   "connect",
	Short: i18n.T(i18n.MsgSshConnectShort),
	Long:  i18n.T(i18n.MsgSshConnectLong),
	RunE: func(cmd *cobra.Command, args []string) error {
		machineCode, err := shared.GetCodeFromFlags(cmd, "machine")
		if err != nil {
			return shared.Fail(i18n.MsgSshConnectFailed, err)
		}
		if machineCode == "" {
			return shared.Fail(i18n.MsgSshConnectRequired, nil)
		}
		authCert, _ := cmd.Flags().GetString("auth-cert")

		server := shared.GetServer(cmd)
		token := shared.GetToken(cmd)
		apiClient := shared.NewClient(cmd)

		authCert, err = resolveAuthCert(apiClient, machineCode, authCert)
		if err != nil {
			return shared.Fail(i18n.MsgSshConnectNotFound, err)
		}

		if !shared.JsonOutput {
			fmt.Printf("\n%s%s%s\n", terminal.Green, i18n.T(i18n.MsgSshConnecting, "code", machineCode), terminal.Reset)
		}

		session := client.NewSSHSession(server, token, authCert, machineCode)
		if err := session.Start(); err != nil {
			return shared.Fail(i18n.MsgSshConnectFailed, err)
		}

		if !shared.JsonOutput {
			fmt.Printf("\n%s%s%s\n", terminal.Green, i18n.T(i18n.MsgSshConnectClosed), terminal.Reset)
		}
		return nil
	},
}

func init() {
	Cmd.GroupID = "resource"
	Cmd.AddCommand(listCmd)
	Cmd.AddCommand(statsCmd)
	Cmd.AddCommand(processCmd)
	Cmd.AddCommand(usersCmd)
	Cmd.AddCommand(execCmd)
	Cmd.AddCommand(connectCmd)

	// ssh stats/process/users 标志
	shared.AddResourceCodeFlags(statsCmd, "machine", i18n.T(i18n.MsgSshFlagStatsId))
	shared.AddResourceCodesFlags(statsCmd, i18n.T(i18n.MsgFlagIds))
	shared.AddResourceCodeFlags(processCmd, "machine", i18n.T(i18n.MsgSshFlagProcessId))
	processCmd.MarkFlagRequired(shared.FlagCode)
	shared.AddResourceCodeFlags(usersCmd, "machine", i18n.T(i18n.MsgSshFlagUsersId))
	usersCmd.MarkFlagRequired(shared.FlagCode)
	// ssh exec 标志
	shared.AddResourceCodeFlags(execCmd, "machine", i18n.T(i18n.MsgSshFlagExecId))
	execCmd.Flags().String("cmd", "", i18n.T(i18n.MsgSshFlagExecCmd))
	execCmd.Flags().String("auth-cert", "", i18n.T(i18n.MsgSshFlagExecCert))
	execCmd.MarkFlagRequired(shared.FlagCode)
	execCmd.MarkFlagRequired("cmd")
	// ssh connect 标志
	shared.AddResourceCodeFlags(connectCmd, "machine", i18n.T(i18n.MsgSshFlagConnectId))
	connectCmd.Flags().String("auth-cert", "", i18n.T(i18n.MsgSshFlagConnectCert))
	connectCmd.MarkFlagRequired(shared.FlagCode)
}

// resolveAuthCert 解析机器的授权凭证名
func resolveAuthCert(apiClient *client.ApiClient, machineCode string, authCert string) (string, error) {
	if authCert != "" {
		return authCert, nil
	}

	result, err := apiClient.ListMachines()
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T(i18n.MsgSshListFailed), err)
	}
	for _, m := range result.List {
		if cast.ToString(m["code"]) == machineCode {
			if cert := client.GetAuthCertName(m); cert != "" {
				return cert, nil
			}
			break
		}
	}
	return "", fmt.Errorf("code=%s", machineCode)
}
