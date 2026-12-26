package router

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/MARETU01/gothrough/internal/config"
	"github.com/MARETU01/gothrough/internal/handler"
	"github.com/MARETU01/gothrough/internal/service"
	"github.com/gin-gonic/gin"
)

func TestLogoutInterruptsAnActiveUploadAndKeepsOtherBrowsers(t *testing.T) {
	temp := t.TempDir()
	files := service.NewFileService(t.TempDir(), temp)
	defer files.Close()
	server := httptest.NewServer(SetupRouter(handler.NewUploadHandler(files), handler.NewFileHandler(files),
		handler.NewClipboardHandler(nil), config.LoggingSettings{}, config.AuthSettings{Password: "test-password"}))
	defer server.Close()
	newClient := func() *http.Client {
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Client{Jar: jar, Timeout: 5 * time.Second}
	}
	post := func(client *http.Client, path, body string, want int) []byte {
		t.Helper()
		res, err := client.Post(server.URL+path, "application/json", bytes.NewBufferString(body))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want {
			t.Fatalf("%s: status %d, error %v", path, res.StatusCode, err)
		}
		return data
	}
	init := func(client *http.Client, body string) (id, name string) {
		t.Helper()
		var item struct {
			ID   string `json:"session_id"`
			Name string `json:"final_filename"`
		}
		if err := json.Unmarshal(post(client, "/api/upload/init", body, 200), &item); err != nil || item.ID == "" {
			t.Fatalf("initialization did not return a session: %v", err)
		}
		return item.ID, item.Name
	}
	const login = `{"password":"test-password"}`
	one, two := newClient(), newClient()
	post(one, "/api/auth/login", login, 200)
	post(two, "/api/auth/login", login, 200)
	id, _ := init(one, `{"filename":"active.txt","total_size":4}`)
	other, _ := init(two, `{"filename":"other.txt","total_size":4}`)
	reader, writer := io.Pipe()
	defer writer.Close()
	clientDone := make(chan error, 1)
	go func() {
		res, err := one.Post(server.URL+"/api/upload/chunk?session_id="+id+"&chunk_index=0", "application/octet-stream", reader)
		if res != nil {
			res.Body.Close()
		}
		clientDone <- err
	}()
	if _, err := writer.Write([]byte("a")); err != nil {
		t.Fatal(err)
	}
	payload := filepath.Join(temp, id, "payload")
	waitForUploadCondition(t, func() bool {
		info, err := os.Stat(payload)
		return err == nil && info.Size() == 1
	})
	post(one, "/api/auth/logout", "", 204)
	post(one, "/api/upload/cancel", `{"session_id":"`+id+`"}`, 401)
	// Poll disk first so the assertion cannot wait on a blocked lifecycle lock.
	waitForUploadCondition(t, func() bool {
		_, err := os.Stat(filepath.Dir(payload))
		return errors.Is(err, os.ErrNotExist)
	})
	if _, err := files.GetSession(id); !errors.Is(err, service.ErrSession) {
		t.Fatalf("logged-out session still exists: %v", err)
	}
	if _, err := files.GetSession(other); err != nil {
		t.Fatalf("other browser's session was canceled: %v", err)
	}
	if _, name := init(two, `{"filename":"active.txt","total_size":0}`); name != "active.txt" {
		t.Fatalf("the logged-out browser's path reservation is still held: %q", name)
	}
	writer.Close()
	select {
	case <-clientDone:
	case <-time.After(5 * time.Second):
		t.Fatal("chunk request did not finish")
	}
}

func waitForUploadCondition(t *testing.T, check func() bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for !check() {
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("upload state did not change")
		}
	}
}

func TestExpiredAccessKeepsOwnerUntilExplicitLogout(t *testing.T) {
	a := newAccessAuth("test-password")
	r := gin.New()
	r.Use(a.sameOrigin)
	r.POST("/login", a.login)
	r.POST("/logout", a.logout)
	r.GET("/private", a.requireSession, func(c *gin.Context) { c.Status(204) })
	const credentials = `{"password":"test-password"}`
	initial := authRequest(r, "POST", "/login", credentials, nil, "", false)
	cookies := initial.Result().Cookies()
	if len(cookies) != 2 {
		t.Fatal("login did not create both cookies")
	}
	session, ownerCookie := cookies[0], cookies[1]
	owner := a.owners[ownerCookie.Value]
	a.sessions[session.Value] = accessSession{expires: time.Now().Add(-time.Second), owner: owner}
	if res := authRequest(r, "GET", "/private", "", session, "", false); res.Code != 401 || owner.ctx.Err() != nil {
		t.Fatal("ordinary expiry revoked the upload owner or accepted the expired token")
	}
	res := authRequest(r, "POST", "/login", credentials, ownerCookie, "", false)
	if fresh := res.Result().Cookies(); len(fresh) != 2 || fresh[1].Value != ownerCookie.Value || fresh[0].Value == session.Value {
		t.Fatal("reauthentication failed to retain the owner and rotate the access session")
	}
	if res := authRequest(r, "POST", "/logout", "", ownerCookie, "https://elsewhere.invalid", false); res.Code != 403 ||
		owner.ctx.Err() != nil {
		t.Fatal("cross-origin owner-only logout was not rejected")
	}
	if res := authRequest(r, "POST", "/logout", "", ownerCookie, "", false); res.Code != 204 ||
		!errors.Is(owner.ctx.Err(), context.Canceled) {
		t.Fatal("owner-only logout did not cancel retained uploads")
	}
}
