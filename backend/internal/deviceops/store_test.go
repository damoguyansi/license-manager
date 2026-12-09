package deviceops

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"license-manager/internal/models"
)

func testLicense(id string) *models.License {
	return &models.License{
		ID:                  id,
		LicenseKey:          "ZW-TEST-1234567890",
		HardwareFingerprint: "ZW-WIN-ABCDEF0123456789",
	}
}

func TestEnqueueClaimAndComplete(t *testing.T) {
	dir := t.TempDir()
	store := New(dir, 30*time.Minute, 20)
	license := testLicense("license-1")

	op, err := store.Enqueue(license.ID, models.DeviceOpActionRefresh)
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if op.Action != models.DeviceOpActionRefresh || op.OpID == "" {
		t.Fatalf("unexpected op: %+v", op)
	}

	state := store.State(license.ID)
	if state.Pending == nil || state.Pending.Status != "pending" {
		t.Fatalf("expected pending, got %+v", state.Pending)
	}

	claimed := store.Claim(license.ID)
	if claimed == nil || claimed.OpID != op.OpID {
		t.Fatalf("expected claimed op %s, got %+v", op.OpID, claimed)
	}
	if again := store.Claim(license.ID); again != nil {
		t.Fatalf("op should only be delivered once, got %+v", again)
	}
	if state = store.State(license.ID); state.Pending == nil || state.Pending.Status != "claimed" {
		t.Fatalf("expected claimed state, got %+v", state.Pending)
	}

	finished := "2026-12-08T22:00:00+08:00"
	ok, err := store.Complete(license, &models.DeviceOpResultRequest{
		OpID:       op.OpID,
		Status:     "ok",
		FinishedAt: &finished,
		Counts:     map[string]int64{"accounts": 12, "proxies": 3, "groups": 2},
		Bytes:      1024,
	})
	if err != nil || !ok {
		t.Fatalf("complete: ok=%v err=%v", ok, err)
	}

	state = store.State(license.ID)
	if state.Pending != nil {
		t.Fatalf("pending should be cleared, got %+v", state.Pending)
	}
	if state.Refresh == nil || state.Refresh.Status != "ok" {
		t.Fatalf("expected refresh snapshot, got %+v", state.Refresh)
	}
	if state.Refresh.Counts["accounts"] != 12 {
		t.Fatalf("counts not persisted: %+v", state.Refresh.Counts)
	}

	// 结果文件在 license ID 目录下，device.json 也已写入。
	if _, err := os.Stat(filepath.Join(dir, license.ID, "device.json")); err != nil {
		t.Fatalf("device.json missing: %v", err)
	}
}

func TestCompleteRequiresClaimedOp(t *testing.T) {
	dir := t.TempDir()
	store := New(dir, 30*time.Minute, 20)
	license := testLicense("license-2")

	op, err := store.Enqueue(license.ID, models.DeviceOpActionBackup)
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	ok, err := store.Complete(license, &models.DeviceOpResultRequest{OpID: op.OpID, Status: "ok"})
	if ok || err != nil {
		t.Fatalf("unclaimed op should be rejected, ok=%v err=%v", ok, err)
	}
}

func TestUnknownOpIsIgnored(t *testing.T) {
	dir := t.TempDir()
	store := New(dir, 30*time.Minute, 20)
	license := testLicense("license-3")

	ok, err := store.Complete(license, &models.DeviceOpResultRequest{OpID: "not-exist", Status: "ok"})
	if ok || err != nil {
		t.Fatalf("unknown op should be ignored, ok=%v err=%v", ok, err)
	}
}

func TestExpiredOpIsNotDelivered(t *testing.T) {
	dir := t.TempDir()
	store := New(dir, 5*time.Millisecond, 20)
	license := testLicense("license-4")

	if _, err := store.Enqueue(license.ID, models.DeviceOpActionRefresh); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	time.Sleep(10 * time.Millisecond)

	if op := store.Claim(license.ID); op != nil {
		t.Fatalf("expired op should not be delivered: %+v", op)
	}
	state := store.State(license.ID)
	if state.Pending != nil {
		t.Fatalf("expired op should be removed, got %+v", state.Pending)
	}
}

func TestDuplicateEnqueueReturnsSameOp(t *testing.T) {
	dir := t.TempDir()
	store := New(dir, 30*time.Minute, 20)
	license := testLicense("license-5")

	first, err := store.Enqueue(license.ID, models.DeviceOpActionRefresh)
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	second, err := store.Enqueue(license.ID, models.DeviceOpActionBackup)
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if first.OpID != second.OpID || second.Action != models.DeviceOpActionRefresh {
		t.Fatalf("duplicate click should return the same op: %+v vs %+v", first, second)
	}
}

func TestRetentionKeepsLatestFiles(t *testing.T) {
	dir := t.TempDir()
	store := New(dir, 30*time.Minute, 2)
	license := testLicense("license-6")

	for i := 0; i < 4; i++ {
		op, err := store.Enqueue(license.ID, models.DeviceOpActionRefresh)
		if err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		if store.Claim(license.ID) == nil {
			t.Fatalf("claim failed at %d", i)
		}
		if ok, err := store.Complete(license, &models.DeviceOpResultRequest{OpID: op.OpID, Status: "ok"}); err != nil || !ok {
			t.Fatalf("complete at %d: ok=%v err=%v", i, ok, err)
		}
	}

	entries, err := os.ReadDir(filepath.Join(dir, license.ID, "refresh"))
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("retention should keep 2 files, got %d", len(entries))
	}
}

func TestInvalidLicenseIDRejected(t *testing.T) {
	store := New(t.TempDir(), 30*time.Minute, 20)
	if _, err := store.Enqueue("../../etc", models.DeviceOpActionRefresh); err == nil {
		t.Fatal("path traversal license id must be rejected")
	}
}

func TestCompleteRetainsCommandUntilResultIsSaved(t *testing.T) {
	dir := t.TempDir()
	store := New(dir, time.Minute, 5)
	license := testLicense("license-write")
	op, err := store.Enqueue(license.ID, models.DeviceOpActionBackup)
	if err != nil {
		t.Fatal(err)
	}
	if store.Claim(license.ID) == nil {
		t.Fatal("command was not claimed")
	}
	blockedDir := filepath.Join(dir, license.ID)
	if err := os.WriteFile(blockedDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	req := &models.DeviceOpResultRequest{OpID: op.OpID, Status: "ok"}
	if ok, err := store.Complete(license, req); ok || err == nil {
		t.Fatalf("disk failure should reject the result: %v, %v", ok, err)
	}
	if pending := store.State(license.ID).Pending; pending == nil || pending.Status != "persist_failed" {
		t.Fatalf("missing persistence failure state: %+v", pending)
	}
	if err := os.Remove(blockedDir); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.Complete(license, req); !ok || err != nil {
		t.Fatalf("original result should be accepted after recovery: %v, %v", ok, err)
	}
	state := store.State(license.ID)
	if state.Pending != nil || state.Backup == nil || state.Backup.OpID != op.OpID {
		t.Fatalf("result must be saved before the command is removed: %+v", state)
	}
}
