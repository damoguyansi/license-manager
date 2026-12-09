package service

import (
	"context"
	"database/sql"
	"runtime"
	"time"

	"license-manager/internal/models"
)

type systemService struct {
	startTime time.Time
	db        *sql.DB
}

// NewSystemService 创建系统服务实例
func NewSystemService(db *sql.DB) SystemService {
	return &systemService{
		startTime: time.Now(),
		db:        db,
	}
}

// GetHealthStatus 获取健康状态
func (s *systemService) GetHealthStatus(ctx context.Context) *models.HealthResponse {
	uptime := time.Since(s.startTime)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	status, database := "healthy", "healthy"
	if s.db == nil || s.db.PingContext(ctx) != nil {
		status, database = "unhealthy", "unhealthy"
	}

	return &models.HealthResponse{
		Status:    status,
		Timestamp: time.Now().Format(time.RFC3339),
		Version:   "1.0.0",
		Uptime:    uptime.String(),
		System: models.SystemInfo{
			OS:           runtime.GOOS,
			Arch:         runtime.GOARCH,
			Version:      runtime.Version(),
			NumCPU:       runtime.NumCPU(),
			NumGoroutine: runtime.NumGoroutine(),
		},
		Services: map[string]string{
			"database": database,
		},
	}
}

// GetSystemInfo 获取系统详细信息
func (s *systemService) GetSystemInfo() map[string]interface{} {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)

	return map[string]interface{}{
		"version": "1.0.0",
		"uptime":  time.Since(s.startTime).String(),
		"system": map[string]interface{}{
			"os":            runtime.GOOS,
			"arch":          runtime.GOARCH,
			"version":       runtime.Version(),
			"num_cpu":       runtime.NumCPU(),
			"num_goroutine": runtime.NumGoroutine(),
		},
		"memory": map[string]interface{}{
			"alloc":       bToMb(m.Alloc),
			"total_alloc": bToMb(m.TotalAlloc),
			"sys":         bToMb(m.Sys),
			"num_gc":      m.NumGC,
		},
		"timestamp": time.Now().Format(time.RFC3339),
	}
}

// bToMb converts bytes to megabytes
func bToMb(b uint64) uint64 {
	return b / 1024 / 1024
}
