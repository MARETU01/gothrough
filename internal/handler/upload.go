package handler

import (
	"context"
	"errors"
	"io"
	"math"
	"mime"
	"net/http"
	"strconv"
	"time"
	"uuid"

	"github.com/MARETU01/gothrough/internal/logging"
	"github.com/MARETU01/gothrough/internal/model"
	"github.com/MARETU01/gothrough/internal/service"

	"github.com/gin-gonic/gin"
)

type UploadHandler struct {
	files   *service.FileService
	streams chan struct{}
}

func NewUploadHandler(files *service.FileService) *UploadHandler {
	return &UploadHandler{files: files, streams: make(chan struct{}, service.MaxConcurrentChunks)}
}

// 初始化分块上传
func (h *UploadHandler) UploadInit(c *gin.Context) {
	h.UploadInitForOwner(c, nil)
}

func (h *UploadHandler) UploadInitForOwner(c *gin.Context, owner context.Context) {
	var req model.UploadInitRequest
	if err := BindLimitedJSON(c, &req, 64*1024); err != nil {
		invalidJSON(c, err, "INVALID_UPLOAD", "无效的上传请求")
		return
	}
	if req.Filename == "" || req.TotalSize == nil || *req.TotalSize < 0 || *req.TotalSize > service.MaxUploadSize {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":  "INVALID_UPLOAD",
			"error": "缺少 filename 或 total_size",
		})
		return
	}

	session, err := h.files.InitSessionForOwner(model.InitRequest{
		Filename:     req.Filename,
		RelativePath: req.RelativePath,
		TotalSize:    *req.TotalSize,
	}, owner)
	if err != nil {
		uploadError(c, err)
		return
	}
	withUploadSession(c, session.SessionID)
	logging.FromContext(c.Request.Context()).Info("上传会话已创建",
		"event", "upload.started",
		"size_bytes", session.TotalSize,
		"total_chunks", session.TotalChunks,
	)

	c.JSON(http.StatusOK, gin.H{
		"session_id":     session.SessionID,
		"chunk_size":     session.ChunkSize,
		"total_chunks":   session.TotalChunks,
		"final_filename": session.FinalFilename,
	})
}

// 上传单个分块
func (h *UploadHandler) UploadChunk(c *gin.Context) {
	mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || mediaType != "application/octet-stream" {
		respondError(c, nil, http.StatusUnsupportedMediaType, "UNSUPPORTED_UPLOAD_TYPE", "分块上传仅支持 application/octet-stream")
		return
	}
	select {
	case h.streams <- struct{}{}:
		defer func() { <-h.streams }()
	default:
		uploadError(c, service.ErrBusy)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, service.ChunkSize)
	if c.Request.ContentLength > service.ChunkSize {
		respondError(c, nil, http.StatusRequestEntityTooLarge, "CHUNK_TOO_LARGE", "分块超过大小限制")
		return
	}
	index, err := strconv.Atoi(c.Query("chunk_index"))
	if err != nil {
		respondError(c, nil, http.StatusBadRequest, "INVALID_CHUNK_INDEX", "无效的 chunk_index")
		return
	}
	h.writeChunk(c, c.Query("session_id"), index, c.Request.Body)
}

func (h *UploadHandler) writeChunk(c *gin.Context, id string, index int, body io.Reader) {
	withUploadSession(c, id)
	logging.WithRequestFields(c, "chunk_index", index)
	controller := http.NewResponseController(c.Writer)
	count, err := h.files.WriteChunkInterruptible(id, index, body, func() {
		_ = controller.SetReadDeadline(time.Now())
	})
	if err != nil {
		uploadError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"session_id": id, "chunk_index": index, "received": count})
}

// 查询上传进度
func (h *UploadHandler) UploadStatus(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	sessionID := c.Param("session_id")
	withUploadSession(c, sessionID)
	state, err := h.files.LookupUpload(sessionID)
	if err != nil {
		uploadError(c, err)
		return
	}
	if state.Completion != nil {
		completedResponse(c, *state.Completion)
		return
	}
	session := state.Session

	progress := 100.0
	if session.TotalChunks > 0 {
		progress = float64(session.ReceivedCount()) / float64(session.TotalChunks) * 100
	}
	sortedChunks := session.ReceivedChunks

	c.JSON(http.StatusOK, gin.H{
		"status":            "uploading",
		"session_id":        sessionID,
		"final_filename":    session.FinalFilename,
		"original_filename": session.OriginalFilename,
		"total_size":        session.TotalSize,
		"chunk_size":        session.ChunkSize,
		"total_chunks":      session.TotalChunks,
		"received_chunks":   sortedChunks,
		"progress":          math.Round(progress*100) / 100,
	})
}

// 完成上传
func (h *UploadHandler) UploadComplete(c *gin.Context) {
	sessionID, ok := sessionIDFromRequest(c)
	if !ok {
		return
	}
	withUploadSession(c, sessionID)
	state, err := h.files.LookupUpload(sessionID)
	if err != nil {
		uploadError(c, err)
		return
	}
	if state.Completion != nil {
		completedResponse(c, *state.Completion)
		return
	}
	session := state.Session

	finalFilename, actualSize, err := h.files.CompleteSession(sessionID)
	if err != nil {
		_ = c.Error(err)
		var missing *service.MissingChunksError
		if errors.As(err, &missing) {
			c.JSON(http.StatusBadRequest, gin.H{
				"code":           "MISSING_CHUNKS",
				"error":          "缺少分块",
				"missing_chunks": missing.Indexes,
				"total_chunks":   missing.Total,
				"received":       missing.Total - len(missing.Indexes),
			})
			return
		}
		status, code, message := uploadErrorDetails(c, err)
		c.JSON(status, gin.H{
			"original_filename": session.OriginalFilename,
			"saved_filename":    session.FinalFilename,
			"status":            "failed",
			"message":           message,
			"code":              code,
			"error":             message,
		})
		return
	}

	if started, parseErr := time.Parse(time.RFC3339, session.CreatedAt); parseErr == nil {
		logging.WithRequestFields(c, "upload_elapsed_ms", max(0, time.Since(started).Milliseconds()))
	}
	logging.FromContext(c.Request.Context()).Info("文件上传已完成",
		"event", "upload.completed",
		"size_bytes", actualSize,
	)
	completedResponse(c, model.UploadCompletion{
		SessionID:        sessionID,
		OriginalFilename: session.OriginalFilename,
		SavedFilename:    finalFilename,
		Size:             actualSize,
	})
}

func completedResponse(c *gin.Context, result model.UploadCompletion) {
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{
		"session_id":        result.SessionID,
		"original_filename": result.OriginalFilename,
		"saved_filename":    result.SavedFilename,
		"size":              result.Size,
		"status":            "success",
		"message":           "上传完成",
	})
}

// 取消上传
func (h *UploadHandler) UploadCancel(c *gin.Context) {
	sessionID, ok := sessionIDFromRequest(c)
	if !ok {
		return
	}
	withUploadSession(c, sessionID)

	if err := h.files.CancelSession(sessionID); err != nil {
		uploadError(c, err)
		return
	}
	logging.FromContext(c.Request.Context()).Info("上传会话已取消", "event", "upload.cancelled")

	c.JSON(http.StatusOK, gin.H{
		"status":     "cancelled",
		"session_id": sessionID,
	})
}

func sessionIDFromRequest(c *gin.Context) (string, bool) {
	var req model.SessionRequest
	if err := BindLimitedJSON(c, &req, 1024); err != nil {
		invalidJSON(c, err, "MISSING_SESSION", "缺少 session_id")
		return "", false
	}
	parsed, err := uuid.Parse(req.SessionID)
	if err != nil || parsed.String() != req.SessionID {
		c.JSON(http.StatusBadRequest, gin.H{"code": "MISSING_SESSION", "error": "缺少 session_id"})
		return "", false
	}
	return req.SessionID, true
}

func uploadError(c *gin.Context, err error) {
	status, code, message := uploadErrorDetails(c, err)
	respondError(c, err, status, code, message)
}

func withUploadSession(c *gin.Context, id string) {
	// Only normalized UUIDs become log fields; arbitrary request values are omitted.
	if parsed, err := uuid.Parse(id); err == nil {
		logging.WithRequestFields(c, "session_id", parsed.String())
	}
}

func uploadErrorDetails(c *gin.Context, err error) (int, string, string) {
	switch {
	case errors.Is(err, service.ErrPathDeleting):
		return http.StatusConflict, "PATH_BUSY", service.ErrPathDeleting.Error()
	case errors.Is(err, service.ErrSession):
		return http.StatusNotFound, "INVALID_SESSION", service.ErrSession.Error()
	case errors.Is(err, service.ErrChunk):
		return http.StatusBadRequest, "INVALID_CHUNK", service.ErrChunk.Error()
	case errors.Is(err, service.ErrPath):
		return http.StatusBadRequest, "INVALID_PATH", service.ErrPath.Error()
	case errors.Is(err, service.ErrPathConflict):
		return http.StatusConflict, "PATH_CONFLICT", service.ErrPathConflict.Error()
	case errors.Is(err, service.ErrBusy):
		return busyErrorDetails(c)
	case requestTooLarge(err):
		return http.StatusRequestEntityTooLarge, "REQUEST_TOO_LARGE", "请求体过大"
	}
	return storageErrorDetails(err, "UPLOAD_FAILED", "上传失败，请稍后重试")
}
