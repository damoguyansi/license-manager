package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"license-manager/internal/api/middleware"
	"license-manager/internal/deviceops"
	"license-manager/internal/models"
	"license-manager/internal/repository"
	"license-manager/pkg/i18n"

	"github.com/gin-gonic/gin"
)

// DeviceOpHandler 设备运维：管理员下发、读取目录结果、设备回报。
type DeviceOpHandler struct {
	store       *deviceops.Store
	licenseRepo repository.LicenseRepository
}

func NewDeviceOpHandler(store *deviceops.Store, licenseRepo repository.LicenseRepository) *DeviceOpHandler {
	return &DeviceOpHandler{store: store, licenseRepo: licenseRepo}
}

type deviceOpCreateRequest struct {
	Action string `json:"action" binding:"required,oneof=refresh backup"`
}

// Create 管理员点「刷新实况」/「创建本机备份」：只入内存待办，立即返回。
func (h *DeviceOpHandler) Create(c *gin.Context) {
	lang := middleware.GetLanguage(c)
	var req deviceOpCreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.fail(c, i18n.NewI18nError("900001", lang, err.Error()))
		return
	}

	license, err := h.loadLicense(c, lang)
	if err != nil {
		h.fail(c, err)
		return
	}
	if license.Status == "revoked" {
		h.fail(c, i18n.NewI18nError("300007", lang))
		return
	}

	op, err := h.store.Enqueue(license.ID, req.Action)
	if err != nil {
		h.fail(c, i18n.NewI18nError("900004", lang, err.Error()))
		return
	}

	h.ok(c, lang, models.DeviceOpTriggerResponse{
		Op:    op,
		State: h.store.State(license.ID),
	})
}

// Status 读取当前待办 + 目录里最近一次刷新/备份，供页面随时打开查看。
func (h *DeviceOpHandler) Status(c *gin.Context) {
	lang := middleware.GetLanguage(c)
	license, err := h.loadLicense(c, lang)
	if err != nil {
		h.fail(c, err)
		return
	}
	h.ok(c, lang, h.store.State(license.ID))
}

// History 读取某类结果的历史文件。
func (h *DeviceOpHandler) History(c *gin.Context) {
	lang := middleware.GetLanguage(c)
	license, err := h.loadLicense(c, lang)
	if err != nil {
		h.fail(c, err)
		return
	}

	kind := c.DefaultQuery("type", models.DeviceOpActionRefresh)
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	items, err := h.store.History(license.ID, kind, limit)
	if err != nil {
		h.fail(c, i18n.NewI18nError("900001", lang, err.Error()))
		return
	}
	h.ok(c, lang, items)
}

// Result 设备执行完的独立回报。未知 op 也返回成功，让设备直接丢弃、不重试。
func (h *DeviceOpHandler) Result(c *gin.Context) {
	lang := middleware.GetLanguage(c)
	var req models.DeviceOpResultRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.fail(c, i18n.NewI18nError("900001", lang, err.Error()))
		return
	}

	license, err := h.licenseRepo.GetLicenseByKey(c.Request.Context(), strings.TrimSpace(req.LicenseKey))
	if err != nil {
		if errors.Is(err, repository.ErrLicenseNotFound) {
			h.fail(c, i18n.NewI18nError("300006", lang))
			return
		}
		h.fail(c, i18n.NewI18nError("900004", lang, err.Error()))
		return
	}

	if !strings.EqualFold(strings.TrimSpace(req.HardwareFingerprint), strings.TrimSpace(license.HardwareFingerprint)) {
		h.fail(c, i18n.NewI18nError("300006", lang))
		return
	}

	// 已撤销的授权不改变任何东西，结果直接丢弃。
	if license.Status == "revoked" {
		h.ok(c, lang, gin.H{"ignored": true})
		return
	}

	accepted, err := h.store.Complete(license, &req)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, models.ErrorResponse{
			Code: "900004", Message: i18n.GetErrorMessage("900004", lang),
			Timestamp: time.Now().Format(time.RFC3339),
		})
		return
	}
	h.ok(c, lang, gin.H{"ok": accepted, "ignored": !accepted})
}

func (h *DeviceOpHandler) loadLicense(c *gin.Context, lang string) (*models.License, error) {
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		return nil, i18n.NewI18nError("900001", lang)
	}
	license, err := h.licenseRepo.GetLicenseByID(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, repository.ErrLicenseNotFound) {
			return nil, i18n.NewI18nError("300006", lang)
		}
		return nil, i18n.NewI18nError("900004", lang, err.Error())
	}
	return license, nil
}

func (h *DeviceOpHandler) ok(c *gin.Context, lang string, data interface{}) {
	c.JSON(http.StatusOK, models.APIResponse{
		Code:      "000000",
		Message:   i18n.GetErrorMessage("000000", lang),
		Data:      data,
		Timestamp: time.Now().Format(time.RFC3339),
	})
}

func (h *DeviceOpHandler) fail(c *gin.Context, err error) {
	var i18nErr *i18n.I18nError
	if errors.As(err, &i18nErr) {
		c.JSON(i18nErr.HttpCode, models.ErrorResponse{
			Code:      i18nErr.Code,
			Message:   i18nErr.Message,
			Timestamp: time.Now().Format(time.RFC3339),
		})
		return
	}
	lang := middleware.GetLanguage(c)
	status, code, message := i18n.NewI18nErrorResponse("900004", lang)
	c.JSON(status, models.ErrorResponse{
		Code:      code,
		Message:   message,
		Timestamp: time.Now().Format(time.RFC3339),
	})
}
