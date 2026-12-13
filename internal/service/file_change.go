package service

import (
	"errors"
	"os"
	"path"
	"strings"
)

var (
	ErrInvalidChange     = errors.New("请检查文件名和目标目录")
	ErrDestinationExists = errors.New("目标名称已存在或正在上传")
	ErrMoveIncomplete    = errors.New("目标已创建，但原文件未能移除，请刷新检查")
)

type FileChange struct {
	Action    string        `json:"action"`
	Directory string        `json:"directory"`
	Name      string        `json:"name"`
	Source    string        `json:"source"`
	Version   DeleteVersion `json:"delete_version,omitempty"`
}

// ChangeFile creates a single entry or relocates a regular file. All parent
// directories must already exist. Only upload-created parents may be reclaimed.
func (s *FileService) ChangeFile(change FileChange) (string, error) {
	dir, name, source := change.Directory, change.Name, change.Source
	moving := change.Action == "move" || change.Action == "rename"
	if moving {
		if change.Version == "" || s.validateSelection([]SelectionEntry{{Path: source}}) != nil {
			return "", ErrInvalidChange
		}
		if change.Action == "rename" {
			if dir != "" {
				return "", ErrInvalidChange
			}
			dir = path.Dir(source)
			if dir == "." {
				dir = ""
			}
		} else {
			if name != "" {
				return "", ErrInvalidChange
			}
			name = path.Base(source)
		}
	} else if (change.Action != "folder" && change.Action != "text") || source != "" || change.Version != "" {
		return "", ErrInvalidChange
	}
	if name == "" || strings.ContainsAny(name, "/\\") {
		return "", ErrInvalidChange
	}
	target := name
	if dir != "" {
		target = dir + "/" + name
	}
	if safe, err := sanitizeUploadPath(target); err != nil || safe != target || s.RelativePath(target) == "" {
		return "", ErrInvalidChange
	}
	if change.Action == "text" && !IsTextFile(name) {
		return "", ErrTextType
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deletionOverlaps(target) || (moving && s.deletionOverlaps(source)) {
		return "", ErrPathDeleting
	}
	if s.names[nameKey(target)] {
		return "", ErrDestinationExists
	}
	root, err := s.openUploadRoot()
	if err != nil {
		return "", err
	}
	defer root.Close()
	if dir != "" {
		parent, err := selectionInfo(root, dir)
		if err != nil {
			return "", err
		}
		if !parent.IsDir() {
			return "", ErrInvalidChange
		}
	}
	if _, err := root.Lstat(target); err == nil {
		return "", ErrDestinationExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := s.publishChange(root, change, target); err != nil {
		return "", err
	}
	if moving {
		s.cleanupParents(source)
	}
	return target, nil
}

func (s *FileService) publishChange(root *os.Root, change FileChange, target string) error {
	s.listingMu.Lock()
	defer s.listingMu.Unlock()
	switch change.Action {
	case "folder":
		if err := root.Mkdir(target, 0755); err != nil {
			return err
		}
	case "text":
		file, err := root.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		if err := file.Close(); err != nil {
			s.invalidateListingLocked()
			return err
		}
	default:
		source := change.Source
		info, err := selectionInfo(root, source)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return ErrInvalidChange
		}
		id := observedDeleteIdentity(root, source, info)
		if id == [2]uint64{} || s.deleteVersion(s.deleteRevisions, source, false, info.Size(), info.ModTime(), id) != change.Version {
			return ErrSelectionChanged
		}
		// Link publishes without replacing even a concurrently created destination.
		if err := root.Link(source, target); err != nil {
			return err
		}
		s.recordPublication(target)
		// A local filesystem change must not make us remove a replacement file.
		for _, name := range []string{target, source} {
			current, err := selectionInfo(root, name)
			if err != nil || !os.SameFile(info, current) {
				return errors.Join(ErrMoveIncomplete, err)
			}
		}
		if err := root.Remove(source); err != nil {
			return errors.Join(ErrMoveIncomplete, err)
		}
		delete(s.deleteRevisions, source)
		return nil
	}
	s.recordPublication(target)
	return nil
}
