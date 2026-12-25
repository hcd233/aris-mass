// Package main aris 客户端入口。
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"syscall"

	"github.com/hcd233/aris-mass/internal/client/agent"
	"github.com/hcd233/aris-mass/internal/client/ui"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/spf13/cobra"
)

func main() {
	// 根 context 只在入口创建：cobra 之前 Context() 为 nil，下游不得自行 context.Background()
	if cmd, err := execute(context.Background(), os.Args[firstArgument:]); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, commandMessage(cmd, err))
		os.Exit(failureExitCode)
	}
}

func commandMessage(cmd *cobra.Command, err error) string {
	if cmd.Name() == startCommand && cmd.HasParent() && cmd.Parent().Name() == agentCommand {
		return agent.NewRenderer(cmd.ErrOrStderr()).StartFailure(ui.ErrorMessage(err))
	}
	if cmd.Name() == statusCommand && !errors.Is(err, ierr.ErrValidation) {
		if json, flagErr := cmd.Flags().GetBool(jsonFlag); flagErr == nil && json {
			return statusJSONDiagnostic(err)
		}
	}
	// 更新源及其重定向被拒绝时，安全的本地校验说明在 sourceError 内层。
	if cmd.Name() == constant.ArisClientCommandUpdate && errors.Is(err, ierr.ErrValidation) {
		var validation *ierr.InternalError
		if errors.As(errors.Unwrap(err), &validation) && errors.Is(validation, ierr.ErrValidation) {
			return ui.ErrorMessage(validation)
		}
	}
	return ui.ErrorMessage(err)
}

// 保留 status --json 的机器诊断，写失败只放行标准输出的系统错误，不透传任意 cause。
func statusJSONDiagnostic(err error) string {
	switch e := err.(type) {
	case *ierr.InternalError:
		if e.Unwrap() == nil {
			return e.Error()
		}
	case *os.PathError:
		_, system := e.Err.(syscall.Errno)
		if system && e.Op == stdoutWriteOp && e.Path == os.Stdout.Name() {
			return e.Error()
		}
	}
	return statusJSONFailure
}
