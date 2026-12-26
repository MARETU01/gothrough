package router

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MARETU01/gothrough/internal/config"
)

func authCleanupRouter() *Router {
	return SetupRouter(nil, nil, nil, config.DefaultLoggingSettings(), config.AuthSettings{Password: "test-password"})
}

func TestExpireAuthKeepsLiveOwnerAndLimiter(t *testing.T) {
	r := authCleanupRouter()
	a := r.auth
	login := func(cookie *http.Cookie) []*http.Cookie {
		w := authRequest(r, "POST", "/api/auth/login", `{"password":"test-password"}`, cookie, "", false)
		if w.Code != http.StatusOK {
			t.Fatal(w.Code)
		}
		return w.Result().Cookies()
	}
	cookies := login(nil)
	owner := a.owners[cookies[1].Value]
	now := time.Now()
	a.sessions[cookies[0].Value] = accessSession{expires: now, owner: owner}
	// A stale access cookie alone cannot cancel a retained upload owner.
	authRequest(r, "POST", "/api/auth/logout", "", cookies[0], "", false)
	if owner.ctx.Err() != nil {
		t.Fatal("expired access cookie canceled the upload owner before cleanup")
	}
	a.sources["192.0.2.2"] = loginBucket{refilled: now.Add(-loginSourceLifetime)}
	a.sources["192.0.2.3"] = loginBucket{refilled: now}
	r.ExpireAuth(now)
	if len(a.sessions) != 0 || owner.ctx.Err() != nil {
		t.Fatal("expired session retained or upload owner canceled")
	}
	if _, ok := a.sources["192.0.2.2"]; ok || a.allowLogin("192.0.2.3", now) {
		t.Fatal("idle source retained or active rate limit lost")
	}
	fresh := login(cookies[1])
	if fresh[1].Value != cookies[1].Value || fresh[0].Value == cookies[0].Value {
		t.Fatal("re-login did not preserve the owner and rotate the session")
	}
	r.ExpireAuth(owner.expires)
	if len(a.sessions) != 0 || len(a.owners) != 0 || len(a.sources) != 0 {
		t.Fatal("expired records retained")
	}
}

func TestLoginIgnoresExpiredCookiesBeforeSweep(t *testing.T) {
	for _, name := range []string{accessCookie, uploadOwnerCookie} {
		t.Run(name, func(t *testing.T) {
			r := authCleanupRouter()
			now := time.Now()
			owner := &browserOwner{id: "old", expires: now.Add(time.Hour)}
			if name == uploadOwnerCookie {
				owner.expires = now
			}
			r.auth.owners[owner.id] = owner
			r.auth.sessions["old"] = accessSession{expires: now, owner: owner}
			w := authRequest(r, "POST", "/api/auth/login", `{"password":"test-password"}`, &http.Cookie{Name: name, Value: "old"}, "", false)
			if w.Code != http.StatusOK || w.Result().Cookies()[1].Value == owner.id {
				t.Fatal("login reused an expired credential")
			}
		})
	}
}

func TestLoginAtCapacity(t *testing.T) {
	r := authCleanupRouter()
	a := r.auth
	now := time.Now()
	for i := range maxBrowserOwners {
		key := fmt.Sprint(i)
		owner := &browserOwner{id: key, token: key, expires: now.Add(uploadOwnerLifetime)}
		a.owners[key] = owner
		if i < maxAccessSessions {
			a.sessions[key] = accessSession{expires: now.Add(sessionLifetime), owner: owner}
		}
	}
	login := func(cookie *http.Cookie, want int) {
		t.Helper()
		w := authRequest(r, "POST", "/api/auth/login", `{"password":"test-password"}`, cookie, "", false)
		if w.Code != want {
			t.Fatalf("login status %d, want %d", w.Code, want)
		}
	}
	login(nil, http.StatusServiceUnavailable)
	login(&http.Cookie{Name: accessCookie, Value: "0"}, http.StatusOK)
	if _, ok := a.sessions["0"]; ok {
		t.Fatal("old token survived rotation")
	}
	a.sessions["1"] = accessSession{expires: now, owner: a.owners["1"]}
	login(nil, http.StatusServiceUnavailable) // All upload owners are still live.
	a.owners[fmt.Sprint(maxBrowserOwners-1)].expires = now
	login(nil, http.StatusOK)
	if len(a.sessions) != maxAccessSessions || len(a.owners) != maxBrowserOwners {
		t.Fatal("capacity was not reclaimed correctly")
	}
}

func TestConcurrentAuthCleanup(t *testing.T) {
	r := authCleanupRouter()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			w := authRequest(r, "POST", "/api/auth/login", `{"password":"test-password"}`, nil, "", false)
			if w.Code != http.StatusOK {
				t.Errorf("login status %d", w.Code)
				return
			}
			cookie := w.Result().Cookies()[0]
			r.ExpireAuth(time.Now())
			if w := authRequest(r, "GET", "/api/auth/status", "", cookie, "", false); w.Code != http.StatusOK ||
				!strings.Contains(w.Body.String(), `"authenticated":true`) {
				t.Error("live session rejected")
			}
			if w := authRequest(r, "POST", "/api/auth/logout", "", cookie, "", false); w.Code != http.StatusNoContent {
				t.Errorf("logout status %d", w.Code)
			}
		})
	}
	wg.Wait()
	if len(r.auth.sessions) != 0 || len(r.auth.owners) != 0 {
		t.Fatal("logged-out sessions or owners retained")
	}
}
