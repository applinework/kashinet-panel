package job

import (
	"sync"

	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

type AutoBackupJob struct {
	mu      sync.Mutex
	service service.AutoBackupService
}

func NewAutoBackupJob() *AutoBackupJob {
	return &AutoBackupJob{}
}

func (j *AutoBackupJob) Run() {
	if !j.mu.TryLock() {
		return
	}
	defer j.mu.Unlock()
	_ = j.service.RunIfDue()
}
