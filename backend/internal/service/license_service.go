package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"license-manager/internal/config"
	"license-manager/internal/deviceops"
	"license-manager/internal/models"
	"license-manager/internal/repository"
	pkgcontext "license-manager/pkg/context"
	"license-manager/pkg/i18n"
	"license-manager/pkg/utils"

	"github.com/sirupsen/logrus"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type licenseService struct {
	licenseRepo   repository.LicenseRepository
	db            *gorm.DB
	logger        *logrus.Logger
	rsaKeyMu      sync.Mutex
	rsaPrivateKey *utils.RSAPrivateKey // RSA私钥（缓存）
	deviceOps     *deviceops.Store     // 设备运维待办（内存）+ 结果目录
}

// NewLicenseService 创建许可证服务实例
func NewLicenseService(licenseRepo repository.LicenseRepository, db *gorm.DB, logger *logrus.Logger, deviceOps *deviceops.Store) LicenseService {
	return &licenseService{
		licenseRepo: licenseRepo,
		db:          db,
		logger:      logger,
		deviceOps:   deviceOps,
	}
}

// GetLicenseList 查询许可证列表
func (s *licenseService) GetLicenseList(ctx context.Context, req *models.LicenseListRequest) (*models.LicenseListResponse, error) {
	lang := pkgcontext.GetLanguageFromContext(ctx)

	// 业务逻辑：参数验证
	if req == nil {
		return nil, i18n.NewI18nError("900001", lang) // 业务错误，不覆盖多语言message
	}

	// 委托给Repository层进行数据访问
	result, err := s.licenseRepo.GetLicenseList(ctx, req)
	if err != nil {
		// 数据库相关错误，使用系统错误码，覆盖message显示详细信息
		return nil, i18n.NewI18nError("900004", lang, err.Error())
	}

	// 业务逻辑：添加多语言显示字段
	for i := range result.List {
		s.fillDisplayFields(&result.List[i], lang)
	}

	return result, nil
}

// fillDisplayFields 填充列表项多语言显示字段
func (s *licenseService) fillDisplayFields(item *models.LicenseListItem, lang string) {
	// 填充状态显示字段
	item.StatusDisplay = i18n.GetEnumMessage("license_status", item.Status, lang)

	// 填充在线状态显示字段
	if item.IsOnline {
		item.IsOnlineDisplay = i18n.GetEnumMessage("license_online_status", "online", lang)
	} else {
		item.IsOnlineDisplay = i18n.GetEnumMessage("license_online_status", "offline", lang)
	}
}

// GetLicense 获取单个许可证详情
func (s *licenseService) GetLicense(ctx context.Context, id string) (*models.LicenseDetailResponse, error) {
	lang := pkgcontext.GetLanguageFromContext(ctx)

	// 业务逻辑：参数验证
	if id == "" {
		return nil, i18n.NewI18nError("900001", lang)
	}

	// 委托给Repository层进行数据访问
	license, err := s.licenseRepo.GetLicenseByID(ctx, id)
	if err != nil {
		// 根据Repository错误类型包装为完整的I18nError
		if errors.Is(err, repository.ErrLicenseNotFound) {
			return nil, i18n.NewI18nError("300006", lang) // 许可证不存在
		}

		// 数据库相关错误，使用系统错误码，覆盖message显示详细信息
		return nil, i18n.NewI18nError("900004", lang, err.Error())
	}

	// 转换为详情响应格式
	response := s.convertToDetailResponse(license, lang)

	return response, nil
}

// CreateLicense 创建许可证
func (s *licenseService) CreateLicense(ctx context.Context, req *models.LicenseCreateRequest) (*models.License, error) {
	lang := pkgcontext.GetLanguageFromContext(ctx)

	// 业务逻辑：参数验证
	if req == nil {
		return nil, i18n.NewI18nError("900001", lang)
	}

	// 获取授权码信息以获取客户ID
	authCode, err := s.licenseRepo.GetAuthorizationCodeByID(ctx, req.AuthorizationCodeID)
	if err != nil {
		if errors.Is(err, repository.ErrAuthorizationCodeNotFound) {
			return nil, i18n.NewI18nError("300001", lang) // 授权码不存在
		}
		return nil, i18n.NewI18nError("900004", lang, err.Error())
	}

	// 生成许可证密钥
	licenseKey, err := s.generateLicenseKey()
	if err != nil {
		return nil, i18n.NewI18nError("900004", lang, err.Error())
	}

	now := time.Now()

	// 构建许可证实体，手动添加的离线许可证直接视为已激活
	license := &models.License{
		LicenseKey:          licenseKey,
		AuthorizationCodeID: req.AuthorizationCodeID,
		CustomerID:          authCode.CustomerID, // 从授权码获取客户ID
		HardwareFingerprint: req.HardwareFingerprint,
		ActivationIP:        req.ActivationIP,
		Status:              "active",
		ActivatedAt:         &now,
	}

	// 设置设备信息
	if req.DeviceInfo != nil {
		deviceInfoBytes, err := json.Marshal(req.DeviceInfo)
		if err == nil {
			license.DeviceInfo = models.JSON(deviceInfoBytes)
		}
	}

	// 委托给Repository层进行数据创建
	if err := s.licenseRepo.CreateLicense(ctx, license); err != nil {
		// 根据错误类型包装为完整的I18nError
		if strings.Contains(err.Error(), "duplicate") || strings.Contains(err.Error(), "unique") {
			return nil, i18n.NewI18nError("300007", lang) // 许可证已存在
		}

		// 数据库相关错误
		return nil, i18n.NewI18nError("900004", lang, err.Error())
	}

	return license, nil
}

// convertToDetailResponse 转换为详情响应格式
func (s *licenseService) convertToDetailResponse(license *models.License, lang string) *models.LicenseDetailResponse {
	response := &models.LicenseDetailResponse{
		ID:                  license.ID,
		LicenseKey:          license.LicenseKey,
		AuthorizationCodeID: license.AuthorizationCodeID,
		CustomerID:          license.CustomerID,
		HardwareFingerprint: license.HardwareFingerprint,
		ActivationIP:        license.ActivationIP,
		Status:              license.Status,
		IsOnline:            license.IsOnline,
		LastOnlineIP:        license.LastOnlineIP,
		CreatedAt:           license.CreatedAt.Format(time.RFC3339),
		UpdatedAt:           license.UpdatedAt.Format(time.RFC3339),
	}

	// 格式化时间字段
	if license.ActivatedAt != nil {
		activatedAt := license.ActivatedAt.Format(time.RFC3339)
		response.ActivatedAt = &activatedAt
	}
	if license.LastHeartbeat != nil {
		lastHeartbeat := license.LastHeartbeat.Format(time.RFC3339)
		response.LastHeartbeat = &lastHeartbeat
	}
	if license.ConfigUpdatedAt != nil {
		configUpdatedAt := license.ConfigUpdatedAt.Format(time.RFC3339)
		response.ConfigUpdatedAt = &configUpdatedAt
	}

	// 设置关联数据
	if license.AuthorizationCode != nil {
		response.AuthorizationCode = license.AuthorizationCode.Code
	}
	if license.Customer != nil {
		response.CustomerName = license.Customer.CustomerName
	}

	// 解析JSON字段
	if len(license.DeviceInfo) > 0 {
		var deviceInfo map[string]interface{}
		if err := json.Unmarshal(license.DeviceInfo, &deviceInfo); err == nil {
			response.DeviceInfo = deviceInfo
		}
	}
	if len(license.UsageData) > 0 {
		var usageData map[string]interface{}
		if err := json.Unmarshal(license.UsageData, &usageData); err == nil {
			response.UsageData = usageData
		}
	}

	// 填充多语言显示字段
	response.StatusDisplay = i18n.GetEnumMessage("license_status", license.Status, lang)
	if license.IsOnline {
		response.IsOnlineDisplay = i18n.GetEnumMessage("license_online_status", "online", lang)
	} else {
		response.IsOnlineDisplay = i18n.GetEnumMessage("license_online_status", "offline", lang)
	}

	return response
}

// RevokeLicense 撤销许可证
func (s *licenseService) RevokeLicense(ctx context.Context, id string, req *models.LicenseRevokeRequest) (*models.License, error) {
	lang := pkgcontext.GetLanguageFromContext(ctx)

	// 业务逻辑：参数验证
	if id == "" {
		return nil, i18n.NewI18nError("900001", lang)
	}
	if req == nil {
		return nil, i18n.NewI18nError("900001", lang)
	}

	// 先查询现有许可证
	existingLicense, err := s.licenseRepo.GetLicenseByID(ctx, id)
	if err != nil {
		if errors.Is(err, repository.ErrLicenseNotFound) {
			return nil, i18n.NewI18nError("300006", lang) // 许可证不存在
		}
		return nil, i18n.NewI18nError("900004", lang, err.Error())
	}

	// 检查许可证是否已经被撤销
	if existingLicense.Status == "revoked" {
		return nil, i18n.NewI18nError("300007", lang) // 许可证已被撤销
	}

	// 更新许可证状态为撤销
	existingLicense.Status = "revoked"

	// 如果提供了撤销原因，保存到使用数据中
	if req.Reason != "" {
		revokeData := map[string]interface{}{
			"revoked_at":    time.Now().Format(time.RFC3339),
			"revoke_reason": req.Reason,
		}

		// 保留原有的使用数据
		if len(existingLicense.UsageData) > 0 {
			var existingUsageData map[string]interface{}
			if err := json.Unmarshal(existingLicense.UsageData, &existingUsageData); err == nil {
				for k, v := range existingUsageData {
					revokeData[k] = v
				}
			}
		}

		usageDataBytes, err := json.Marshal(revokeData)
		if err == nil {
			existingLicense.UsageData = models.JSON(usageDataBytes)
		}
	}

	// 委托给Repository层进行数据更新
	if err := s.licenseRepo.UpdateLicense(ctx, existingLicense); err != nil {
		return nil, i18n.NewI18nError("900004", lang, err.Error())
	}

	return existingLicense, nil
}

// DeleteLicense 删除已撤销的许可证。
func (s *licenseService) DeleteLicense(ctx context.Context, id string) error {
	lang := pkgcontext.GetLanguageFromContext(ctx)
	if id == "" {
		return i18n.NewI18nError("900001", lang)
	}

	existingLicense, err := s.licenseRepo.GetLicenseByID(ctx, id)
	if err != nil {
		if errors.Is(err, repository.ErrLicenseNotFound) {
			return i18n.NewI18nError("300006", lang)
		}
		return i18n.NewI18nError("900004", lang, err.Error())
	}
	if existingLicense.Status != "revoked" {
		return i18n.NewI18nError("300012", lang)
	}
	if err := s.licenseRepo.DeleteLicensePermanently(ctx, existingLicense); err != nil {
		return i18n.NewI18nError("900004", lang, err.Error())
	}
	return nil
}

// GenerateLicenseFile 生成许可证文件
func (s *licenseService) GenerateLicenseFile(ctx context.Context, id string) ([]byte, string, string, error) {
	lang := pkgcontext.GetLanguageFromContext(ctx)
	s.logger.Infof("[GenerateLicenseFile] 开始生成许可证文件，license_id: %s", id)

	// 业务逻辑：参数验证
	if id == "" {
		s.logger.Error("[GenerateLicenseFile] 错误：许可证ID为空")
		return nil, "", "", i18n.NewI18nError("900001", lang)
	}

	// 获取许可证信息
	s.logger.Infof("[GenerateLicenseFile] 查询许可证信息，license_id: %s", id)
	license, err := s.licenseRepo.GetLicenseByID(ctx, id)
	if err != nil {
		s.logger.Errorf("[GenerateLicenseFile] 查询许可证失败，license_id: %s, error: %v", id, err)
		if errors.Is(err, repository.ErrLicenseNotFound) {
			return nil, "", "", i18n.NewI18nError("300006", lang) // 许可证不存在
		}
		return nil, "", "", i18n.NewI18nError("900004", lang, err.Error())
	}

	s.logger.Infof("[GenerateLicenseFile] 许可证信息查询成功，license_key: %s, status: %s", license.LicenseKey, license.Status)

	// 检查许可证状态
	if license.Status == "revoked" {
		s.logger.Warnf("[GenerateLicenseFile] 许可证已被撤销，license_id: %s", id)
		return nil, "", "", i18n.NewI18nError("300007", lang) // 许可证已被撤销
	}

	// 构建许可证文件内容
	licenseFileData := map[string]interface{}{
		"license_key":           license.LicenseKey,
		"authorization_code_id": license.AuthorizationCodeID,
		"hardware_fingerprint":  license.HardwareFingerprint,
		"status":                license.Status,
		"activated_at":          license.ActivatedAt,
		"config_updated_at":     license.ConfigUpdatedAt,
		"generated_at":          time.Now().Format(time.RFC3339),
	}

	// 包含授权码信息
	if license.AuthorizationCode != nil {
		licenseFileData["config_updated_at"] = license.AuthorizationCode.UpdatedAt
		licenseFileData["authorization_code"] = license.AuthorizationCode.Code
		licenseFileData["start_date"] = license.AuthorizationCode.StartDate
		licenseFileData["end_date"] = license.AuthorizationCode.EndDate
		licenseFileData["max_activations"] = license.AuthorizationCode.MaxActivations

		// 包含功能配置
		if featureConfig := parseJSONField(license.AuthorizationCode.FeatureConfig); len(featureConfig) > 0 {
			licenseFileData["feature_config"] = featureConfig
		}

		if usageLimits := parseJSONField(license.AuthorizationCode.UsageLimits); len(usageLimits) > 0 {
			licenseFileData["usage_limits"] = usageLimits
		}

		if customParameters := parseJSONField(license.AuthorizationCode.CustomParameters); len(customParameters) > 0 {
			licenseFileData["custom_parameters"] = customParameters
		}
	}

	// 序列化许可证数据
	licenseJSON, err := json.Marshal(licenseFileData)
	if err != nil {
		return nil, "", "", i18n.NewI18nError("300009", lang) // 许可证文件生成失败
	}

	// 使用RSA数字签名
	encryptedData, err := s.signLicenseFile(licenseJSON)
	if err != nil {
		return nil, "", "", i18n.NewI18nError("300009", lang) // 许可证文件生成失败
	}

	// 生成文件名
	fileName := fmt.Sprintf("license_%s.lic", license.LicenseKey)

	return encryptedData, fileName, license.LicenseKey, nil
}

// generateLicenseKey 生成许可证密钥
func (s *licenseService) generateLicenseKey() (string, error) {
	// 生成12字节随机数据
	bytes := make([]byte, 12)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}

	// 转换为16进制字符串并格式化
	hex := strings.ToUpper(hex.EncodeToString(bytes))
	return fmt.Sprintf("LIC-DEVICE-%s", hex), nil
}

// ActivateLicense 激活许可证
func (s *licenseService) ActivateLicense(ctx context.Context, req *models.ActivateRequest, clientIP string) (*models.ActivateResponse, error) {
	lang := pkgcontext.GetLanguageFromContext(ctx)

	// 参数验证
	if req == nil {
		return nil, i18n.NewI18nError("900001", lang)
	}

	// 兼容“产品激活码”形式：{授权码}&{payload}
	// 激活流程只需要授权码本体，不依赖payload。
	req.AuthorizationCode = strings.TrimSpace(req.AuthorizationCode)
	if idx := strings.Index(req.AuthorizationCode, "&"); idx > 0 {
		req.AuthorizationCode = strings.TrimSpace(req.AuthorizationCode[:idx])
	}

	if req.AuthorizationCode == "" {
		return nil, i18n.NewI18nError("900001", lang)
	}

	auth, err := s.licenseRepo.GetAuthorizationCodeByCode(ctx, req.AuthorizationCode)
	if errors.Is(err, repository.ErrAuthorizationCodeNotFound) {
		return nil, i18n.NewI18nError("300001", lang)
	}
	if err != nil {
		return nil, i18n.NewI18nError("900004", lang, err.Error())
	}

	// 锁定授权码行，在同一个事务中核对状态、保留名额并写入。
	var response *models.ActivateResponse
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var authCode models.AuthorizationCode
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND code = ?", auth.ID, req.AuthorizationCode).First(&authCode).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return i18n.NewI18nError("300001", lang)
			}
			return err
		}
		now := time.Now()
		if authCode.IsLocked {
			return i18n.NewI18nError("300003", lang)
		}
		if now.Before(authCode.StartDate) || now.After(authCode.EndDate) {
			return i18n.NewI18nError("300001", lang)
		}

		var count int64
		if err := tx.Model(&models.License{}).
			Where("authorization_code_id = ? AND status = ?", authCode.ID, "active").
			Count(&count).Error; err != nil {
			return err
		}

		// 检查是否已存在相同硬件指纹的许可证
		var existingLicense models.License
		err := tx.Select("id").Where("authorization_code_id = ? AND hardware_fingerprint = ?",
			authCode.ID, req.HardwareFingerprint).First(&existingLicense).Error
		if err == nil {
			// 使用主键锁定已有行，避免为无记录设备在索引范围加间隙锁。
			id := existingLicense.ID
			err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				First(&existingLicense, "id = ?", id).Error
		}

		if err == nil {
			if existingLicense.Status == "revoked" {
				return i18n.NewI18nError("300007", lang)
			}
			if existingLicense.Status != "active" {
				if count >= int64(authCode.MaxActivations) {
					return repository.ErrLicenseNotFound
				}
				existingLicense.Status = "active"
			}
			existingLicense.ActivationIP = &clientIP
			now := time.Now()
			existingLicense.ActivatedAt = &now
			existingLicense.LastHeartbeat = &now
			existingLicense.LastOnlineIP = &clientIP

			if err := tx.Save(&existingLicense).Error; err != nil {
				return err
			}

			// 生成许可证文件
			licenseFile, err := s.generateLicenseFileContent(&existingLicense, &authCode)
			if err != nil {
				return err
			}

			response = &models.ActivateResponse{
				LicenseKey:        existingLicense.LicenseKey,
				LicenseFile:       licenseFile,
				HeartbeatInterval: 300, // 5分钟
			}
			return nil
		} else if err != gorm.ErrRecordNotFound {
			return err
		}

		if count >= int64(authCode.MaxActivations) {
			return repository.ErrLicenseNotFound // 使用已有错误，表示激活数量已达上限
		}

		// 生成新的许可证
		licenseKey, err := s.generateLicenseKey()
		if err != nil {
			return err
		}

		license := &models.License{
			LicenseKey:          licenseKey,
			AuthorizationCodeID: authCode.ID,
			CustomerID:          authCode.CustomerID,
			HardwareFingerprint: req.HardwareFingerprint,
			ActivationIP:        &clientIP,
			Status:              "active",
			ActivatedAt:         &now,
			LastHeartbeat:       &now,
			LastOnlineIP:        &clientIP,
		}

		// 设置设备信息
		if req.DeviceInfo != nil {
			deviceInfoBytes, err := json.Marshal(req.DeviceInfo)
			if err == nil {
				license.DeviceInfo = models.JSON(deviceInfoBytes)
			}
		}

		if err := tx.Create(license).Error; err != nil {
			return err
		}

		// 生成许可证文件
		licenseFile, err := s.generateLicenseFileContent(license, &authCode)
		if err != nil {
			return err
		}

		response = &models.ActivateResponse{
			LicenseKey:        license.LicenseKey,
			LicenseFile:       licenseFile,
			HeartbeatInterval: 300,
		}
		return nil
	})

	if err != nil {
		var business *i18n.I18nError
		if errors.As(err, &business) {
			return nil, business
		}
		if errors.Is(err, repository.ErrLicenseNotFound) {
			return nil, i18n.NewI18nError("300004", lang) // 激活数量已达上限
		}
		return nil, i18n.NewI18nError("900004", lang, err.Error())
	}

	return response, nil
}

// Heartbeat 心跳检测
func (s *licenseService) Heartbeat(ctx context.Context, req *models.HeartbeatRequest, clientIP string) (*models.HeartbeatResponse, error) {
	lang := pkgcontext.GetLanguageFromContext(ctx)

	// 参数验证
	if req == nil {
		return nil, i18n.NewI18nError("900001", lang)
	}

	// 获取许可证信息
	license, err := s.licenseRepo.GetLicenseByKey(ctx, req.LicenseKey)
	if err != nil {
		if errors.Is(err, repository.ErrLicenseNotFound) {
			return nil, i18n.NewI18nError("300006", lang) // 许可证不存在
		}
		return nil, i18n.NewI18nError("900004", lang, err.Error())
	}

	if !strings.EqualFold(strings.TrimSpace(req.HardwareFingerprint), strings.TrimSpace(license.HardwareFingerprint)) {
		return nil, i18n.NewI18nError("300005", lang)
	}

	// 检查许可证状态
	if license.Status == "revoked" {
		return nil, i18n.NewI18nError("300007", lang) // 许可证已被撤销
	}

	if license.Status != "active" {
		return &models.HeartbeatResponse{Status: license.Status}, nil
	}

	now := time.Now()
	updates := map[string]interface{}{"last_heartbeat": now, "last_online_ip": clientIP}
	if req.UsageData != nil {
		// 硬件配置不变，客户端只在启动后首次成功心跳时上报，之后沿用库里上一份。
		if _, ok := req.UsageData["hardware"]; !ok && len(license.UsageData) > 0 {
			var previous struct {
				Hardware json.RawMessage `json:"hardware"`
			}
			if json.Unmarshal(license.UsageData, &previous) == nil && len(previous.Hardware) > 0 {
				req.UsageData["hardware"] = previous.Hardware
			}
		}
		if data, err := json.Marshal(req.UsageData); err == nil {
			updates["usage_data"] = models.JSON(data)
		}
	}

	var licenseFile *string
	if auth := license.AuthorizationCode; auth != nil {
		var clientConfigTime time.Time
		if req.ConfigUpdatedAt != nil {
			clientConfigTime, _ = time.Parse(time.RFC3339Nano, *req.ConfigUpdatedAt)
		}
		// 签名载荷内记录配置版本，旧授权没有版本也能同步。
		if auth.UpdatedAt.After(clientConfigTime) {
			license.ConfigUpdatedAt = &auth.UpdatedAt
			file, err := s.generateLicenseFileContent(license, auth)
			if err != nil {
				return nil, i18n.NewI18nError("900004", lang, err.Error())
			}
			licenseFile = &file
			updates["config_updated_at"] = auth.UpdatedAt
		}
	}

	if err := s.licenseRepo.UpdateActiveHeartbeat(ctx, license.ID, updates); err != nil {
		if errors.Is(err, repository.ErrLicenseNotFound) {
			current, lookupErr := s.licenseRepo.GetLicenseByKey(ctx, req.LicenseKey)
			if lookupErr == nil {
				if current.Status == "revoked" {
					return nil, i18n.NewI18nError("300007", lang)
				}
				return &models.HeartbeatResponse{Status: current.Status}, nil
			}
			if errors.Is(lookupErr, repository.ErrLicenseNotFound) {
				return nil, i18n.NewI18nError("300006", lang)
			}
			err = lookupErr
		}
		return nil, i18n.NewI18nError("900004", lang, err.Error())
	}

	var deviceOp *models.DeviceOp
	if req.DeviceOpsReady && s.deviceOps != nil {
		deviceOp = s.deviceOps.Claim(license.ID)
	}

	response := &models.HeartbeatResponse{
		Status:            license.Status,
		ConfigUpdated:     licenseFile != nil,
		LicenseFile:       licenseFile,
		HeartbeatInterval: 300,
		DeviceOp:          deviceOp,
	}

	return response, nil
}

// generateLicenseFileContent 生成许可证文件内容
func (s *licenseService) generateLicenseFileContent(license *models.License, authCode *models.AuthorizationCode) (string, error) {
	// 构建许可证文件内容
	licenseFileData := map[string]interface{}{
		"license_key":           license.LicenseKey,
		"authorization_code_id": license.AuthorizationCodeID,
		"hardware_fingerprint":  license.HardwareFingerprint,
		"status":                license.Status,
		"activated_at":          license.ActivatedAt,
		"config_updated_at":     license.ConfigUpdatedAt,
		"generated_at":          time.Now().Format(time.RFC3339),
	}

	if authCode != nil {
		licenseFileData["config_updated_at"] = authCode.UpdatedAt
		licenseFileData["authorization_code"] = authCode.Code
		licenseFileData["start_date"] = authCode.StartDate
		licenseFileData["end_date"] = authCode.EndDate
		licenseFileData["max_activations"] = authCode.MaxActivations

		// 包含功能配置等
		if featureConfig := parseJSONField(authCode.FeatureConfig); len(featureConfig) > 0 {
			licenseFileData["feature_config"] = featureConfig
		}

		if usageLimits := parseJSONField(authCode.UsageLimits); len(usageLimits) > 0 {
			licenseFileData["usage_limits"] = usageLimits
		}

		if customParameters := parseJSONField(authCode.CustomParameters); len(customParameters) > 0 {
			licenseFileData["custom_parameters"] = customParameters
		}
	}

	// 序列化
	licenseJSON, err := json.Marshal(licenseFileData)
	if err != nil {
		return "", err
	}

	// 使用RSA数字签名
	encryptedData, err := s.signLicenseFile(licenseJSON)
	if err != nil {
		return "", err
	}

	return string(encryptedData), nil
}

// loadRSAPrivateKey 加载RSA私钥（懒加载）
func (s *licenseService) loadRSAPrivateKey() (*utils.RSAPrivateKey, error) {
	s.rsaKeyMu.Lock()
	defer s.rsaKeyMu.Unlock()
	if s.rsaPrivateKey != nil {
		return s.rsaPrivateKey, nil
	}

	cfg := config.GetConfig()
	if cfg == nil {
		return nil, fmt.Errorf("configuration not initialized")
	}

	privateKeyPath := cfg.License.RSA.PrivateKeyPath
	if privateKeyPath == "" {
		return nil, fmt.Errorf("RSA private key path not configured")
	}

	key, err := utils.LoadRSAPrivateKeyFromFile(privateKeyPath)
	if err != nil {
		return nil, fmt.Errorf("加载RSA私钥失败: %w", err)
	}

	s.rsaPrivateKey = key
	return key, nil
}

// signLicenseFile 使用RSA数字签名许可证文件
func (s *licenseService) signLicenseFile(data []byte) ([]byte, error) {
	// 加载RSA私钥
	privateKey, err := s.loadRSAPrivateKey()
	if err != nil {
		return nil, fmt.Errorf("加载RSA私钥失败: %w", err)
	}

	// 对数据进行数字签名
	signature, err := privateKey.SignData(data)
	if err != nil {
		return nil, fmt.Errorf("签名失败: %w", err)
	}

	// 构建签名后的许可证文件结构
	licenseWithSignature := map[string]interface{}{
		"data":      string(data), // 原始数据（JSON字符串）
		"signature": signature,    // 数字签名
		"algorithm": "RSA-PSS-SHA256",
	}

	// 序列化为JSON
	licenseJSON, err := json.Marshal(licenseWithSignature)
	if err != nil {
		return nil, fmt.Errorf("序列化失败: %w", err)
	}

	// 使用base64编码
	encoded := base64.StdEncoding.EncodeToString(licenseJSON)

	return []byte(encoded), nil
}

// parseJSONField 将数据库中的 JSON 字段解析为 map，兼容被字符串包裹的情况
func parseJSONField(raw models.JSON) map[string]interface{} {
	if len(raw) == 0 {
		return nil
	}

	var result map[string]interface{}
	if err := json.Unmarshal(raw, &result); err == nil {
		return result
	}

	// 兼容字段以字符串形式保存 JSON 的情况，例如 "\"{\\\"key\\\":123}\""
	var rawString string
	if err := json.Unmarshal(raw, &rawString); err != nil {
		return nil
	}

	if err := json.Unmarshal([]byte(rawString), &result); err != nil {
		return nil
	}
	return result
}

// GetStatsOverview returns dashboard overview statistics
func (s *licenseService) GetStatsOverview(ctx context.Context) (*models.StatsOverviewResponse, error) {
	lang := pkgcontext.GetLanguageFromContext(ctx)

	// Load heartbeat timeout config
	cfg := config.GetConfig()
	offlineTimeout := time.Duration(cfg.License.HeartbeatTimeout) * time.Second

	now := time.Now()
	onlineThreshold := now.Add(-offlineTimeout)

	// Time boundaries
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	yesterdayStart := todayStart.AddDate(0, 0, -1)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	expire7d := now.AddDate(0, 0, 7)
	expire30d := now.AddDate(0, 0, 30)

	type authorizationStats struct {
		TotalAuthCodes     int64 `gorm:"column:total_auth_codes"`
		MonthNewAuthCodes  int64 `gorm:"column:month_new_auth_codes"`
		ExpiringIn7Days    int64 `gorm:"column:expiring_in_7days"`
		ExpiringIn30Days   int64 `gorm:"column:expiring_in_30days"`
		PreviousTotalCodes int64 `gorm:"column:previous_total_codes"`
	}
	type licenseStats struct {
		ActiveLicenses         int64 `gorm:"column:active_licenses"`
		TodayNewLicenses       int64 `gorm:"column:today_new_licenses"`
		YesterdayNewLicenses   int64 `gorm:"column:yesterday_new_licenses"`
		AbnormalAlerts         int64 `gorm:"column:abnormal_alerts"`
		PreviousActiveLicenses int64 `gorm:"column:previous_active_licenses"`
	}

	var authorizationData authorizationStats
	if err := s.db.WithContext(ctx).Model(&models.AuthorizationCode{}).Select(`
		COUNT(*) AS total_auth_codes,
		COALESCE(SUM(CASE WHEN created_at >= ? THEN 1 ELSE 0 END), 0) AS month_new_auth_codes,
		COALESCE(SUM(CASE WHEN end_date > ? AND end_date <= ? AND is_locked = false THEN 1 ELSE 0 END), 0) AS expiring_in_7days,
		COALESCE(SUM(CASE WHEN end_date > ? AND end_date <= ? AND is_locked = false THEN 1 ELSE 0 END), 0) AS expiring_in_30days,
		COALESCE(SUM(CASE WHEN created_at < ? THEN 1 ELSE 0 END), 0) AS previous_total_codes`,
		monthStart, now, expire7d, now, expire30d, monthStart).
		Scan(&authorizationData).Error; err != nil {
		return nil, i18n.NewI18nError("900004", lang, err.Error())
	}

	var licenseData licenseStats
	if err := s.db.WithContext(ctx).Model(&models.License{}).Select(`
		COALESCE(SUM(CASE WHEN status = 'active' THEN 1 ELSE 0 END), 0) AS active_licenses,
		COALESCE(SUM(CASE WHEN created_at >= ? THEN 1 ELSE 0 END), 0) AS today_new_licenses,
		COALESCE(SUM(CASE WHEN created_at >= ? AND created_at < ? THEN 1 ELSE 0 END), 0) AS yesterday_new_licenses,
		COALESCE(SUM(CASE WHEN status = 'active' AND ((last_heartbeat IS NOT NULL AND last_heartbeat < ?) OR (last_heartbeat IS NULL AND created_at < ?)) THEN 1 ELSE 0 END), 0) AS abnormal_alerts,
		COALESCE(SUM(CASE WHEN status = 'active' AND created_at < ? THEN 1 ELSE 0 END), 0) AS previous_active_licenses`,
		todayStart, yesterdayStart, todayStart, onlineThreshold, onlineThreshold, monthStart).
		Scan(&licenseData).Error; err != nil {
		return nil, i18n.NewI18nError("900004", lang, err.Error())
	}

	stats := models.StatsOverviewResponse{
		TotalAuthCodes:       authorizationData.TotalAuthCodes,
		ActiveLicenses:       licenseData.ActiveLicenses,
		TodayNewLicenses:     licenseData.TodayNewLicenses,
		YesterdayNewLicenses: licenseData.YesterdayNewLicenses,
		MonthNewAuthCodes:    authorizationData.MonthNewAuthCodes,
		ExpiringIn7Days:      authorizationData.ExpiringIn7Days,
		ExpiringIn30Days:     authorizationData.ExpiringIn30Days,
		AbnormalAlerts:       licenseData.AbnormalAlerts,
	}
	if authorizationData.PreviousTotalCodes > 0 {
		stats.GrowthRate.AuthCodesMoM = float64(stats.TotalAuthCodes-authorizationData.PreviousTotalCodes) / float64(authorizationData.PreviousTotalCodes) * 100
	} else if stats.TotalAuthCodes > 0 {
		stats.GrowthRate.AuthCodesMoM = 100
	}
	if licenseData.PreviousActiveLicenses > 0 {
		stats.GrowthRate.LicensesMoM = float64(stats.ActiveLicenses-licenseData.PreviousActiveLicenses) / float64(licenseData.PreviousActiveLicenses) * 100
	} else if stats.ActiveLicenses > 0 {
		stats.GrowthRate.LicensesMoM = 100
	}

	return &stats, nil
}
