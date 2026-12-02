package service

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/MARETU01/gothrough/internal/model"
	"github.com/MARETU01/gothrough/internal/utils"
)

var ErrFileInaccessible = errors.New("文件不存在或无法访问")

// RelativePath is the shared lexical path policy for reads, edits, and deletion.
// The caller supplies a literal name that the HTTP router has already decoded.
func (s *FileService) RelativePath(filename string) string {
	return utils.SafeUploadRelpath(filename, s.uploadDir)
}

// OpenFile confines the filesystem lookup to this service's upload directory.
// The caller owns the returned handle; the root handle can be released here.
func (s *FileService) OpenFile(filename string) (*os.File, os.FileInfo, error) {
	rel := s.RelativePath(filename)
	if rel == "" {
		return nil, nil, ErrFileInaccessible
	}
	root, err := s.openUploadRoot()
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	file, err := root.OpenFile(rel, rootReadFlags, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrFileInaccessible, err)
	}
	return checkRegularFile(file)
}

func (s *FileService) ListFiles() ([]model.FileInfo, int64, error) {
	return s.scanFiles(nil)
}

func (s *FileService) scanFiles(directories map[string][2]uint64) ([]model.FileInfo, int64, error) {
	entries := []model.FileInfo{}
	var totalSize int64

	root, err := s.openUploadRoot()
	if errors.Is(err, os.ErrNotExist) {
		return entries, totalSize, nil
	}
	if err != nil {
		return nil, 0, err
	}
	defer root.Close()
	err = fs.WalkDir(root.FS(), ".", func(name string, f fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil // A concurrent deletion should not fail the entire listing.
			}
			return err
		}
		if f.IsDir() {
			if directories == nil || name == "." {
				return nil
			}
		} else if !f.Type().IsRegular() {
			return nil
		}
		info, err := f.Info()
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		id := observedDeleteIdentity(root, name, info)
		if f.IsDir() {
			directories[name] = id
			return nil
		}
		entries = append(entries, model.FileInfo{
			Name:        name,
			Size:        info.Size(),
			SizeDisplay: utils.FormatFileSize(info.Size()),
			Mtime:       info.ModTime().Format(time.RFC3339Nano),
			ModifiedAt:  info.ModTime().UTC(),
			ObservedID:  id,
		})
		totalSize += info.Size()
		return nil
	})
	if err != nil {
		return nil, 0, err
	}

	sort.Slice(entries, func(i, j int) bool {
		if order := entries[i].ModifiedAt.Compare(entries[j].ModifiedAt); order != 0 {
			return order > 0
		}
		return entries[i].Name < entries[j].Name
	})

	return entries, totalSize, nil
}

// 删除已上传的文件
func (s *FileService) DeleteFile(filename string) error {
	rel := s.RelativePath(filename)
	if rel == "" {
		return ErrFileInaccessible
	}
	return s.deleteSelected(context.Background(), SelectionEntry{Path: filepath.ToSlash(rel)})
}
