package service

import (
	"maps"
	"slices"
	"time"

	"github.com/MARETU01/gothrough/internal/model"
	"github.com/MARETU01/gothrough/internal/utils"
)

const (
	fileListingTTL    = 2 * time.Second
	maxFileListingTTL = 30 * time.Second
)

type fileListing struct {
	files           []model.FileInfo
	totalSize       int64
	expires         time.Time
	interval        time.Duration
	version         uint64
	browser         *browserIndex
	deleteRevisions map[string]uint64
	directories     map[string][2]uint64
}

func (s *FileService) invalidateFiles() {
	s.listingMu.Lock()
	s.invalidateListingLocked()
	s.listingMu.Unlock()
}

func (s *FileService) invalidateListingLocked() {
	s.listingChanges++
	s.listing = nil
}

// RefreshFiles revalidates external changes on explicit user refresh, retaining
// the generation and browser index when contents have not changed.
func (s *FileService) RefreshFiles() error {
	_, err := s.loadListing(true)
	return err
}

func (s *FileService) cachedFiles() ([]model.FileInfo, int64, error) {
	listing, err := s.loadListing(false)
	if err != nil {
		return nil, 0, err
	}
	return append([]model.FileInfo{}, listing.files...), listing.totalSize, nil
}

// Only scans wait on listingScanMu. Reject any scan that overlapped a
// publication so the returned metadata and deletion revisions match.
func (s *FileService) loadListing(force bool) (*fileListing, error) {
	s.listingMu.Lock()
	if !force && s.listing != nil && time.Now().Before(s.listing.expires) {
		listing := s.listing
		s.listingMu.Unlock()
		return listing, nil
	}
	s.listingMu.Unlock()
	s.listingScanMu.Lock()
	defer s.listingScanMu.Unlock()
	for {
		s.listingMu.Lock()
		previous, changes := s.listing, s.listingChanges
		if !force && previous != nil && time.Now().Before(previous.expires) {
			s.listingMu.Unlock()
			return previous, nil
		}
		s.listingMu.Unlock()
		directories := make(map[string][2]uint64)
		files, size, err := s.scanFiles(directories)
		if err != nil {
			return nil, err
		}
		unchanged := previous != nil && previous.totalSize == size && slices.Equal(previous.files, files) &&
			maps.Equal(previous.directories, directories)
		s.listingMu.Lock()
		if changes != s.listingChanges {
			s.listingMu.Unlock()
			continue
		}
		if unchanged {
			previous.interval = min(maxFileListingTTL, max(fileListingTTL, previous.interval)*2)
			previous.expires = time.Now().Add(previous.interval)
			s.listingMu.Unlock()
			return previous, nil
		}
		s.listingVersion++
		listing := &fileListing{
			files:           files,
			totalSize:       size,
			expires:         time.Now().Add(fileListingTTL),
			interval:        fileListingTTL,
			version:         s.listingVersion,
			deleteRevisions: maps.Clone(s.deleteRevisions),
			directories:     directories,
		}
		s.listing = listing
		s.listingMu.Unlock()
		return listing, nil
	}
}

// FileList is detached from the cache; callers may modify their own copy.
type FileList struct {
	Files            []model.FileInfo `json:"files"`
	TotalSize        int64            `json:"total_size"`
	TotalSizeDisplay string           `json:"total_size_display"`
	HasFiles         bool             `json:"has_files"`
}

// ListingSnapshot retains an immutable file generation. Acquiring it does not
// copy all entries; Data returns an isolated copy only when a consumer needs it.
type ListingSnapshot struct {
	files     []model.FileInfo
	totalSize int64
}

func (snapshot ListingSnapshot) Data() FileList {
	return FileList{
		Files:            append([]model.FileInfo{}, snapshot.files...),
		TotalSize:        snapshot.totalSize,
		TotalSizeDisplay: utils.FormatFileSize(snapshot.totalSize),
		HasFiles:         len(snapshot.files) > 0,
	}
}

// FileListSnapshot returns a read-only snapshot and its generation, independent of HTTP encoding.
func (s *FileService) FileListSnapshot() (ListingSnapshot, uint64, error) {
	listing, err := s.loadListing(false)
	if err != nil {
		return ListingSnapshot{}, 0, err
	}
	return ListingSnapshot{files: listing.files, totalSize: listing.totalSize}, listing.version, nil
}

type StorageInfo struct {
	Files     []model.FileInfo
	TotalSize int64
	Disk      utils.DiskUsage
}

type StorageStats struct {
	TotalFiles int
	TotalSize  int64
	Disk       utils.DiskUsage
}

// StorageStats reads only aggregate metadata, without copying the file list.
func (s *FileService) StorageStats() (StorageStats, error) {
	listing, err := s.loadListing(false)
	if err != nil {
		return StorageStats{}, err
	}
	stats := StorageStats{TotalFiles: len(listing.files), TotalSize: listing.totalSize}
	disk, err := s.uploadDiskUsage()
	stats.Disk = disk
	return stats, err
}

func (s *FileService) StorageInfo() (StorageInfo, error) {
	files, totalSize, err := s.cachedFiles()
	if err != nil {
		return StorageInfo{}, err
	}
	disk, err := s.uploadDiskUsage()
	if err != nil {
		return StorageInfo{}, err
	}
	return StorageInfo{Files: files, TotalSize: totalSize, Disk: disk}, nil
}
