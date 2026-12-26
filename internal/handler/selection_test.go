package handler_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MARETU01/gothrough/internal/service"
)

func TestBulkHTTPRejectsAStaleFileAndDeletesAnUnchangedFile(t *testing.T) {
	files, h := setup(t)
	for _, name := range []string{"replace.txt", "remove.txt"} {
		if err := os.WriteFile(filepath.Join(h.uploadDir, name), []byte("before"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	list := httptest.NewRecorder()
	h.ServeHTTP(list, httptest.NewRequest(http.MethodGet, "/api/files", nil))
	var page struct {
		Files []struct {
			Name    string
			Version string `json:"delete_version"`
		}
	}
	if err := json.Unmarshal(list.Body.Bytes(), &page); err != nil || len(page.Files) != 2 {
		t.Fatalf("list: %d %s (%v)", list.Code, list.Body, err)
	}
	versions := map[string]string{}
	for _, entry := range page.Files {
		versions[entry.Name] = entry.Version
	}
	if _, err := files.SaveText("replace.txt", service.TextVersion([]byte("before")), "after!"); err != nil {
		t.Fatal(err)
	}

	type selection struct {
		Path    string `json:"path"`
		Version string `json:"delete_version,omitempty"`
	}
	body, err := json.Marshal(struct {
		Entries []selection `json:"entries"`
	}{[]selection{{"replace.txt", versions["replace.txt"]}, {"remove.txt", versions["remove.txt"]}}})
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	h.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/batch-delete", bytes.NewReader(body)))
	var deleted struct {
		Results []struct {
			Deleted bool
			Code    string
		}
	}
	err = json.Unmarshal(response.Body.Bytes(), &deleted)
	if response.Code != 200 || err != nil || len(deleted.Results) != 2 ||
		deleted.Results[0].Deleted || deleted.Results[0].Code != "SELECTION_CHANGED" || !deleted.Results[1].Deleted {
		t.Fatalf("delete: %d %s (%v)", response.Code, response.Body, err)
	}
	if data, err := os.ReadFile(filepath.Join(h.uploadDir, "replace.txt")); err != nil || string(data) != "after!" {
		t.Fatalf("replacement: %q %v", data, err)
	}
	if versions["replace.txt"] == "" || versions["remove.txt"] == "" {
		t.Fatal("list did not supply deletion versions")
	}
}

func TestBulkHTTPDownloadAndPartialDeletion(t *testing.T) {
	_, h := setup(t)
	for _, name := range []string{"文件.txt", "dir/child.txt"} {
		full := filepath.Join(h.uploadDir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	response := httptest.NewRecorder()
	h.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/batch-download?path="+url.QueryEscape("文件.txt")+"&path=dir", nil))
	if response.Code != 200 ||
		response.Header().Get("Content-Type") != "application/zip" ||
		response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("download: %d %s", response.Code, response.Body.String())
	}
	archive, err := zip.NewReader(bytes.NewReader(response.Body.Bytes()), int64(response.Body.Len()))
	if err != nil || len(archive.File) != 3 {
		t.Fatalf("archive: %+v %v", archive, err)
	}
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/batch-delete",
		strings.NewReader(`{"entries":[{"path":"文件.txt","folder":false},{"path":"dir","folder":true},{"path":"missing.txt","folder":false}]}`),
	)
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	h.ServeHTTP(response, request)
	var body struct {
		Results []struct {
			Path    string
			Deleted bool
			Code    string
			Error   string
		}
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if response.Code != 200 ||
		len(body.Results) != 3 ||
		!body.Results[0].Deleted ||
		!body.Results[1].Deleted ||
		body.Results[2].Code != "FILE_INACCESSIBLE" {
		t.Fatalf("delete: %d %s", response.Code, response.Body.String())
	}
	if strings.Contains(body.Results[2].Error, h.uploadDir) {
		t.Fatal("storage path exposed")
	}
}

func TestBulkHTTPRejectsInvalidSelectionsBeforeDeleting(t *testing.T) {
	_, h := setup(t)
	full := filepath.Join(h.uploadDir, "keep.txt")
	if err := os.WriteFile(full, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{}`,
		`{"entries":[]}`,
		`{"entries":[{"path":"keep.txt"},{"path":"../outside"}]}`,
		`{"entries":[{"path":"keep.txt"}]} {}`,
		`{"entries":[{"path":"keep.txt","folders":false}]}`,
		`{"entries":[{"path":"keep.txt","delete_version":null}]}`,
		`{"entries":[{"path":"keep.txt","delete_version":""}]}`,
		`{"entries":[{"path":"keep.txt","delete_version":"wrong"}]}`,
		strings.Repeat(" ", 512*1024+1),
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/batch-delete", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		h.ServeHTTP(response, req)
		if response.Code != 400 && response.Code != 413 {
			t.Fatalf("invalid selection: %d", response.Code)
		}
		if content, err := os.ReadFile(full); err != nil || string(content) != "keep" {
			t.Fatal("invalid selection deleted a valid item")
		}
	}
	for _, query := range []string{"", "path=../outside", "path=.", "path=keep.txt&path=missing", "path=keep.txt&path=keep.txt"} {
		response := httptest.NewRecorder()
		h.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/batch-download?"+query, nil))
		if response.Code != 400 && response.Code != 404 {
			t.Fatalf("query %q: %d", query, response.Code)
		}
		if response.Header().Get("Content-Type") == "application/zip" {
			t.Fatal("invalid archive already started")
		}
	}
}
