package handler

import (
	"errors"
	"os"

	"github.com/MARETU01/gothrough/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *FileHandler) ChangeFile(c *gin.Context) {
	var request service.FileChange
	if err := BindLimitedJSON(c, &request, 64*1024); err != nil {
		invalidJSON(c, err, "INVALID_FILE_CHANGE", service.ErrInvalidChange.Error())
		return
	}
	name, err := h.files.ChangeFile(request)
	if err == nil {
		c.JSON(200, gin.H{"name": name})
		return
	}
	switch {
	case errors.Is(err, service.ErrMoveIncomplete):
		respondError(c, err, 500, "MOVE_INCOMPLETE", service.ErrMoveIncomplete.Error())
	case errors.Is(err, service.ErrInvalidChange):
		respondError(c, err, 400, "INVALID_FILE_CHANGE", service.ErrInvalidChange.Error())
	case errors.Is(err, service.ErrTextType):
		respondError(c, err, 400, "TEXT_TYPE_UNSUPPORTED", service.ErrTextType.Error())
	case errors.Is(err, service.ErrDestinationExists), errors.Is(err, os.ErrExist):
		respondError(c, err, 409, "DESTINATION_EXISTS", service.ErrDestinationExists.Error())
	case errors.Is(err, service.ErrSelectionChanged):
		respondError(c, err, 409, "SOURCE_CHANGED", "文件已变化，请刷新后重试")
	case errors.Is(err, service.ErrPathDeleting), errors.Is(err, os.ErrNotExist), errors.Is(err, service.ErrFileInaccessible):
		status, code, message := selectionErrorDetails(err)
		respondError(c, err, status, code, message)
	default:
		status, code, message := storageErrorDetails(err, "FILE_CHANGE_FAILED", "文件操作失败，请刷新后重试")
		respondError(c, err, status, code, message)
	}
}
