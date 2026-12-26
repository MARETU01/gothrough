package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/MARETU01/gothrough/internal/model"
	"github.com/MARETU01/gothrough/internal/utils"
	"uuid"
)

func nameKey(name string) string { return strings.ToLower(name) }

var (
	ErrSession       = errors.New("无效或已结束的会话")
	ErrChunk         = errors.New("分块索引或大小无效")
	ErrPath          = errors.New("无效的上传相对路径")
	ErrPathConflict  = errors.New("上传路径与已有文件或目录冲突")
	ErrBusy          = errors.New("服务器上传繁忙，请稍后重试")
	ErrMissingChunks = errors.New("缺少分块")

	transferBuffers = sync.Pool{
		New: func() any {
			b := make([]byte, 256*1024)
			return &b
		},
	}
)

type transferSession struct {
	// Lifecycle excludes complete/cancel from active streams. Different blocks write concurrently.
	lifecycle sync.RWMutex
	mu        sync.Mutex
	blocks    [64]sync.Mutex
	info      model.UploadSession
	file      *os.File
	directory os.FileInfo
	owner     context.Context
	stopOwner func() bool // guarded by lifecycle
	closed    bool
	result    *model.UploadCompletion // guarded by lifecycle
	touched   time.Time
}

type MissingChunksError struct {
	Indexes []int
	Total   int
}

func (e *MissingChunksError) Error() string {
	return fmt.Sprintf("%s: 总数=%d, 已收=%d", ErrMissingChunks, e.Total, e.Total-len(e.Indexes))
}

func (e *MissingChunksError) Unwrap() error { return ErrMissingChunks }

func (s *FileService) InitSession(req model.InitRequest) (*model.UploadSession, error) {
	return s.InitSessionForOwner(req, nil)
}

func (s *FileService) InitSessionForOwner(req model.InitRequest, owner context.Context) (*model.UploadSession, error) {
	if len(req.Filename) > 4096 {
		return nil, ErrPath
	}
	if req.TotalSize < 0 || req.TotalSize > MaxUploadSize || req.Filename == "" {
		return nil, ErrChunk
	}

	safeName := utils.SanitizeFilenameKeepUnicode(req.Filename, utils.MaxFilenameBytes)
	if safeName == "" {
		safeName = "upload_" + uuid.NewV7().String()
	}
	if req.RelativePath != "" {
		var err error
		safeName, err = sanitizeUploadPath(req.RelativePath)
		if err != nil {
			return nil, err
		}
	}

	// Reserve paths and prepare directories together, so a concurrent session
	// cannot reserve a file as another session's parent directory.
	s.mu.Lock()
	defer s.mu.Unlock()
	if owner != nil && owner.Err() != nil {
		return nil, ErrSession
	}
	if s.deletionOverlaps(safeName) {
		return nil, ErrPathDeleting
	}

	committed := false
	defer func() {
		if !committed {
			s.cleanupParents(safeName)
		}
	}()
	if len(s.sessions) >= MaxUploadSessions {
		return nil, ErrBusy
	}
	for parent := filepath.Dir(filepath.FromSlash(safeName)); parent != "."; parent = filepath.Dir(parent) {
		if s.names[nameKey(filepath.ToSlash(parent))] {
			return nil, fmt.Errorf("%w: %s 已被另一个上传会话用作文件", ErrPathConflict, filepath.ToSlash(parent))
		}
	}
	if err := s.prepareParent(safeName); err != nil {
		return nil, err
	}

	root, err := s.openUploadRoot()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	name := safeName
	for {
		_, err := root.Lstat(name)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, utils.StorageError("检查目标文件失败", err)
		}
		if !s.names[nameKey(name)] && errors.Is(err, os.ErrNotExist) {
			break
		}
		name = conflictName(safeName)
	}

	if s.tempRoot == nil {
		if err := os.MkdirAll(s.tempDir, 0700); err != nil {
			return nil, utils.StorageError("创建临时上传目录失败", err)
		}
	}
	temp, err := s.openTempRoot()
	if err != nil {
		return nil, err
	}
	defer temp.Close()
	usage, err := s.tempDiskUsage(temp)
	if err != nil {
		return nil, utils.StorageError("查询可用磁盘空间失败", err)
	}
	if uint64(req.TotalSize) > usage.Free {
		return nil, utils.ErrStorageFull
	}
	if err := utils.CheckStorageInRoot(temp, root, filepath.Dir(filepath.FromSlash(name))); err != nil {
		return nil, err
	}

	id := uuid.NewV7().String()
	dir := filepath.Join(s.tempDir, id)
	if err := temp.Mkdir(id, 0700); err != nil {
		return nil, utils.StorageError("创建上传会话目录失败", err)
	}
	directory, err := temp.OpenRoot(id + "/.")
	if err != nil {
		return nil, errors.Join(err, temp.Remove(id))
	}
	defer directory.Close()
	directoryInfo, err := directory.Stat(".")
	if err != nil {
		return nil, errors.Join(err, temp.Remove(id))
	}
	f, err := directory.OpenFile("payload", os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		cleanupErr := temp.Remove(id)
		return nil, errors.Join(
			utils.StorageError("创建上传临时文件失败", err),
			utils.StorageError("清理失败的上传会话失败", cleanupErr),
		)
	}

	// No full-file preallocation; capacity is checked but not reserved.
	chunkSize := int64(ChunkSize)
	chunks := int(req.TotalSize / chunkSize)
	if req.TotalSize%chunkSize != 0 {
		chunks++
	}

	entry := &transferSession{
		file:      f,
		directory: directoryInfo,
		owner:     owner,
		touched:   time.Now(),
		info: model.UploadSession{
			SessionID:        id,
			OriginalFilename: req.Filename,
			FinalFilename:    name,
			TotalSize:        req.TotalSize,
			ChunkSize:        chunkSize,
			TotalChunks:      chunks,
			ChunksDir:        dir,
			CreatedAt:        time.Now().Format(time.RFC3339),
			ReceivedChunks:   []int{},
			ReceivedSet:      make(map[int]bool),
		},
	}

	s.names[nameKey(name)] = true
	s.sessions[id] = entry
	if owner != nil {
		entry.stopOwner = context.AfterFunc(owner, func() {
			if err := s.CancelSession(id); err != nil && !errors.Is(err, ErrSession) {
				slog.Warn("退出后关闭上传会话失败",
					"event", "upload.logout_cleanup_failed",
					"session_id", id,
					"error", err,
				)
			}
		})
	}
	committed = true
	return snapshot(entry), nil
}

func conflictName(name string) string {
	dir, base := filepath.Split(filepath.FromSlash(name))
	return filepath.ToSlash(filepath.Join(dir, utils.FilenameWithSuffix(base, "_"+uuid.NewV7().String(), utils.MaxFilenameBytes)))
}

func (s *FileService) lookup(id string) (*transferSession, error) {
	s.mu.RLock()
	entry := s.sessions[id]
	s.mu.RUnlock()
	if entry == nil {
		return nil, ErrSession
	}
	return entry, nil
}

// A snapshot prevents HTTP encoders and status queries racing live chunk acknowledgements.
func snapshot(entry *transferSession) *model.UploadSession {
	entry.mu.Lock()
	defer entry.mu.Unlock()
	src := entry.info
	src.ReceivedChunks = append([]int{}, entry.info.ReceivedChunks...)
	src.ReceivedSet = make(map[int]bool, len(src.ReceivedChunks))
	for _, index := range src.ReceivedChunks {
		src.ReceivedSet[index] = true
	}
	sort.Ints(src.ReceivedChunks)
	return &src
}

func (s *FileService) GetSession(id string) (*model.UploadSession, error) {
	entry, err := s.lookup(id)
	if err != nil {
		return nil, err
	}
	entry.lifecycle.RLock()
	defer entry.lifecycle.RUnlock()
	if entry.closed {
		return nil, ErrSession
	}
	return snapshot(entry), nil
}

// WriteChunk streams a bounded block directly to its final offset. Only a fully
// received body with verified EOF is acknowledged. Retries never overwrite an acknowledged block.
func (s *FileService) WriteChunk(id string, index int, body io.Reader) (int, error) {
	return s.WriteChunkInterruptible(id, index, body, nil)
}

// The HTTP handler supplies a transport deadline update to wake a blocked read.
func (s *FileService) WriteChunkInterruptible(id string, index int, body io.Reader, interrupt func()) (int, error) {
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		return 0, ErrBusy
	}
	entry, err := s.lookup(id)
	if err != nil {
		return 0, err
	}
	entry.lifecycle.RLock()
	defer entry.lifecycle.RUnlock()
	if entry.closed || entry.ownerRevoked() {
		return 0, ErrSession
	}
	if index < 0 || index >= entry.info.TotalChunks {
		return 0, ErrChunk
	}
	block := &entry.blocks[index%len(entry.blocks)]
	block.Lock()
	defer block.Unlock()
	if entry.ownerRevoked() {
		return 0, ErrSession
	}
	if entry.owner != nil && interrupt != nil {
		finished := make(chan struct{})
		stop := context.AfterFunc(entry.owner, func() {
			interrupt()
			close(finished)
		})
		defer func() {
			// Keep transport access inside the request lifetime.
			if !stop() {
				<-finished
			}
		}()
	}
	expected := min(entry.info.ChunkSize, entry.info.TotalSize-int64(index)*entry.info.ChunkSize)
	entry.mu.Lock()
	received := entry.info.HasChunk(index)
	entry.touched = time.Now()
	entry.mu.Unlock()
	var dst io.Writer = io.NewOffsetWriter(entry.file, int64(index)*entry.info.ChunkSize)
	if received {
		dst = io.Discard
	}
	buffer := transferBuffers.Get().(*[]byte)
	defer transferBuffers.Put(buffer)
	n, err := io.CopyBuffer(dst, io.LimitReader(body, expected), *buffer)
	if entry.ownerRevoked() {
		return 0, ErrSession
	}
	if err != nil {
		return 0, utils.StorageError("接收或写入分块失败", err)
	}
	if n != expected {
		return 0, ErrChunk
	}
	// Probe without writing past the block boundary, including chunked HTTP requests.
	var extra [1]byte
	nExtra, readErr := io.ReadFull(body, extra[:])
	if entry.ownerRevoked() {
		return 0, ErrSession
	}
	if nExtra != 0 || readErr != io.EOF {
		return 0, ErrChunk
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	entry.info.AddChunk(index)
	entry.touched = time.Now()
	return entry.info.ReceivedCount(), nil
}

func (entry *transferSession) ownerRevoked() bool {
	return entry.owner != nil && entry.owner.Err() != nil
}

func (s *FileService) CompleteSession(id string) (string, int64, error) {
	entry, err := s.lookup(id)
	if err != nil {
		if result, ok := s.GetCompletion(id); ok {
			return result.SavedFilename, result.Size, nil
		}
		return "", 0, err
	}
	entry.lifecycle.Lock()
	defer entry.lifecycle.Unlock()
	if entry.closed {
		if entry.result != nil {
			return entry.result.SavedFilename, entry.result.Size, nil
		}
		return "", 0, ErrSession
	}
	if entry.ownerRevoked() {
		return "", 0, ErrSession
	}
	entry.mu.Lock()
	total := entry.info.TotalChunks
	count := entry.info.ReceivedCount()
	if count != total {
		missing := make([]int, 0, total-count)
		for index := range total {
			if !entry.info.HasChunk(index) {
				missing = append(missing, index)
			}
		}
		entry.mu.Unlock()
		return "", 0, &MissingChunksError{Indexes: missing, Total: total}
	}
	entry.mu.Unlock()
	stat, err := entry.file.Stat()
	if err != nil {
		return "", 0, utils.StorageError("读取上传临时文件信息失败", err)
	}
	if stat.Size() != entry.info.TotalSize {
		return "", 0, fmt.Errorf("文件大小校验失败")
	}
	if err := entry.file.Sync(); err != nil {
		return "", 0, utils.StorageError("保存上传文件失败", err)
	}
	// Hard-link publication is atomic and never overwrites an existing file. Both
	// directories must be on the same filesystem (the default configuration is).
	err = func() error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := s.prepareParent(entry.info.FinalFilename); err != nil {
			return err
		}
		root, err := s.openUploadRoot()
		if err != nil {
			return err
		}
		defer root.Close()
		parent, err := root.Open(filepath.ToSlash(filepath.Dir(filepath.FromSlash(entry.info.FinalFilename))) + "/.")
		if err != nil {
			return err
		}
		defer parent.Close()
		temp, err := s.openTempRoot()
		if err != nil {
			return err
		}
		defer temp.Close()
		directory, err := openMatchingDirectory(temp, id, entry.directory)
		if err != nil {
			return err
		}
		defer directory.Close()
		source, err := directory.Open(".")
		if err != nil {
			return err
		}
		defer source.Close()
		// The source name on Unix must still designate the open session payload.
		current, err := directory.Lstat("payload")
		if err != nil {
			return err
		}
		if !os.SameFile(stat, current) {
			return ErrSession
		}
		for {
			s.listingMu.Lock()
			if entry.ownerRevoked() {
				s.listingMu.Unlock()
				return ErrSession
			}
			err := utils.LinkBetweenDirectories(
				entry.file,
				source,
				parent,
				"payload",
				filepath.Base(filepath.FromSlash(entry.info.FinalFilename)),
			)
			if err == nil {
				s.recordPublication(entry.info.FinalFilename)
			}
			s.listingMu.Unlock()
			if !errors.Is(err, os.ErrExist) {
				return err
			}
			delete(s.names, nameKey(entry.info.FinalFilename))
			entry.mu.Lock()
			entry.info.FinalFilename = conflictName(entry.info.FinalFilename)
			s.names[nameKey(entry.info.FinalFilename)] = true
			entry.mu.Unlock()
		}
	}()
	if err != nil {
		return "", 0, utils.StorageError("发布上传文件失败", err)
	}
	entry.result = &model.UploadCompletion{
		SessionID:        id,
		OriginalFilename: entry.info.OriginalFilename,
		SavedFilename:    entry.info.FinalFilename,
		Size:             stat.Size(),
		CreatedAt:        entry.info.CreatedAt,
	}
	s.rememberCompletion(*entry.result)
	if err := s.closeSessionLocked(entry); err != nil {
		slog.Warn("关闭已发布的上传文件失败",
			"event", "upload.close_failed",
			"session_id", id,
			"error", err,
		)
	}
	return entry.info.FinalFilename, stat.Size(), nil
}

func (s *FileService) remove(entry *transferSession) {
	s.mu.Lock()
	delete(s.sessions, entry.info.SessionID)
	delete(s.names, nameKey(entry.info.FinalFilename))
	s.cleanupParents(entry.info.FinalFilename)
	s.mu.Unlock()
	if err := s.removeSessionDirectory(entry); err != nil {
		// The published file is already durable; stale temporary files are removed at startup.
		slog.Warn("清理上传临时文件失败",
			"event", "upload.cleanup_failed",
			"session_id", entry.info.SessionID,
			"error", err,
		)
	}
}

func (s *FileService) removeSessionDirectory(entry *transferSession) error {
	temp, err := s.openTempRoot()
	if err != nil {
		return err
	}
	defer temp.Close()
	id := entry.info.SessionID
	directory, err := openMatchingDirectory(temp, id, entry.directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer directory.Close()
	if err := directory.Remove("payload"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return temp.Remove(id)
}

// The caller must hold entry.lifecycle exclusively. Keep admission/lifecycle
// locking with the caller: expiration must continue using TryLock.
func (s *FileService) closeSessionLocked(entry *transferSession) error {
	entry.closed = true
	if entry.stopOwner != nil {
		entry.stopOwner()
	}
	err := entry.file.Close()
	s.remove(entry)
	return err
}

func (s *FileService) CancelSession(id string) error {
	entry, err := s.lookup(id)
	if err != nil {
		return err
	}
	entry.lifecycle.Lock()
	defer entry.lifecycle.Unlock()
	if entry.closed {
		return ErrSession
	}
	return s.closeSessionLocked(entry)
}

// ExpireIdle is deliberately non-blocking for active streams; their lifecycle
// read lock keeps the payload alive until they finish or disconnect.
func (s *FileService) ExpireIdle(age time.Duration) {
	s.mu.Lock()
	for id, receipt := range s.completed {
		if !time.Now().Before(receipt.expires) {
			delete(s.completed, id)
		}
	}
	entries := make([]*transferSession, 0, len(s.sessions))
	for _, entry := range s.sessions {
		entries = append(entries, entry)
	}
	s.mu.Unlock()
	for _, entry := range entries {
		if !entry.lifecycle.TryLock() {
			continue
		}
		entry.mu.Lock()
		stale := time.Since(entry.touched) > age
		entry.mu.Unlock()
		if stale && !entry.closed {
			if err := s.closeSessionLocked(entry); err != nil {
				slog.Warn("关闭过期上传文件失败",
					"event", "upload.close_failed",
					"session_id", entry.info.SessionID,
					"error", err,
				)
			}
			slog.Info("过期上传会话已清理",
				"event", "upload.expired",
				"session_id", entry.info.SessionID,
				"size_bytes", entry.info.TotalSize,
			)
		}
		entry.lifecycle.Unlock()
	}
	slog.Debug("闲置上传会话检查完成",
		"event", "upload.cleanup_scan",
		"sessions", len(entries),
	)
}

func (s *FileService) Close() {
	s.mu.RLock()
	ids := make([]string, 0, len(s.sessions))
	for id := range s.sessions {
		ids = append(ids, id)
	}
	s.mu.RUnlock()
	closed := 0
	for _, id := range ids {
		if err := s.CancelSession(id); err != nil {
			if !errors.Is(err, ErrSession) {
				slog.Warn("关闭上传会话失败",
					"event", "upload.shutdown_cleanup_failed",
					"session_id", id,
					"error", err,
				)
			}
		} else {
			closed++
		}
	}
	if closed > 0 {
		slog.Info("服务关闭时已释放上传会话",
			"event", "upload.shutdown_cleanup",
			"sessions", closed,
		)
	}
}
