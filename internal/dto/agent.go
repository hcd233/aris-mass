package dto

import "github.com/hcd233/aris-mass/internal/common/agentwire"

type AgentRegisterReq struct {
	DeviceToken string                   `header:"X-Aris-Device" required:"true"`
	Body        *agentwire.RegisterInput `json:"body" required:"true"`
}

type AgentRegisterRsp struct {
	CommonRsp
	agentwire.RegisterResult
}

type AgentReportReq struct {
	DeviceToken string                 `header:"X-Aris-Device" required:"true"`
	Body        *agentwire.ReportInput `json:"body" required:"true"`
}

type AgentReportRsp struct {
	CommonRsp
	agentwire.ReportResult
}

type AgentPollReq struct {
	DeviceToken string               `header:"X-Aris-Device" required:"true"`
	Body        *agentwire.PollInput `json:"body" required:"true"`
}

type AgentPollRsp struct {
	CommonRsp
	agentwire.PollResult
}

type AgentEventReq struct {
	DeviceToken string                `header:"X-Aris-Device" required:"true"`
	Body        *agentwire.EventInput `json:"body" required:"true"`
}

type AgentEventRsp struct {
	CommonRsp
	agentwire.EventResult
}

type AgentOfflineReq struct {
	DeviceToken string                  `header:"X-Aris-Device" required:"true"`
	Body        *agentwire.OfflineInput `json:"body" required:"true"`
}

type AgentOfflineRsp struct {
	CommonRsp
	agentwire.OfflineResult
}

type AgentMachineListRsp struct {
	CommonRsp
	agentwire.MachineList
}

type AgentCatalogReq struct{ agentwire.CatalogQuery }
type AgentCatalogRsp struct {
	CommonRsp
	agentwire.CatalogPage
}

type AgentSubmitTaskReq struct {
	Body *agentwire.TaskInput `json:"body" required:"true"`
}

type AgentTaskReq struct {
	ID string `query:"id" required:"true"`
}
type AgentLatestTaskReq struct{ agentwire.Target }
type AgentStreamReq struct{ agentwire.StreamQuery }

type AgentTaskRsp struct {
	CommonRsp
	agentwire.TaskResult
}
