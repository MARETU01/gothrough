package router

import (
	"context"
	"log/slog"

	"github.com/MARETU01/gothrough/internal/config"
	"github.com/MARETU01/gothrough/internal/handler"
	"github.com/MARETU01/gothrough/internal/logging"

	"github.com/gin-gonic/gin"
)

// Router shares authentication state across the HTTP listeners.
type Router struct {
	*gin.Engine
	auth *accessAuth
}

// SetupRouter registers the API and web routes.
func SetupRouter(
	h *handler.UploadHandler,
	files *handler.FileHandler,
	clipboard *handler.ClipboardHandler,
	logSettings config.LoggingSettings,
	authSettings ...config.AuthSettings,
) *Router {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(logging.HTTP(slog.Default(), logSettings), logging.Recovery())

	api := r.Group("/api")
	settings := config.AuthSettings{}
	if len(authSettings) > 0 {
		settings = authSettings[0]
	}

	// Gin trusts every proxy by default. Only explicit, validated proxy addresses
	// may supply forwarding headers for the login source limiter.
	if err := r.SetTrustedProxies(settings.TrustedProxies); err != nil {
		_ = r.SetTrustedProxies(nil)
		slog.Error("可信代理配置无效，已禁用转发头", "error", err)
	}

	auth := newAccessAuth(settings.Password)
	api.Use(auth.sameOrigin)
	api.GET("/auth/status", auth.status)
	api.POST("/auth/login", auth.login)
	api.POST("/auth/logout", auth.logout)

	api.Use(auth.requireSession)
	downloads := handler.DownloadLimits(handler.MaxConcurrentDownloads, handler.DownloadIdleTimeout)
	archives := handler.DownloadLimits(2, handler.DownloadIdleTimeout)
	{
		api.POST("/upload/init", func(c *gin.Context) {
			value, _ := c.Get(uploadOwnerContext)
			owner, _ := value.(context.Context)
			h.UploadInitForOwner(c, owner)
		})
		api.POST("/upload/chunk", h.UploadChunk)
		api.GET("/upload/status/:session_id", h.UploadStatus)
		api.POST("/upload/complete", h.UploadComplete)
		api.POST("/upload/cancel", h.UploadCancel)

		api.GET("/files", files.ListFiles)
		api.GET("/batch-download", downloads, archives, files.DownloadSelection)
		api.POST("/file-change", files.ChangeFile)
		api.POST("/batch-delete", files.DeleteSelection)
		api.GET("/files/*filename", downloads, files.DownloadUpload)

		api.PUT("/files/*filename", files.EditText)
		api.GET("/text-saves/:operation_id", files.TextSaveStatus)

		api.PUT("/spreadsheets/*filename", files.EditSpreadsheet)
		api.GET("/spreadsheet-saves/:operation_id", files.SpreadsheetSaveStatus)
		api.GET("/disk-info", files.DiskInfo)
	}

	clipboardAPI := api.Group("/clipboard", clipboard.RequireAvailable)
	clipboardAPI.GET("", clipboard.List)
	clipboardAPI.GET("/image-config", clipboard.ImageConfig)
	clipboardAPI.POST("/image", clipboard.CreateImage)
	clipboardAPI.GET("/:id/image", downloads, clipboard.Image)
	clipboardAPI.POST("", clipboard.Create)
	clipboardAPI.DELETE("", clipboard.Clear)
	clipboardAPI.DELETE("/:id", clipboard.Delete)

	setupWeb(r)
	return &Router{Engine: r, auth: auth}
}
