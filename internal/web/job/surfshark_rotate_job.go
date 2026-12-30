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

// SurfsharkGuardJob keeps surfshark-auto pinned to a healthy low-latency exit
// with fast failover and anti-flap hysteresis to prevent mid-session IP jumps.
type SurfsharkGuardJob struct {
	surfsharkService integration.SurfsharkService
}

func NewSurfsharkGuardJob() *SurfsharkGuardJob {
	return &SurfsharkGuardJob{}
}

func (j *SurfsharkGuardJob) Run() {
	j.surfsharkService.GuardStickyBalancer()
}

// SurfsharkIKEv2WatchdogJob restores saved Surfshark IKEv2 xfrmN tunnels after
// server reboots or unexpected tunnel drops without interrupting healthy tunnels.
type SurfsharkIKEv2WatchdogJob struct {
	surfsharkService integration.SurfsharkService
}

func NewSurfsharkIKEv2WatchdogJob() *SurfsharkIKEv2WatchdogJob {
	return &SurfsharkIKEv2WatchdogJob{}
}

func (j *SurfsharkIKEv2WatchdogJob) Run() {
	j.surfsharkService.WatchdogIKEv2Tunnels()
}
