package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/hcd233/aris-mass/internal/client/agent"
	"github.com/hcd233/aris-mass/internal/client/ui"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/spf13/cobra"
)

func newAgentCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "agent", Short: "管理本机 Agent"}
	cmd.AddCommand(
		&cobra.Command{Use: "start", Short: "启动后台 Agent 并连接当前账号", Args: cobra.NoArgs, RunE: startAgent},
		&cobra.Command{Use: "status", Short: "查看本机 Agent 与服务端连接状态", Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				status, err := agent.ReadStatus(cmd.Context())
				if err != nil {
					return err
				}
				showAgentStatus(cmd, status)
				return nil
			}},
		&cobra.Command{Use: "stop", Short: "中止本机 Agent 的任务并下线", Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				if err := agent.Stop(cmd.Context()); err != nil {
					return err
				}
				ui.PrintLines(cmd.OutOrStdout(), "本机 Agent 已停止")
				return nil
			}},
	)
	return cmd
}

func startAgent(cmd *cobra.Command, _ []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	status, err := agent.StartWithNotice(cmd.Context(), cwd, version, func(origin string) {
		ui.PrintLines(out,
			"将连接到 "+origin+"。",
			"当前账号可以查看本机 Codex、Pi 的工作目录、模型和会话标题，发起任务、改名或归档。",
			"设备在线时可读取对话、公开思考和工具输入输出。任务内容会在服务端保留，供在线时短期回放。",
			"任务会使用你已授予工具的权限，可能读取或修改本机文件。关闭终端后仍会运行。执行 aris agent stop 可停止。",
		)
	})
	if err != nil {
		return err
	}
	if status.Host == "" {
		showAgentStatus(cmd, status)
		return nil
	}
	tools := []string{}
	if status.Codex.Status != enum.AgentStatusMissing {
		tools = append(tools, "Codex")
	}
	if status.Pi.Status != enum.AgentStatusMissing {
		tools = append(tools, "Pi")
	}
	summary := "未发现支持的工具，将定期重新检查"
	if len(tools) > 0 {
		summary = "正在同步 " + strings.Join(tools, "、")
	}
	ui.PrintLines(out, fmt.Sprintf("已连接 %s · %s", status.Name, summary))
	return nil
}

func showAgentStatus(cmd *cobra.Command, status agent.Status) {
	out := cmd.OutOrStdout()
	switch {
	case status.BootID == "":
		ui.PrintLines(out, "本机 Agent 已停止")
		return
	case status.PID == 0:
		ui.PrintLines(out, "本机 Agent 正在注册")
		return
	}
	connection := "正在重连"
	if status.Connected {
		connection = "已连接"
	}
	syncTime := "尚未上报"
	if !status.LastSync.IsZero() {
		syncTime = status.LastSync.Format(time.RFC3339)
	}
	ui.PrintLines(out,
		fmt.Sprintf("本机 Agent 运行中 · PID %d · %s", status.PID, status.Version),
		"启动目录 "+status.CWD,
		"服务端 "+connection+" · 最近心跳 "+status.LastHeartbeat.Format(time.RFC3339),
		"最近清单同步 "+syncTime,
		toolSummary("Codex", status.Codex), toolSummary("Pi", status.Pi),
		fmt.Sprintf("活动任务 %d", status.Active),
	)
	if status.LastIssue != "" {
		ui.PrintLines(out, "最近任务异常 "+status.LastIssue)
	}
}

func toolSummary(name string, tool agent.ToolStatus) string {
	label := "同步中"
	switch tool.Status {
	case enum.AgentStatusMissing:
		label = "未发现"
	case enum.AgentStatusDegraded:
		label = "扫描异常"
	case enum.AgentStatusReady:
		label = "可用"
	}
	return fmt.Sprintf(
		"%s %s · 目录 %d · 会话 %d · 跳过 %d",
		name, label, tool.Workspaces, tool.Sessions, tool.Skipped,
	)
}
