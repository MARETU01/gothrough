package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"
)

// DeleteVersion binds a list entry to a particular service-observed revision.
// It is a precondition, not an authorization credential.
type DeleteVersion string

func (v *DeleteVersion) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	if len(value) != sha256.Size*2 {
		return ErrSelection
	}
	for _, digit := range value {
		if (digit < '0' || digit > '9') && (digit < 'a' || digit > 'f') {
			return ErrSelection
		}
	}
	*v = DeleteVersion(value)
	return nil
}

// Holding listingMu across publication and this update guarantees a listing
// cannot pair pre-publication metadata with the new revision (or vice versa).
func (s *FileService) recordPublication(name string) {
	s.nextDeleteRevision++
	s.deleteRevisions[filepath.ToSlash(name)] = s.nextDeleteRevision
	s.invalidateListingLocked()
}

func (s *FileService) forgetDeleteRevision(name string) {
	s.listingMu.Lock()
	delete(s.deleteRevisions, filepath.ToSlash(name))
	s.invalidateListingLocked()
	s.listingMu.Unlock()
}

// Regular file metadata can detect ordinary external changes. The revision
// distinguishes service-side replacements even when their metadata is equal.
// A directory version refers to the directory itself, not its descendants.
func (s *FileService) deleteVersion(
	revisions map[string]uint64,
	name string,
	folder bool,
	size int64,
	modified time.Time,
	observedID [2]uint64,
) DeleteVersion {
	key := filepath.ToSlash(name)
	if folder {
		size, modified = 0, time.Time{}
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%s\x00%d:%d:%t:%d:%d:%d:%d", s.deleteVersionNamespace,
		key, observedID[0], observedID[1], folder, revisions[key], size, modified.Unix(), modified.Nanosecond()))
	return DeleteVersion(hex.EncodeToString(sum[:]))
}
