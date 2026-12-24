package router

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func BenchmarkReauthenticate(b *testing.B) {
	gin.SetMode(gin.TestMode)
	for _, count := range []int{10, 1000, 4096} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			a := newAccessAuth("test-password")
			r := gin.New()
			r.POST("/login", a.login)
			now := time.Now()
			for i := range count * 2 {
				key := fmt.Sprintf("%064x", i)
				owner := &browserOwner{id: key, token: key, expires: now.Add(uploadOwnerLifetime)}
				a.owners[key] = owner
				if i < count {
					a.sessions[key] = accessSession{expires: now.Add(sessionLifetime), owner: owner}
				}
			}
			cookie := &http.Cookie{Name: uploadOwnerCookie, Value: fmt.Sprintf("%064x", 0)}
			for b.Loop() {
				clear(a.sources)
				if w := authRequest(r, "POST", "/login", `{"password":"test-password"}`, cookie, "", false); w.Code != http.StatusOK {
					b.Fatal(w.Code)
				}
			}
		})
	}
}

func BenchmarkSessionMixed(b *testing.B) {
	a := newAccessAuth("test-password")
	token := fmt.Sprintf("%064x", 1)
	a.sessions[token] = accessSession{expires: time.Now().Add(sessionLifetime)}
	req := httptest.NewRequest("GET", "/api/files", nil)
	req.AddCookie(&http.Cookie{Name: accessCookie, Value: token})
	req.AddCookie(&http.Cookie{Name: uploadOwnerCookie, Value: fmt.Sprintf("%064x", 2)})
	b.RunParallel(func(pb *testing.PB) {
		c := &gin.Context{Request: req}
		for i := 0; pb.Next(); i++ {
			// Mix one login limiter update into every 100 session lookups.
			if i%100 == 0 {
				a.allowLogin("192.0.2.1", time.Now())
			}
			if _, ok := a.session(c); !ok {
				b.Error("session rejected")
				return
			}
		}
	})
}
