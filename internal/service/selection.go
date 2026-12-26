package service

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

const MaxSelectionEntries = 100

var (
	ErrSelection        = errors.New("文件选择无效")
	ErrSelectionChanged = errors.New("删除选择中的文件或文件夹已变化，请刷新后重新选择并确认")
	ErrFolderBusy       = errors.New("文件夹内有未完成上传，请完成或取消后重试")
	ErrPathDeleting     = errors.New("文件夹正在删除，请稍后重试")
	ErrDeletionBusy     = errors.New("文件夹删除任务已满，请稍后重试")
)

type SelectionEntry struct {
	Path          string        `json:"path"`
	Folder        bool          `json:"folder"`
	DeleteVersion DeleteVersion `json:"delete_version,omitempty"`
}

type DeletionResult struct {
	Path string
	Err  error
}

type guardedDeletion struct {
	path   string
	failed bool
}

type deletionReservation struct {
	path string
	info os.FileInfo
}

// Validate all lexical paths before any mutation. Selection paths are literal,
// canonical names, not URL-escaped strings or filesystem paths supplied by clients.
func (s *FileService) validateSelection(entries []SelectionEntry) error {
	if len(entries) == 0 || len(entries) > MaxSelectionEntries {
		return ErrSelection
	}
	seen := make(map[string]bool)
	for _, entry := range entries {
		name := entry.Path
		if len(name) > 4096 || strings.ContainsAny(name, "\\:\x00") || name == "." || path.Clean(name) != name ||
			s.RelativePath(name) == "" || seen[directoryKey(name)] {
			return ErrSelection
		}
		seen[directoryKey(name)] = true
	}
	return nil
}

// Reject symlinks in every component, even links to another location inside uploads.
func selectionInfo(root *os.Root, name string) (os.FileInfo, error) {
	current := ""
	var info os.FileInfo
	for _, part := range strings.Split(name, "/") {
		current = path.Join(current, part)
		var err error
		info, err = root.Lstat(current)
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 || (!info.IsDir() && !info.Mode().IsRegular()) {
			return nil, ErrFileInaccessible
		}
	}
	return info, nil
}

// DeleteSelection reports each requested outcome. Children precede selected
// parents; unrelated failures never erase successful outcomes. Folder admission
// and path reservations share the mutation lock; recursive I/O runs outside it.
func (s *FileService) DeleteSelection(ctx context.Context, entries []SelectionEntry) ([]DeletionResult, error) {
	if err := s.validateSelection(entries); err != nil {
		return nil, err
	}
	order := make([]int, len(entries))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		return strings.Count(entries[order[i]].Path, "/") > strings.Count(entries[order[j]].Path, "/")
	})
	results := make([]DeletionResult, len(entries))
	for position, index := range order {
		entry := entries[index]
		var guarded []guardedDeletion
		if entry.Folder {
			for _, child := range order[:position] {
				if entries[child].DeleteVersion != "" {
					failure := results[child].Err
					guarded = append(guarded, guardedDeletion{
						entries[child].Path,
						failure != nil && !errors.Is(failure, os.ErrNotExist),
					})
				}
			}
		}
		results[index] = DeletionResult{Path: entry.Path, Err: s.deleteSelected(ctx, entry, guarded...)}
	}
	return results, nil
}

// Called with mu held; paths use the same conservative case policy as uploads.
func (s *FileService) deletionOverlaps(name string) bool {
	if len(s.deleting) == 0 {
		return false
	}
	name = filepath.ToSlash(name)
	key := nameKey(filepath.ToSlash(name))
	for reserved := range s.deleting {
		if key == reserved || strings.HasPrefix(key, reserved+"/") || strings.HasPrefix(reserved, key+"/") {
			return true
		}
	}
	root, err := s.openUploadRoot()
	if err != nil {
		return true
	}
	defer root.Close()
	depth := strings.Count(name, "/") + 1
	for _, reserved := range s.deleting {
		reservedDepth := strings.Count(reserved.path, "/") + 1
		if depth >= reservedDepth {
			if info, err := root.Stat(selectionAncestor(name, reservedDepth)); err == nil && os.SameFile(info, reserved.info) {
				return true
			}
			continue
		}
		if candidate, err := root.Stat(name); err == nil && candidate.IsDir() {
			if ancestor, err := root.Stat(selectionAncestor(reserved.path, depth)); err == nil && os.SameFile(candidate, ancestor) {
				return true
			}
		}
	}
	return false
}

// The caller has checked that the path has at least depth components.
func selectionAncestor(name string, depth int) string {
	return strings.Join(strings.SplitN(name, "/", depth+1)[:depth], "/")
}

func (s *FileService) deleteSelected(ctx context.Context, entry SelectionEntry, guarded ...guardedDeletion) error {
	s.mu.Lock()
	held := true
	reserved := ""
	defer func() {
		if !held {
			s.mu.Lock()
		}
		if reserved != "" {
			delete(s.deleting, reserved)
		}
		s.mu.Unlock()
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.deletionOverlaps(entry.Path) {
		return ErrPathDeleting
	}
	root, err := s.openUploadRoot()
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := selectionInfo(root, entry.Path)
	if err != nil {
		return err
	}
	if info.IsDir() != entry.Folder {
		return ErrSelectionChanged
	}
	if entry.DeleteVersion != "" {
		observedID := observedDeleteIdentity(root, entry.Path, info)
		s.listingMu.Lock()
		current := s.deleteVersion(s.deleteRevisions, entry.Path, entry.Folder, info.Size(), info.ModTime(), observedID)
		s.listingMu.Unlock()
		if observedID == [2]uint64{} || current != entry.DeleteVersion {
			return ErrSelectionChanged
		}
	}
	if entry.Folder {
		key := nameKey(entry.Path)
		depth := strings.Count(entry.Path, "/") + 1
		checked := make(map[string]bool)
		for _, session := range s.sessions {
			name := session.info.FinalFilename // mutations hold s.mu
			reserved := nameKey(name)
			if reserved == key || strings.HasPrefix(reserved, key+"/") {
				return ErrFolderBusy
			}
			if strings.Count(name, "/") >= depth {
				ancestor := selectionAncestor(name, depth)
				if !checked[ancestor] {
					checked[ancestor] = true
					if parent, err := root.Stat(ancestor); err == nil && os.SameFile(parent, info) {
						return ErrFolderBusy
					}
				}
			}
		}
		if len(s.deleting) >= MaxConcurrentFolderDeletions {
			return ErrDeletionBusy
		}
		if err := checkGuardedDescendants(ctx, root, entry.Path, info, guarded); err != nil {
			return err
		}
		folder, err := openMatchingDirectory(root, entry.Path, info)
		if err != nil {
			return err
		}
		defer folder.Close()
		reserved = key
		s.deleting[reserved] = deletionReservation{path: entry.Path, info: info}
		s.mu.Unlock()
		held = false
		// Preflight special entries before removing any content. External changes
		// can still interrupt a deletion; callers must not treat it as atomic.
		err = fs.WalkDir(folder.FS(), ".", func(_ string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if !entry.IsDir() && !entry.Type().IsRegular() {
				return ErrFileInaccessible
			}
			return nil
		})
		if err == nil {
			defer s.invalidateFiles() // also invalidate if a recursive deletion only partly succeeds
			err = s.removeSelectedContents(ctx, folder, entry.Path)
		}
		closeErr := folder.Close()
		s.mu.Lock()
		held = true
		delete(s.deleting, reserved)
		reserved = ""
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		current, err := root.Lstat(entry.Path)
		if err != nil {
			return err
		}
		if !os.SameFile(info, current) {
			return ErrSelectionChanged
		}
	}
	if err := root.Remove(entry.Path); err != nil {
		return err
	}
	s.forgetDeleteRevision(entry.Path)
	if entry.Folder {
		key := directoryKey(entry.Path)
		for owned := range s.createdDirs {
			if owned == key || strings.HasPrefix(owned, key+"/") {
				delete(s.createdDirs, owned)
			}
		}
	}
	s.cleanupParents(filepath.FromSlash(entry.Path))
	s.invalidateFiles()
	return nil
}

// Resolve ancestors by filesystem identity, including aliases on volumes with
// case folding, before reserving the recursive deletion.
func checkGuardedDescendants(
	ctx context.Context,
	root *os.Root,
	name string,
	folder os.FileInfo,
	guarded []guardedDeletion,
) error {
	depth := strings.Count(name, "/") + 1
	for _, child := range guarded {
		if err := ctx.Err(); err != nil {
			return err
		}
		parts := strings.SplitN(child.path, "/", depth+1)
		if len(parts) <= depth {
			continue
		}
		ancestor := strings.Join(parts[:depth], "/")
		if ancestor != name {
			info, err := selectionInfo(root, ancestor)
			if errors.Is(err, os.ErrNotExist) || errors.Is(err, ErrFileInaccessible) {
				continue
			}
			if err != nil {
				return err
			}
			if !os.SameFile(folder, info) {
				continue
			}
		}
		if child.failed {
			return ErrSelectionChanged
		}
		if _, err := root.Lstat(child.path); !errors.Is(err, os.ErrNotExist) {
			if err != nil {
				return err
			}
			return ErrSelectionChanged
		}
	}
	return nil
}

func openMatchingDirectory(root *os.Root, name string, expected os.FileInfo) (*os.Root, error) {
	child, err := root.OpenRoot(name + "/.")
	if err != nil {
		return nil, err
	}
	info, err := child.Stat(".")
	if err == nil && os.SameFile(info, expected) {
		return child, nil
	}
	child.Close()
	if err != nil {
		return nil, err
	}
	return nil, ErrSelectionChanged
}

func (s *FileService) removeSelectedContents(ctx context.Context, root *os.Root, dir string) error {
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := root.Lstat(entry.Name())
		if err != nil {
			return err
		}
		name := path.Join(dir, entry.Name())
		if info.IsDir() {
			child, err := openMatchingDirectory(root, entry.Name(), info)
			if err != nil {
				return err
			}
			err = s.removeSelectedContents(ctx, child, name)
			closeErr := child.Close()
			if err != nil {
				return err
			}
			if closeErr != nil {
				return closeErr
			}
		} else if !info.Mode().IsRegular() {
			return ErrFileInaccessible
		}
		current, err := root.Lstat(entry.Name())
		if err != nil {
			return err
		}
		if !os.SameFile(info, current) {
			return ErrSelectionChanged
		}
		if err := root.Remove(entry.Name()); err != nil {
			return err
		}
		s.forgetDeleteRevision(name)
	}
	return nil
}
