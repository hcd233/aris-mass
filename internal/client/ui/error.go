package ui

import (
	"cmp"
	"strings"

	"github.com/hcd233/aris-mass/internal/client/api"
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// ErrorMessage 仅展示最外层的本地提示。不穿透请求错误去读取机读诊断，也不回显底层原因。
func ErrorMessage(err error) string {
	message := safeErrorMessage(err)
	if id := api.TraceID(err); id != noDetail {
		return message + traceIDPrefix + id
	}
	return message
}

func safeErrorMessage(err error) string {
	fallback := i18n.Text(commandFailedEN, commandFailedZH)
	switch e := err.(type) {
	case *api.RequestError:
		return cmp.Or(e.Error(), fallback)
	case *ierr.InternalError:
		// ierr 只公开“类别: 上下文: 原因”，按完整后缀去掉原因，保留上下文本身的冒号。
		message := e.Error()
		if cause := e.Unwrap(); cause != nil {
			summary, ok := strings.CutSuffix(message, errorSeparator+cause.Error())
			if !ok {
				return fallback
			}
			message = summary
		}
		_, detail, _ := strings.Cut(message, errorSeparator)
		return cmp.Or(detail, fallback)
	default:
		return fallback
	}
}
