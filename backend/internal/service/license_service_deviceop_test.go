package service

import (
	"context"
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
