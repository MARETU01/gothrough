package service

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/MARETU01/gothrough/internal/config"
	"github.com/MARETU01/gothrough/internal/model"
)

const (
	ClipboardMaxBytes   = 64 * 1024
	ClipboardMaxEntries = 100
)

var (
	ErrClipboardText     = errors.New("文本不能为空，且不能超过 64 KiB")
	ErrClipboardNotFound = errors.New("剪贴板记录不存在")
)

// ClipboardService owns a bounded, newest-first history. Mutations are committed
// to a temporary file and atomically renamed before becoming visible in memory.
type ClipboardService struct {
	mu            sync.RWMutex
	path          string
	root          *os.Root
	entries       []model.ClipboardEntry
	body          string
	etag          string
	imageDir      string
	imageSettings config.ClipboardImageSettings
	imageSlot     chan struct{}
	thumbnailMu   sync.Mutex
	thumbnails    map[string][]byte
}

func NewClipboardService(dir string, options ...config.ClipboardImageSettings) (*ClipboardService, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return newClipboardService(dir, nil, options)
}

func NewClipboardServiceWithRoot(root *os.Root, options ...config.ClipboardImageSettings) (*ClipboardService, error) {
	return newClipboardService(root.Name(), root, options)
}

func newClipboardService(dir string, root *os.Root, options []config.ClipboardImageSettings) (*ClipboardService, error) {
	s := &ClipboardService{
		root:    root,
		path:    filepath.Join(dir, "history.json"),
		entries: []model.ClipboardEntry{},
	}
	s.imageDir = filepath.Join(dir, "images")
	s.imageSettings = config.DefaultClipboardImageSettings()
	if len(options) > 0 && options[0] != (config.ClipboardImageSettings{}) {
		s.imageSettings = options[0]
	}
	if err := s.imageSettings.Validate(); err != nil {
		return nil, err
	}
	s.imageSlot = make(chan struct{}, 1)
	s.thumbnails = make(map[string][]byte)
	if root == nil {
		var err error
		root, err = openDirectoryRoot(dir)
		if err != nil {
			return nil, err
		}
		defer root.Close()
	}
	if err := root.MkdirAll("images", 0700); err != nil {
		return nil, err
	}
	f, _, err := openRegularFile(root, "history.json")
	if errors.Is(err, os.ErrNotExist) {
		s.updateSnapshot()
		// No committed history means every owned image is unreferenced.
		s.cleanupOrphanImages()
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// JSON may encode one byte as six characters (e.g. an escaped control).
	data, err := io.ReadAll(io.LimitReader(f, ClipboardMaxBytes*6*ClipboardMaxEntries+65537))
	if err != nil {
		return nil, err
	}
	if len(data) > ClipboardMaxBytes*6*ClipboardMaxEntries+65536 {
		return nil, fmt.Errorf("剪贴板历史文件过大")
	}
	if err := json.Unmarshal(data, &s.entries); err != nil {
		return nil, fmt.Errorf("读取剪贴板历史: %w", err)
	}
	if len(s.entries) > ClipboardMaxEntries {
		return nil, fmt.Errorf("剪贴板历史记录过多")
	}
	seen := make(map[string]bool)
	for i, entry := range s.entries {
		// Normalize stored text records at the persistence boundary, never in clients.
		if entry.Type == "" {
			entry.Type = "text"
			s.entries[i].Type = "text"
		}
		_, dateErr := time.Parse(time.RFC3339Nano, entry.CreatedAt)
		valid := entry.Type == "text" && validClipboardText(entry.Text) && entry.Image == (model.ClipboardImage{})
		if entry.Type == "image" {
			valid = s.validStoredImage(entry)
		}
		if entry.ID == "" || seen[entry.ID] || !valid || dateErr != nil {
			return nil, fmt.Errorf("剪贴板历史记录无效")
		}
		seen[entry.ID] = true
	}
	if s.entries == nil {
		s.entries = []model.ClipboardEntry{}
	}
	s.updateSnapshot()
	s.cleanupOrphanImages()
	return s, nil
}

// Snapshot returns an immutable JSON representation and its matching validator.
// Both are replaced together, only after a mutation has been persisted.
func (s *ClipboardService) Snapshot() (body, etag string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.body, s.etag
}

func (s *ClipboardService) updateSnapshot() {
	// ClipboardEntry contains only JSON-compatible scalar fields.
	data, _ := json.Marshal(struct {
		Entries []model.ClipboardEntry `json:"entries"`
	}{s.entries})
	s.body = string(data)
	s.etag = fmt.Sprintf(`"%x"`, sha256.Sum256(data))
}

func validClipboardText(text string) bool {
	return utf8.ValidString(text) && strings.TrimSpace(text) != "" && len(text) <= ClipboardMaxBytes
}

func (s *ClipboardService) List() []model.ClipboardEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]model.ClipboardEntry{}, s.entries...)
}

func (s *ClipboardService) Create(text string) (model.ClipboardEntry, error) {
	if !validClipboardText(text) {
		return model.ClipboardEntry{}, ErrClipboardText
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := model.ClipboardEntry{
		ID:        uuid.NewV7().String(),
		Type:      "text",
		Text:      text,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	next := make([]model.ClipboardEntry, 1, ClipboardMaxEntries)
	next[0] = entry
	next = append(next, s.entries[:min(len(s.entries), ClipboardMaxEntries-1)]...)
	if err := s.commit(next); err != nil {
		return model.ClipboardEntry{}, err
	}
	return entry, nil
}

func (s *ClipboardService) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, entry := range s.entries {
		if entry.ID != id {
			continue
		}
		next := append([]model.ClipboardEntry{}, s.entries[:i]...)
		next = append(next, s.entries[i+1:]...)
		if err := s.commit(next); err != nil {
			return err
		}
		return nil
	}
	return ErrClipboardNotFound
}

func (s *ClipboardService) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := []model.ClipboardEntry{}
	if err := s.commit(next); err != nil {
		return err
	}
	return nil
}

// Called with mu held. Publish metadata first; a failed cleanup leaves only an
// orphan, which is retried on startup, never a committed entry with no file.
func (s *ClipboardService) commit(next []model.ClipboardEntry) error {
	if err := s.save(next); err != nil {
		return err
	}
	previous := s.entries
	s.entries = next
	s.updateSnapshot()
	retained := make(map[string]bool, len(next))
	for _, entry := range next {
		retained[entry.ID] = true
	}
	for _, entry := range previous {
		if entry.Type == "image" && !retained[entry.ID] {
			s.removeImage(entry.ID + ".png")
			delete(s.thumbnails, entry.ID)
		}
	}
	return nil
}

func (s *ClipboardService) save(entries []model.ClipboardEntry) error {
	write := func(writer io.Writer) error {
		return json.NewEncoder(writer).Encode(entries)
	}
	if s.root != nil {
		return writeClipboardRootFile(s.root, "history.json", ".history-*.tmp", write)
	}
	return writeClipboardFile(s.path, ".history-*.tmp", write)
}
