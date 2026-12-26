package router

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"sync"
	"time"

	"github.com/MARETU01/gothrough/internal/handler"
	"github.com/gin-gonic/gin"
)

const accessCookie = "gothrough_session"
const uploadOwnerCookie = "gothrough_upload_owner"
const uploadOwnerContext = "gothrough.upload_owner"
const sessionLifetime = 12 * time.Hour

// Allow logout and reauthentication through the maximum idle-upload lifetime.
const uploadOwnerLifetime = 37 * time.Hour
const maxAccessSessions = 4096
const maxBrowserOwners = 8192
const maxLoginSources = 4096
const loginSourceLifetime = 2 * time.Minute

type loginBucket struct {
	tokens   float64
	refilled time.Time
}

type browserOwner struct {
	id, token string
	expires   time.Time
	ctx       context.Context
	cancel    context.CancelFunc
}

type accessSession struct {
	expires time.Time
	owner   *browserOwner
}

// Sessions are private to this process. Restarting or changing the password
// revokes them all; logout revokes the individual token immediately.
type accessAuth struct {
	enabled  bool
	password [32]byte

	mu       sync.RWMutex // sessions and their upload owners change together
	sessions map[string]accessSession
	owners   map[string]*browserOwner

	limiterMu sync.Mutex
	sources   map[string]loginBucket
	logins    chan struct{}
}

func newAccessAuth(password string) *accessAuth {
	return &accessAuth{
		enabled:  password != "",
		password: sha256.Sum256([]byte(password)),
		sessions: make(map[string]accessSession),
		owners:   make(map[string]*browserOwner),
		sources:  make(map[string]loginBucket),
		logins:   make(chan struct{}, 32),
	}
}

// Caller supplies a peer IP, or a client IP obtained through explicitly trusted
// proxies. Bounded storage and expiration prevent the limiter becoming a leak.
func (a *accessAuth) allowLogin(source string, now time.Time) bool {
	if address, err := netip.ParseAddr(source); err == nil {
		source = address.Unmap().String()
	} else {
		source = "unknown"
	}
	a.limiterMu.Lock()
	defer a.limiterMu.Unlock()
	bucket, exists := a.sources[source]
	if !exists {
		if len(a.sources) >= maxLoginSources {
			oldestKey := a.expireSourcesLocked(now)
			if len(a.sources) >= maxLoginSources {
				delete(a.sources, oldestKey)
			}
		}
		bucket = loginBucket{tokens: 10, refilled: now}
	}
	bucket.tokens = min(10, bucket.tokens+max(0, now.Sub(bucket.refilled).Seconds())/3)
	bucket.refilled = now
	allowed := bucket.tokens >= 1
	if allowed {
		bucket.tokens--
	}
	a.sources[source] = bucket
	return allowed
}

// ExpireAuth reclaims idle records on the application's cleanup tick.
func (r *Router) ExpireAuth(now time.Time) {
	a := r.auth
	if !a.enabled {
		return
	}
	a.mu.Lock()
	a.expireSessionsLocked(now)
	a.mu.Unlock()

	a.limiterMu.Lock()
	a.expireSourcesLocked(now)
	a.limiterMu.Unlock()
}

// Return the oldest remaining source in case admission still needs a slot.
func (a *accessAuth) expireSourcesLocked(now time.Time) string {
	oldestKey := ""
	var oldest time.Time
	for key, candidate := range a.sources {
		if now.Sub(candidate.refilled) >= loginSourceLifetime {
			delete(a.sources, key)
			continue
		}
		if oldestKey == "" || candidate.refilled.Before(oldest) {
			oldestKey, oldest = key, candidate.refilled
		}
	}
	return oldestKey
}

// expireSessionsLocked also runs on demand when a login needs a free slot.
// Access expiry must leave the longer-lived upload owner available for re-login.
func (a *accessAuth) expireSessionsLocked(now time.Time) {
	for key, session := range a.sessions {
		if !now.Before(session.expires) {
			delete(a.sessions, key)
		}
	}
	for key, owner := range a.owners {
		if !now.Before(owner.expires) {
			delete(a.owners, key)
		}
	}
}

func (a *accessAuth) session(c *gin.Context) (accessSession, bool) {
	token, err := c.Cookie(accessCookie)
	if err != nil {
		return accessSession{}, false
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	session, ok := a.sessions[token]
	return session, ok && time.Now().Before(session.expires)
}

func (a *accessAuth) status(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	_, authenticated := a.session(c)
	c.JSON(http.StatusOK, gin.H{"enabled": a.enabled, "authenticated": !a.enabled || authenticated})
}

func (a *accessAuth) requireSession(c *gin.Context) {
	if !a.enabled {
		return
	}
	c.Header("Cache-Control", "no-store")
	session, ok := a.session(c)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
			"code":  "AUTH_REQUIRED",
			"error": "请先输入访问口令",
		})
		return
	}
	c.Set(uploadOwnerContext, session.owner.ctx)
}

// Cookies alone do not authorize cross-origin mutations. Check the browser's
// Origin as well as Fetch Metadata; non-browser clients may omit both headers.
func (a *accessAuth) sameOrigin(c *gin.Context) {
	if !a.enabled || c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead {
		return
	}
	if origin := c.GetHeader("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host != c.Request.Host {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"code":  "ORIGIN_REJECTED",
				"error": "不允许跨站请求",
			})
			return
		}
	}
	if site := c.GetHeader("Sec-Fetch-Site"); site == "cross-site" {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
			"code":  "ORIGIN_REJECTED",
			"error": "不允许跨站请求",
		})
	}
}

// An expired access cookie cannot identify an owner between cleanup ticks.
// The separate owner cookie remains valid across ordinary access expiry.
func (a *accessAuth) ownerLocked(token, ownerID string, now time.Time) *browserOwner {
	owner := a.owners[ownerID]
	if session, ok := a.sessions[token]; ok && now.Before(session.expires) {
		owner = session.owner
	}
	if owner != nil && !now.Before(owner.expires) {
		return nil
	}
	return owner
}

func (a *accessAuth) login(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if !a.enabled {
		a.status(c)
		return
	}
	if !a.allowLogin(c.ClientIP(), time.Now()) {
		c.Header("Retry-After", "3")
		c.JSON(http.StatusTooManyRequests, gin.H{
			"code":  "AUTH_RATE_LIMITED",
			"error": "尝试过于频繁，请稍后再试",
		})
		return
	}
	// Bound simultaneous parsing independently from each source's rate budget.
	select {
	case a.logins <- struct{}{}:
		defer func() { <-a.logins }()
	default:
		c.Header("Retry-After", "3")
		c.JSON(http.StatusTooManyRequests, gin.H{
			"code":  "AUTH_RATE_LIMITED",
			"error": "尝试过于频繁，请稍后再试",
		})
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := handler.BindLimitedJSON(c, &req, 2048); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{
				"code":  "REQUEST_TOO_LARGE",
				"error": "请求体过大",
			})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"code": "INVALID_AUTH_REQUEST", "error": "无效的口令请求"})
		return
	}
	digest := sha256.Sum256([]byte(req.Password))
	if subtle.ConstantTimeCompare(digest[:], a.password[:]) != 1 {
		c.JSON(http.StatusUnauthorized, gin.H{"code": "AUTH_INVALID", "error": "访问口令不正确"})
		return
	}
	var random [64]byte
	if _, err := rand.Read(random[:]); err != nil {
		c.Status(http.StatusInternalServerError)
		return
	}
	token := hex.EncodeToString(random[:32])
	ownerID, _ := c.Cookie(uploadOwnerCookie)
	previousToken, _ := c.Cookie(accessCookie)
	a.mu.Lock()
	now := time.Now()
	owner := a.ownerLocked(previousToken, ownerID, now)
	// Rotating a token needs no extra capacity, even with a full table.
	replacing := false
	if owner != nil {
		_, replacing = a.sessions[owner.token]
	}
	full := func() bool {
		return (!replacing && len(a.sessions) >= maxAccessSessions) || (owner == nil && len(a.owners) >= maxBrowserOwners)
	}
	if full() {
		a.expireSessionsLocked(now)
	}
	if full() {
		a.mu.Unlock()
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"code":  "AUTH_BUSY",
			"error": "访问会话已满，请稍后再试",
		})
		return
	}
	if owner == nil {
		ctx, cancel := context.WithCancel(context.Background())
		owner = &browserOwner{id: hex.EncodeToString(random[32:]), ctx: ctx, cancel: cancel}
		a.owners[owner.id] = owner
	}
	delete(a.sessions, owner.token)
	owner.token, owner.expires = token, now.Add(uploadOwnerLifetime)
	a.sessions[token] = accessSession{expires: now.Add(sessionLifetime), owner: owner}
	a.mu.Unlock()
	a.setCookie(c, accessCookie, token, int(sessionLifetime.Seconds()))
	a.setCookie(c, uploadOwnerCookie, owner.id, int(uploadOwnerLifetime.Seconds()))
	c.JSON(http.StatusOK, gin.H{"enabled": true, "authenticated": true})
}

func (a *accessAuth) setCookie(c *gin.Context, name, value string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/api",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   c.Request.TLS != nil,
		SameSite: http.SameSiteStrictMode,
	})
}

func (a *accessAuth) logout(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	token, _ := c.Cookie(accessCookie)
	ownerID, _ := c.Cookie(uploadOwnerCookie)
	a.mu.Lock()
	if owner := a.ownerLocked(token, ownerID, time.Now()); owner != nil {
		delete(a.sessions, owner.token)
		delete(a.owners, owner.id)
		// Cancellation schedules cleanup and interrupts streams. It never waits
		// for a transfer to release its lifecycle lock.
		owner.cancel()
	}
	a.mu.Unlock()
	a.setCookie(c, accessCookie, "", -1)
	a.setCookie(c, uploadOwnerCookie, "", -1)
	c.Status(http.StatusNoContent)
}
