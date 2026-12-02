package handler_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/MARETU01/gothrough/internal/handler"
	"github.com/MARETU01/gothrough/internal/service"
	"github.com/gin-gonic/gin"
	"golang.org/x/sys/unix"
)

func TestLinuxDownloadRejectsSpecialFilesAndReleasesSlot(t *testing.T) {
	uploads := t.TempDir()
	pipe := filepath.Join(uploads, "pipe")
	if err := unix.Mkfifo(pipe, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(uploads, "directory"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uploads, "sample.txt"), []byte("abcdef"), 0600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{"inside": "sample.txt", "outside": outside} {
		if err := os.Symlink(target, filepath.Join(uploads, name)); err != nil {
			t.Fatal(err)
		}
	}

	files := service.NewFileService(uploads, t.TempDir())
	r := gin.New()
	r.GET("/files/*filename", handler.DownloadLimits(1, time.Second), handler.NewFileHandler(files).DownloadUpload)
	server := httptest.NewServer(r)
	t.Cleanup(func() {
		// Release a regressed handler at teardown, after the client assertion.
		fd, err := unix.Open(pipe, unix.O_RDWR|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		if err == nil {
			defer unix.Close(fd)
		}
		server.Close()
	})
	client := server.Client()
	client.Timeout = 3 * time.Second
	request := func(path, byteRange string) (int, string, http.Header) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, server.URL+"/files/"+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if byteRange != "" {
			req.Header.Set("Range", byteRange)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, string(body), res.Header
	}
	for _, name := range []string{"pipe", "directory", "outside"} {
		if status, body, _ := request(name, ""); status != http.StatusNotFound {
			t.Fatalf("%s: got %d %s", name, status, body)
		}
		// A subsequent request can use the only slot and still serve Range.
		status, body, headers := request("sample.txt", "bytes=1-3")
		if status != http.StatusPartialContent || body != "bcd" || headers.Get("Content-Range") != "bytes 1-3/6" {
			t.Fatalf("Range after %s: %d %q %v", name, status, body, headers)
		}
	}
	if status, body, _ := request("inside", ""); status != http.StatusOK || body != "abcdef" {
		t.Fatalf("link to a regular file inside the root: %d %q", status, body)
	}
}
