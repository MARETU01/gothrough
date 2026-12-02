package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/MARETU01/gothrough/internal/model"
	"github.com/MARETU01/gothrough/internal/utils"
)

func TestLogoutDuringUploadInitializationReleasesTheRegisteredSession(t *testing.T) {
	s := testService(t)
	owner, logout := context.WithCancel(t.Context())
	defer logout()
	checking := make(chan struct{})
	resume := make(chan struct{})
	defer func() {
		select {
		case <-resume:
		default:
			close(resume)
		}
	}()
	diskUsage := s.diskUsage
	s.diskUsage = func(path string) (utils.DiskUsage, error) {
		close(checking)
		<-resume
		return diskUsage(path)
	}
	type result struct {
		session *model.UploadSession
		err     error
	}
	initialized := make(chan result, 1)
	go func() {
		item, err := s.InitSessionForOwner(model.InitRequest{Filename: "late.txt"}, owner)
		initialized <- result{item, err}
	}()
	select {
	case <-checking:
	case <-time.After(5 * time.Second):
		t.Fatal("initialization did not reach storage")
	}
	logout()
	close(resume)
	var item result
	select {
	case item = <-initialized:
	case <-time.After(5 * time.Second):
		t.Fatal("initialization did not finish")
	}
	if item.err != nil {
		t.Fatal(item.err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, err := os.Stat(item.session.ChunksDir)
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("late initialization left temporary files: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := s.GetSession(item.session.SessionID); !errors.Is(err, ErrSession) {
		t.Fatalf("late session remained active: %v", err)
	}
}

func TestLogoutPreservesPublishedUploadAndCompletionReceipt(t *testing.T) {
	s := testService(t)
	owner, logout := context.WithCancel(t.Context())
	defer logout()
	item, err := s.InitSessionForOwner(model.InitRequest{Filename: "published.txt"}, owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CompleteSession(item.SessionID); err != nil {
		t.Fatal(err)
	}
	logout()
	if name, _, err := s.CompleteSession(item.SessionID); err != nil || name != "published.txt" {
		t.Fatalf("completion receipt after logout: %q %v", name, err)
	}
	if _, err := os.Stat(filepath.Join(s.uploadDir, "published.txt")); err != nil {
		t.Fatal(err)
	}
}

func TestLogoutWhileCompletionWaitsToPublish(t *testing.T) {
	s := testService(t)
	owner, logout := context.WithCancel(t.Context())
	defer logout()
	item, err := s.InitSessionForOwner(model.InitRequest{Filename: "pending-publication.txt"}, owner)
	if err != nil {
		t.Fatal(err)
	}
	completed := make(chan error, 1)
	func() {
		s.listingMu.Lock()
		defer s.listingMu.Unlock()
		go func() {
			_, _, err := s.CompleteSession(item.SessionID)
			completed <- err
		}()
		deadline := time.Now().Add(5 * time.Second)
		for s.mu.TryLock() {
			s.mu.Unlock()
			if time.Now().After(deadline) {
				t.Fatal("completion did not reach the publication lock")
			}
			time.Sleep(time.Millisecond)
		}
		logout()
	}()
	select {
	case err := <-completed:
		if !errors.Is(err, ErrSession) {
			t.Fatalf("completion after revocation: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("completion was blocked after logout")
	}
	if _, err := os.Stat(filepath.Join(s.uploadDir, "pending-publication.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("revoked session reached publication: %v", err)
	}
	if _, ok := s.GetCompletion(item.SessionID); ok {
		t.Fatal("revoked session received a completion receipt")
	}
}

func TestCancelledAndExpiredUploadsRemoveEmptyParents(t *testing.T) {
	s := testService(t)
	a, err := s.InitSession(model.InitRequest{Filename: "a", RelativePath: "shared/one/a"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.InitSession(model.InitRequest{Filename: "b", RelativePath: "shared/two/b"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CancelSession(a.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.uploadDir, "shared/one")); !os.IsNotExist(err) {
		t.Fatalf("cancel leaked parents: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.uploadDir, "shared/two")); err != nil {
		t.Fatalf("active upload parent removed: %v", err)
	}
	entry, _ := s.lookup(b.SessionID)
	entry.mu.Lock()
	entry.touched = time.Now().Add(-time.Hour)
	entry.mu.Unlock()
	s.ExpireIdle(time.Minute)
	entries, err := os.ReadDir(s.uploadDir)
	if err != nil || len(entries) != 0 || len(s.createdDirs) != 0 {
		t.Fatalf("expiration leaked parents: %v %v", entries, err)
	}
}

func TestFailedInitRollsBackOnlyOwnedParents(t *testing.T) {
	s := testService(t)
	existing := filepath.Join(s.uploadDir, "existing")
	if err := os.Mkdir(existing, 0755); err != nil {
		t.Fatal(err)
	}
	s.diskUsage = func(string) (utils.DiskUsage, error) { return utils.DiskUsage{Free: 0}, nil }
	_, err := s.InitSession(model.InitRequest{Filename: "a", RelativePath: "existing/new/deep/a", TotalSize: 1})
	if !errors.Is(err, utils.ErrStorageFull) {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(existing)
	if err != nil || len(entries) != 0 {
		t.Fatalf("failed init leaked directories or removed existing parent: %v %v", entries, err)
	}
	if len(s.createdDirs) != 0 || len(s.sessions) != 0 || len(s.names) != 0 {
		t.Fatal("failed init retained reservations")
	}
}

func TestDeleteLastFileRemovesOwnedParents(t *testing.T) {
	s := testService(t)
	info, err := s.InitSession(model.InitRequest{Filename: "a", RelativePath: "folder/sub/a"})
	if err != nil {
		t.Fatal(err)
	}
	name, _, err := s.CompleteSession(info.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteFile(name); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(s.uploadDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("deletion leaked empty parents: %v %v", entries, err)
	}
}

func TestInitRejectsOversizedOriginalFilename(t *testing.T) {
	s := testService(t)
	_, err := s.InitSession(model.InitRequest{Filename: strings.Repeat("a", 4097)})
	if !errors.Is(err, ErrPath) || len(s.sessions) != 0 {
		t.Fatalf("oversized filename retained: %v", err)
	}
}

func TestCancelPreservesReplacementDirectory(t *testing.T) {
	s := testService(t)
	info, err := s.InitSession(model.InitRequest{Filename: "a", RelativePath: "folder/a"})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.uploadDir, "folder")
	if err := os.Rename(path, path+"-original"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0755); err != nil {
		t.Fatal(err)
	}
	if err := s.CancelSession(info.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("removed externally replaced directory: %v", err)
	}
}

func TestCancelCleansWindowsCaseAliases(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows case-insensitive directory aliases")
	}
	s := testService(t)
	a, err := s.InitSession(model.InitRequest{Filename: "a", RelativePath: "Folder/a"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.InitSession(model.InitRequest{Filename: "b", RelativePath: "folder/b"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CancelSession(a.SessionID); err != nil {
		t.Fatal(err)
	}
	if err := s.CancelSession(b.SessionID); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(s.uploadDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("case alias leaked parent: %v %v", entries, err)
	}
}
