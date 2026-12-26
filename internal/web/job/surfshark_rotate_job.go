package job

import "github.com/mhsanaei/3x-ui/v3/internal/web/service/integration"

// SurfsharkRotateJob checks periodically whether the scheduled Surfshark
// Autopilot benchmark & rotation is due and refreshes the top outbounds.
type SurfsharkRotateJob struct {
	surfsharkService integration.SurfsharkService
}

func NewSurfsharkRotateJob() *SurfsharkRotateJob {
	return &SurfsharkRotateJob{}
}

func (j *SurfsharkRotateJob) Run() {
	j.surfsharkService.CheckAndRunScheduledRotate()
}
