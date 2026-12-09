package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"license-manager/internal/deviceops"
	"license-manager/internal/models"
)

func TestHeartbeatClaimsDeviceOpOnce(t *testing.T) {
	repo := &deleteLicenseRepositoryStub{
		license: &models.License{
			ID:                  "license-1",
			LicenseKey:          "license-key-1",
			HardwareFingerprint: "fp-1",
			Status:              "active",
		},
	}
	store := deviceops.New(t.TempDir(), time.Minute, 5)
	if _, err := store.Enqueue("license-1", models.DeviceOpActionRefresh); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	svc := &licenseService{licenseRepo: repo, deviceOps: store}
	req := &models.HeartbeatRequest{
		LicenseKey:          "license-key-1",
		HardwareFingerprint: "fp-1",
	}

	legacy, err := svc.Heartbeat(context.Background(), req, "127.0.0.1")
	if err != nil || legacy.DeviceOp != nil {
		t.Fatalf("legacy heartbeat must not claim a command: %+v, %v", legacy, err)
	}
	req.DeviceOpsReady = true
	resp, err := svc.Heartbeat(context.Background(), req, "127.0.0.1")
	if err != nil {
		t.Fatalf("heartbeat: %v", err)
	}
	if resp.DeviceOp == nil || resp.DeviceOp.Action != models.DeviceOpActionRefresh {
		t.Fatalf("expected refresh device_op, got %+v", resp.DeviceOp)
	}

	// 同一条待办只发一次，断线/丢包不补发。
	resp2, err := svc.Heartbeat(context.Background(), req, "127.0.0.1")
	if err != nil {
		t.Fatalf("second heartbeat: %v", err)
	}
	if resp2.DeviceOp != nil {
		t.Fatalf("device_op should only be delivered once, got %+v", resp2.DeviceOp)
	}
}

func TestHeartbeatKeepsHardwareWhenOmitted(t *testing.T) {
	repo := &deleteLicenseRepositoryStub{
		license: &models.License{
			ID:                  "license-1",
			LicenseKey:          "license-key-1",
			HardwareFingerprint: "fp-1",
			Status:              "active",
			UsageData:           models.JSON(`{"sampled_at":"old","hardware":{"cpu_model":"X"}}`),
		},
	}
	svc := &licenseService{licenseRepo: repo}
	req := &models.HeartbeatRequest{
		LicenseKey:          "license-key-1",
		HardwareFingerprint: "fp-1",
		UsageData:           map[string]interface{}{"sampled_at": "new"},
	}
	if _, err := svc.Heartbeat(context.Background(), req, "127.0.0.1"); err != nil {
		t.Fatalf("heartbeat: %v", err)
	}
	var saved map[string]interface{}
	if err := json.Unmarshal(repo.updates["usage_data"].(models.JSON), &saved); err != nil {
		t.Fatalf("usage_data: %v", err)
	}
	if saved["sampled_at"] != "new" || saved["hardware"].(map[string]interface{})["cpu_model"] != "X" {
		t.Fatalf("新采样应沿用上次硬件配置: %v", saved)
	}

	// 老客户端每次都带硬件配置，以本次上报为准。
	req.UsageData = map[string]interface{}{"sampled_at": "new2", "hardware": map[string]interface{}{"cpu_model": "Y"}}
	if _, err := svc.Heartbeat(context.Background(), req, "127.0.0.1"); err != nil {
		t.Fatalf("heartbeat: %v", err)
	}
	if err := json.Unmarshal(repo.updates["usage_data"].(models.JSON), &saved); err != nil {
		t.Fatalf("usage_data: %v", err)
	}
	if saved["hardware"].(map[string]interface{})["cpu_model"] != "Y" {
		t.Fatalf("带硬件配置时应覆盖: %v", saved)
	}
}
