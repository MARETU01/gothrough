package service

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFileChanges(t *testing.T) {
	s := testService(t)
	change := func(req FileChange) string {
		t.Helper()
		name, err := s.ChangeFile(req)
		if err != nil {
			t.Fatal(req, err)
		}
		return name
	}
	read := func(dir string) BrowserPage {
		t.Helper()
		page, _, err := s.FileBrowserSnapshot(BrowserQuery{Directory: dir, PageSize: 20})
		if err != nil || page.Directory != dir {
			t.Fatal(page, err)
		}
		return page
	}
	change(FileChange{Action: "folder", Name: "项目"})
	if read("").FolderCount != 1 || read("项目").Total != 0 {
		t.Fatal("empty folder missing")
	}
	name := change(FileChange{Action: "text", Directory: "项目", Name: "文档.md"})
	old := read("项目").Files[0].DeleteVersion
	if _, err := s.SaveText(name, TextVersion(nil), "hello"); err != nil {
		t.Fatal(err)
	}
	rename := FileChange{Action: "rename", Source: name, Name: "report.txt", Version: old}
	if _, err := s.ChangeFile(rename); !errors.Is(err, ErrSelectionChanged) {
		t.Fatal(err)
	}
	rename.Version = read("项目").Files[0].DeleteVersion
	renamed := change(rename)
	move := FileChange{Action: "move", Source: renamed, Version: read("项目").Files[0].DeleteVersion}
	if change(move) != "report.txt" || read("项目").Total != 0 {
		t.Fatal("move failed")
	}
	if data, err := os.ReadFile(filepath.Join(s.uploadDir, "report.txt")); err != nil || string(data) != "hello" {
		t.Fatal(string(data), err)
	}
	if _, err := s.ChangeFile(FileChange{Action: "text", Name: "report.txt"}); !errors.Is(err, ErrDestinationExists) {
		t.Fatal(err)
	}
}

func TestFileChangeValidation(t *testing.T) {
	s := testService(t)
	session := smallSession(t, s, "busy.txt", 1)
	for _, change := range []FileChange{
		{Action: "folder", Name: "../bad"},
		{Action: "text", Name: "bad.exe"},
		{Action: "folder", Name: "bad", Directory: "../other"},
		{Action: "text", Name: "ok.txt", Directory: "missing"},
		{Action: "text", Name: session.FinalFilename},
		{Action: "move", Source: "x"},
		{Action: "rename", Source: "x", Name: "new"},
	} {
		if _, err := s.ChangeFile(change); err == nil {
			t.Errorf("accepted %+v", change)
		}
	}
}
