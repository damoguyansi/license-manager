package deviceops

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"license-manager/internal/models"

	"github.com/google/uuid"
)

var licenseIDPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

type pendingOp struct {
	op            *models.DeviceOp
	claimedAt     *time.Time
	persistFailed bool
	writing       bool
}

// Store 一期只做两件事：
//   - 内存里保存每台设备的一条待办（重启即丢，设备不会补跑）；
//   - 把结果按 license ID 落到平台侧目录（重启后仍可查看）。
type Store struct {
	mu        sync.Mutex
	dir       string
	ttl       time.Duration
	retention int
	pending   map[string]*pendingOp
}

func New(dir string, ttl time.Duration, retention int) *Store {
	if ttl <= 0 {
		ttl = 30 * time.Minute
	}
	if retention <= 0 {
		retention = 20
	}
	return &Store{
		dir:       dir,
		ttl:       ttl,
		retention: retention,
		pending:   make(map[string]*pendingOp),
	}
}

// Enqueue 管理员点按钮。已有未超时待办时原样返回，避免重复点击生成多份备份。
func (s *Store) Enqueue(licenseID, action string) (*models.DeviceOp, error) {
	if !licenseIDPattern.MatchString(licenseID) {
		return nil, errors.New("invalid license id")
	}
	if action != models.DeviceOpActionRefresh && action != models.DeviceOpActionBackup {
		return nil, fmt.Errorf("unsupported action: %s", action)
	}

	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()

	if p, ok := s.pending[licenseID]; ok {
		if p.writing || now.Sub(p.op.IssuedAt) <= s.ttl {
			cp := *p.op
			return &cp, nil
		}
		delete(s.pending, licenseID)
	}

	op := &models.DeviceOp{
		OpID:     uuid.New().String(),
		Action:   action,
		IssuedAt: now,
	}
	s.pending[licenseID] = &pendingOp{op: op}
	cp := *op
	return &cp, nil
}

// Claim 心跳授权成功后领取。只发一次；丢了不补发，等 TTL 后管理员重试。
func (s *Store) Claim(licenseID string) *models.DeviceOp {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()

	p, ok := s.pending[licenseID]
	if !ok {
		return nil
	}
	if p.writing {
		return nil
	}
	if now.Sub(p.op.IssuedAt) > s.ttl {
		delete(s.pending, licenseID)
		return nil
	}
	if p.claimedAt != nil {
		return nil
	}
	p.claimedAt = &now
	cp := *p.op
	return &cp
}

// State 管理端读取：待办状态 + 目录里最近一次刷新/备份。
func (s *Store) State(licenseID string) *models.DeviceOpState {
	state := &models.DeviceOpState{}

	now := time.Now()
	s.mu.Lock()
	if p, ok := s.pending[licenseID]; ok {
		item := &models.DeviceOpStateItem{
			OpID:     p.op.OpID,
			Action:   p.op.Action,
			Status:   "pending",
			IssuedAt: p.op.IssuedAt,
		}
		if p.claimedAt != nil {
			item.Status = "claimed"
			claimed := *p.claimedAt
			item.ClaimedAt = &claimed
		}
		if p.persistFailed {
			item.Status = "persist_failed"
		}
		if now.Sub(p.op.IssuedAt) > s.ttl {
			item.Status = "expired"
		}
		state.Pending = item
	}
	s.mu.Unlock()

	state.Refresh = s.latest(licenseID, models.DeviceOpActionRefresh)
	state.Backup = s.latest(licenseID, models.DeviceOpActionBackup)
	return state
}

// Complete 设备回报。op_id 对不上（服务重启/重复回报）返回 false，不落盘。
func (s *Store) Complete(license *models.License, req *models.DeviceOpResultRequest) (bool, error) {
	if license == nil || req == nil {
		return false, nil
	}

	now := time.Now()
	s.mu.Lock()
	p, ok := s.pending[license.ID]
	if !ok || p.op.OpID != req.OpID || p.claimedAt == nil {
		s.mu.Unlock()
		return false, nil
	}
	if p.writing {
		s.mu.Unlock()
		return false, errors.New("device result write in progress")
	}
	if now.Sub(p.op.IssuedAt) > s.ttl {
		delete(s.pending, license.ID)
		s.mu.Unlock()
		return false, nil
	}
	p.writing = true
	action := p.op.Action
	s.mu.Unlock()

	status := strings.TrimSpace(req.Status)
	if status != "ok" && status != "busy" && status != "failed" {
		status = "failed"
	}

	snap := &models.DeviceSnapshot{
		Schema:     1,
		OpID:       req.OpID,
		Action:     action,
		Status:     status,
		ReceivedAt: now.UTC().Format(time.RFC3339),
		Data:       req.Data,
		Counts:     req.Counts,
		Bytes:      req.Bytes,
		File:       req.File,
		Error:      strings.TrimSpace(req.Error),
	}
	if req.SampledAt != nil {
		snap.SampledAt = strings.TrimSpace(*req.SampledAt)
	}
	if req.FinishedAt != nil {
		snap.FinishedAt = strings.TrimSpace(*req.FinishedAt)
	}

	err := s.writeSnapshot(license.ID, action, snap, now)
	if err == nil {
		// 索引失败不影响已经落盘的结果。
		_ = s.writeDeviceMeta(license, now)
		s.prune(license.ID, action)
	}
	s.mu.Lock()
	if err != nil {
		p.writing = false
		p.persistFailed = true
	} else {
		delete(s.pending, license.ID)
	}
	s.mu.Unlock()
	return err == nil, err
}

// History 返回某类结果的历史文件（最新在前）。
func (s *Store) History(licenseID, kind string, limit int) ([]models.DeviceSnapshot, error) {
	if kind != models.DeviceOpActionRefresh && kind != models.DeviceOpActionBackup {
		return nil, errors.New("unsupported kind")
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	names, err := s.snapshotNames(licenseID, kind)
	if err != nil {
		return nil, err
	}
	if len(names) > limit {
		names = names[:limit]
	}
	out := make([]models.DeviceSnapshot, 0, len(names))
	for _, name := range names {
		snap, err := s.readSnapshot(licenseID, kind, name)
		if err != nil {
			continue
		}
		out = append(out, *snap)
	}
	return out, nil
}

func (s *Store) latest(licenseID, kind string) *models.DeviceSnapshot {
	names, err := s.snapshotNames(licenseID, kind)
	if err != nil || len(names) == 0 {
		return nil
	}
	snap, err := s.readSnapshot(licenseID, kind, names[0])
	if err != nil {
		return nil
	}
	return snap
}

func (s *Store) snapshotNames(licenseID, kind string) ([]string, error) {
	dir := s.kindDir(licenseID, kind)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		names = append(names, entry.Name())
	}
	// 文件名是 UTC 时间戳，字典序即时间序。
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	return names, nil
}

func (s *Store) readSnapshot(licenseID, kind, name string) (*models.DeviceSnapshot, error) {
	data, err := os.ReadFile(filepath.Join(s.kindDir(licenseID, kind), name))
	if err != nil {
		return nil, err
	}
	var snap models.DeviceSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, err
	}
	return &snap, nil
}

func (s *Store) writeSnapshot(licenseID, kind string, snap *models.DeviceSnapshot, now time.Time) error {
	dir := s.kindDir(licenseID, kind)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	name := fmt.Sprintf("%s-%s.json", now.UTC().Format("20060102-150405Z"), shortOpID(snap.OpID))
	return atomicWriteJSON(filepath.Join(dir, name), snap)
}

func (s *Store) writeDeviceMeta(license *models.License, now time.Time) error {
	dir := filepath.Join(s.dir, license.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	meta := map[string]interface{}{
		"schema":             1,
		"license_id":         license.ID,
		"license_key_masked": mask(license.LicenseKey),
		"fingerprint_masked": mask(license.HardwareFingerprint),
		"last_result_at":     now.UTC().Format(time.RFC3339),
	}
	if license.Customer != nil {
		meta["customer_name"] = license.Customer.CustomerName
	}
	if license.AuthorizationCode != nil {
		meta["authorization_code"] = license.AuthorizationCode.Code
	}
	return atomicWriteJSON(filepath.Join(dir, "device.json"), meta)
}

func (s *Store) prune(licenseID, kind string) {
	names, err := s.snapshotNames(licenseID, kind)
	if err != nil || len(names) <= s.retention {
		return
	}
	dir := s.kindDir(licenseID, kind)
	for _, name := range names[s.retention:] {
		_ = os.Remove(filepath.Join(dir, name))
	}
}

func (s *Store) kindDir(licenseID, kind string) string {
	return filepath.Join(s.dir, licenseID, kind)
}

func atomicWriteJSON(path string, v interface{}) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		_ = os.Remove(tmpName)
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func shortOpID(opID string) string {
	if len(opID) >= 8 {
		return opID[:8]
	}
	return opID
}

func mask(value string) string {
	if value == "" {
		return ""
	}
	if len(value) <= 8 {
		return "****"
	}
	return value[:4] + "****" + value[len(value)-4:]
}
