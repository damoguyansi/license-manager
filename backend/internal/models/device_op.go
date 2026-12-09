package models

import "time"

// 设备运维动作。仅这两个动作，一期不做开关。
const (
	DeviceOpActionRefresh = "refresh"
	DeviceOpActionBackup  = "backup"
)

// DeviceOp 心跳响应里捎带给设备的指令。
// 字段保持最小：设备只按 op_id + action 执行，执行完单独回报。
type DeviceOp struct {
	OpID     string    `json:"op_id"`
	Action   string    `json:"action"`
	IssuedAt time.Time `json:"issued_at"`
}

// DeviceOpResultRequest 设备执行完指令后的独立回报。
// 成功时只带时间、条数、大小；失败时带一个短错误码。
type DeviceOpResultRequest struct {
	LicenseKey          string                 `json:"license_key" binding:"required"`
	HardwareFingerprint string                 `json:"hardware_fingerprint" binding:"required"`
	OpID                string                 `json:"op_id" binding:"required"`
	Status              string                 `json:"status" binding:"required"`
	FinishedAt          *string                `json:"finished_at,omitempty"`
	SampledAt           *string                `json:"sampled_at,omitempty"`
	Data                map[string]interface{} `json:"data,omitempty"`
	Counts              map[string]int64       `json:"counts,omitempty"`
	Bytes               int64                  `json:"bytes,omitempty"`
	File                string                 `json:"file,omitempty"`
	Error               string                 `json:"error,omitempty"`
}

// DeviceOpStateItem 管理端看到的待办状态（内存，重启即丢）。
type DeviceOpStateItem struct {
	OpID      string     `json:"op_id"`
	Action    string     `json:"action"`
	Status    string     `json:"status"` // pending | claimed | persist_failed | expired
	IssuedAt  time.Time  `json:"issued_at"`
	ClaimedAt *time.Time `json:"claimed_at,omitempty"`
}

// DeviceSnapshot 平台侧目录里的一条结果（刷新快照或备份元数据）。
type DeviceSnapshot struct {
	Schema     int                    `json:"schema"`
	OpID       string                 `json:"op_id"`
	Action     string                 `json:"action"`
	Status     string                 `json:"status"` // ok | busy | failed
	SampledAt  string                 `json:"sampled_at,omitempty"`
	FinishedAt string                 `json:"finished_at,omitempty"`
	ReceivedAt string                 `json:"received_at"`
	Data       map[string]interface{} `json:"data,omitempty"`
	Counts     map[string]int64       `json:"counts,omitempty"`
	Bytes      int64                  `json:"bytes,omitempty"`
	File       string                 `json:"file,omitempty"`
	Error      string                 `json:"error,omitempty"`
}

// DeviceOpState 设备卡片一次读取的全部内容：待办 + 最近刷新 + 最近备份。
type DeviceOpState struct {
	Pending *DeviceOpStateItem `json:"pending,omitempty"`
	Refresh *DeviceSnapshot    `json:"refresh,omitempty"`
	Backup  *DeviceSnapshot    `json:"backup,omitempty"`
}

// DeviceOpTriggerResponse 管理员点按钮后的立即返回，不等待设备执行。
type DeviceOpTriggerResponse struct {
	Op    *DeviceOp      `json:"op"`
	State *DeviceOpState `json:"state"`
}
