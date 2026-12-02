package service

import (
	"os"
	"sync"
	"uuid"

	"github.com/MARETU01/gothrough/internal/utils"
)

// FileService coordinates upload publication, reservations, editing, deletion,
// and directory reclamation for one storage instance. Mutation admission and
// path reservations share mu; recursive deletion performs tree I/O outside mu.
// Lifecycle and listing locks retain their existing ownership.
//
// Lock order: session.lifecycle -> FileService.mu -> session.mu/listingMu.
// Lookups release FileService.mu before acquiring session.lifecycle. Chunk
// writers hold lifecycle.RLock -> block lock -> session.mu, never FileService.mu.
// Listing scans run under listingScanMu and publish under listingMu after I/O.
// Expiration copies session references under mu, then uses lifecycle.TryLock.
// FileHandler's response cache is independent; it never calls services while locked.
type FileService struct {
	mu                     sync.RWMutex
	sessions               map[string]*transferSession
	completed              map[string]completedSession
	names                  map[string]bool
	deleting               map[string]deletionReservation // guarded by mu
	createdDirs            map[string]os.FileInfo         // guarded by mu; only directories created by this service
	uploadDir              string
	tempDir                string
	uploadRoot             *os.Root // owned by the application storage lifetime
	tempRoot               *os.Root
	slots                  chan struct{}
	spreadsheetSlots       chan struct{}
	saveReceipts           map[string]saveReceipt // guarded by mu
	diskUsage              func(string) (utils.DiskUsage, error)
	listingMu              sync.Mutex
	listingScanMu          sync.Mutex
	listing                *fileListing
	listingVersion         uint64
	listingChanges         uint64 // guarded by listingMu
	deleteVersionNamespace string
	deleteRevisions        map[string]uint64 // guarded by listingMu
	nextDeleteRevision     uint64            // guarded by listingMu
}

func NewFileService(uploadDir, tempDir string) *FileService {
	return &FileService{sessions: make(map[string]*transferSession), completed: make(map[string]completedSession), names: make(map[string]bool), deleting: make(map[string]deletionReservation), createdDirs: make(map[string]os.FileInfo),
		uploadDir: uploadDir, tempDir: tempDir, slots: make(chan struct{}, MaxConcurrentChunks), spreadsheetSlots: make(chan struct{}, 2), saveReceipts: make(map[string]saveReceipt), diskUsage: utils.GetDiskUsage,
		deleteVersionNamespace: uuid.NewV7().String(), deleteRevisions: make(map[string]uint64)}
}

func NewFileServiceWithRoots(upload, temp *os.Root) *FileService {
	s := NewFileService(upload.Name(), temp.Name())
	s.uploadRoot, s.tempRoot = upload, temp
	return s
}

func (s *FileService) openUploadRoot() (*os.Root, error) {
	if s.uploadRoot != nil {
		return s.uploadRoot.OpenRoot(".")
	}
	return openDirectoryRoot(s.uploadDir)
}

func (s *FileService) openTempRoot() (*os.Root, error) {
	if s.tempRoot != nil {
		return s.tempRoot.OpenRoot(".")
	}
	return openDirectoryRoot(s.tempDir)
}

func (s *FileService) tempDiskUsage(temp *os.Root) (utils.DiskUsage, error) {
	if s.tempRoot != nil {
		return utils.GetRootDiskUsage(temp)
	}
	return s.diskUsage(s.tempDir)
}

func (s *FileService) uploadDiskUsage() (utils.DiskUsage, error) {
	if s.uploadRoot != nil {
		return utils.GetRootDiskUsage(s.uploadRoot)
	}
	return utils.GetDiskUsage(s.uploadDir)
}
