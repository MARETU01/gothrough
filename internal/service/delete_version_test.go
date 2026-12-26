package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MARETU01/gothrough/internal/model"
)

func deletionChoice(t *testing.T, s *FileService, name string) SelectionEntry {
	t.Helper()
	dir := filepath.ToSlash(filepath.Dir(name))
	if dir == "." {
		dir = ""
	}
	page, _, err := s.FileBrowserSnapshot(BrowserQuery{Directory: dir, PageSize: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range page.Files {
		if entry.Name == name && entry.DeleteVersion != "" {
			return SelectionEntry{Path: name, Folder: entry.Folder, DeleteVersion: entry.DeleteVersion}
		}
	}
	t.Fatalf("missing guarded entry %q in %+v", name, page.Files)
	return SelectionEntry{}
}

func publishDeletionFixture(t *testing.T, s *FileService, name string) {
	t.Helper()
	session, err := s.InitSession(model.InitRequest{Filename: filepath.Base(name), RelativePath: name, TotalSize: 4})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.WriteChunk(session.SessionID, 0, strings.NewReader("same")); err != nil {
		t.Fatal(err)
	}
	if path, _, err := s.CompleteSession(session.SessionID); err != nil || path != name {
		t.Fatalf("publish %q: %q %v", name, path, err)
	}
}

func TestDeletionVersionRejectsSameNameRepublicationWithSameSizeAndMtime(t *testing.T) {
	s := testService(t)
	name := "report.txt"
	full := filepath.Join(s.uploadDir, name)
	mtime := time.Unix(1_700_000_000, 0)
	publishDeletionFixture(t, s, name)
	if err := os.Chtimes(full, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	before := deletionChoice(t, s, name)
	if err := s.DeleteFile(name); err != nil {
		t.Fatal(err)
	}
	publishDeletionFixture(t, s, name)
	if err := os.Chtimes(full, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	if after := deletionChoice(t, s, name); before.DeleteVersion == after.DeleteVersion {
		t.Fatal("identical size and mtime hid a new publication")
	}
	results, err := s.DeleteSelection(context.Background(), []SelectionEntry{before})
	if err != nil || !errors.Is(results[0].Err, ErrSelectionChanged) {
		t.Fatalf("stale deletion: %+v %v", results, err)
	}
	if data, err := os.ReadFile(full); err != nil || string(data) != "same" {
		t.Fatalf("republished file: %q %v", data, err)
	}
}

func TestDeletionVersionRejectsAnAtomicSpreadsheetSave(t *testing.T) {
	s := testService(t)
	original := workbookFixture(t, s)
	choice := deletionChoice(t, s, "book.xlsx")
	if _, err := s.SaveSpreadsheet(context.Background(), "book.xlsx", TextVersion(original),
		[]SpreadsheetChange{{Sheet: "Sheet1", Cell: "A1", Type: "text", Value: "updated"}}); err != nil {
		t.Fatal(err)
	}
	results, err := s.DeleteSelection(context.Background(), []SelectionEntry{choice})
	if err != nil || !errors.Is(results[0].Err, ErrSelectionChanged) {
		t.Fatalf("stale deletion: %+v %v", results, err)
	}
	book, err := s.PreviewSpreadsheet(context.Background(), "book.xlsx")
	if err != nil || book.Sheets[0].Cells["A1"].Raw != "updated" {
		t.Fatalf("modified workbook: %+v %v", book, err)
	}
}

func TestDeletionVersionDistinguishesRebuiltFoldersFromChangesToTheirChildren(t *testing.T) {
	s := testService(t)
	publishDeletionFixture(t, s, "docs/child.txt")
	folder := deletionChoice(t, s, "docs")
	child := deletionChoice(t, s, "docs/child.txt")
	publishDeletionFixture(t, s, "docs/other.txt")
	if current := deletionChoice(t, s, "docs"); current.DeleteVersion != folder.DeleteVersion {
		t.Fatal("adding an unselected child invalidated the folder itself")
	}
	results, err := s.DeleteSelection(context.Background(), []SelectionEntry{folder, child})
	if err != nil || results[0].Err != nil || results[1].Err != nil {
		t.Fatalf("unchanged parent with explicit child: %+v %v", results, err)
	}
	publishDeletionFixture(t, s, "docs/child.txt")
	results, err = s.DeleteSelection(context.Background(), []SelectionEntry{folder})
	if err != nil || !errors.Is(results[0].Err, ErrSelectionChanged) {
		t.Fatalf("rebuilt parent: %+v %v", results, err)
	}
	if _, err := os.Stat(filepath.Join(s.uploadDir, "docs", "child.txt")); err != nil {
		t.Fatal(err)
	}
}

func TestRecursiveDeletionCannotBypassAChangedChildVersion(t *testing.T) {
	s := testService(t)
	publishDeletionFixture(t, s, "docs/child.txt")
	publishDeletionFixture(t, s, "outside.txt")
	folder := deletionChoice(t, s, "docs")
	child := deletionChoice(t, s, "docs/child.txt")
	outside := deletionChoice(t, s, "outside.txt")
	if _, err := s.SaveText(child.Path, TextVersion([]byte("same")), "changed"); err != nil {
		t.Fatal(err)
	}
	results, err := s.DeleteSelection(context.Background(), []SelectionEntry{folder, child, outside})
	if err != nil ||
		!errors.Is(results[0].Err, ErrSelectionChanged) ||
		!errors.Is(results[1].Err, ErrSelectionChanged) ||
		results[2].Err != nil {
		t.Fatalf("mixed batch: %+v %v", results, err)
	}
	if body, err := os.ReadFile(filepath.Join(s.uploadDir, "docs", "child.txt")); err != nil || string(body) != "changed" {
		t.Fatalf("changed child: %q %v", body, err)
	}
	// Simulate a new publication between a successful child item and the
	// parent's admission. A directory-only choice would allow this new child.
	if err := s.DeleteFile(child.Path); err != nil {
		t.Fatal(err)
	}
	publishDeletionFixture(t, s, child.Path)
	folder = deletionChoice(t, s, "docs")
	if err := s.deleteSelected(context.Background(), folder, guardedDeletion{path: child.Path}); !errors.Is(err, ErrSelectionChanged) {
		t.Fatalf("recreated explicit child: %v", err)
	}
}

func TestRecursiveDeletionRecognizesAnAliasedParent(t *testing.T) {
	s := testService(t)
	publishDeletionFixture(t, s, "docs/child.txt")
	alias := "DOCS"
	if _, err := os.Stat(filepath.Join(s.uploadDir, alias)); errors.Is(err, os.ErrNotExist) {
		// On a case-sensitive directory, the distinct parent is unrelated.
		publishDeletionFixture(t, s, "DOCS/other.txt")
	} else if err != nil {
		t.Fatal(err)
	}
	child := deletionChoice(t, s, "docs/child.txt")
	if _, err := s.SaveText(child.Path, TextVersion([]byte("same")), "changed"); err != nil {
		t.Fatal(err)
	}
	original, err := os.Stat(filepath.Join(s.uploadDir, "docs"))
	if err != nil {
		t.Fatal(err)
	}
	parent, err := os.Stat(filepath.Join(s.uploadDir, alias))
	if err != nil {
		t.Fatal(err)
	}
	results, err := s.DeleteSelection(t.Context(), []SelectionEntry{{Path: alias, Folder: true}, child})
	if err != nil || !errors.Is(results[1].Err, ErrSelectionChanged) {
		t.Fatalf("changed child: %+v %v", results, err)
	}
	if os.SameFile(original, parent) && !errors.Is(results[0].Err, ErrSelectionChanged) ||
		!os.SameFile(original, parent) && results[0].Err != nil {
		t.Fatalf("parent result did not match directory identity: %+v", results)
	}
	if content, err := os.ReadFile(filepath.Join(s.uploadDir, child.Path)); err != nil || string(content) != "changed" {
		t.Fatalf("guarded file: %q %v", content, err)
	}
}

func TestDeletionVersionRejectsChangedType(t *testing.T) {
	s := testService(t)
	publishDeletionFixture(t, s, "target")
	expected := deletionChoice(t, s, "target")
	if err := s.DeleteFile("target"); err != nil {
		t.Fatal(err)
	}
	publishDeletionFixture(t, s, "target/inside.txt")
	results, err := s.DeleteSelection(context.Background(), []SelectionEntry{expected})
	if err != nil || !errors.Is(results[0].Err, ErrSelectionChanged) {
		t.Fatalf("changed type: %+v %v", results, err)
	}
}

func TestDeletionVersionRespectsPlatformPathCase(t *testing.T) {
	s := testService(t)
	name := "report.txt"
	publishDeletionFixture(t, s, name)
	full := filepath.Join(s.uploadDir, name)
	alias := "REPORT.txt"
	info, err := os.Stat(full)
	if err != nil {
		t.Fatal(err)
	}
	before := deletionChoice(t, s, name)
	if _, err := os.Stat(filepath.Join(s.uploadDir, alias)); errors.Is(err, os.ErrNotExist) {
		// Case-distinct names on a case-sensitive volume are unrelated.
		if err := os.WriteFile(filepath.Join(s.uploadDir, alias), []byte("unrelated"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.SaveText(alias, TextVersion([]byte("unrelated")), "changed"); err != nil {
			t.Fatal(err)
		}
		results, err := s.DeleteSelection(context.Background(), []SelectionEntry{before})
		if err != nil || results[0].Err != nil {
			t.Fatalf("unrelated case-distinct path: %+v %v", results, err)
		}
	} else {
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.SaveText(alias, TextVersion([]byte("same")), "edit"); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(full, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
		results, err := s.DeleteSelection(context.Background(), []SelectionEntry{before})
		if err != nil || !errors.Is(results[0].Err, ErrSelectionChanged) {
			t.Fatalf("edited case alias: %+v %v", results, err)
		}
	}
}
