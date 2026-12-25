package job

import (
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

type OpsMonitorJob struct {
	healthService    service.OpsHealthService
	antiAbuseService service.OpsAntiAbuseService
}

func NewOpsMonitorJob() *OpsMonitorJob {
	return &OpsMonitorJob{}
}

func (j *OpsMonitorJob) Run() {
	j.healthService.RunFailoverCheck()
	j.antiAbuseService.RunAntiAbuseCheck()
}
