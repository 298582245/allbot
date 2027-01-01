package web

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	adminLoginFailureLimit       = 5
	adminLoginFailureWindow      = 5 * time.Minute
	adminLoginIPFailureLimit     = 5
	adminLoginIPRequestLimit     = 10
	adminLoginGlobalRequestLimit = 300
	adminLoginRequestWindow      = time.Minute
	adminLoginMaxPasswordChecks  = 2
)

type adminLoginAttempt struct {
	windowStart time.Time
	failures    int
}

type adminLoginLimiter struct {
	mu                sync.Mutex
	entries           map[string]adminLoginAttempt
	ipRequests        map[string]adminLoginRateEntry
	globalWindowStart time.Time
	globalRequests    int
	passwordChecks    chan struct{}
	now               func() time.Time
}

type adminLoginRateEntry struct {
	windowStart time.Time
	requests    int
}

func newAdminLoginLimiter() *adminLoginLimiter {
	return &adminLoginLimiter{
		entries:        map[string]adminLoginAttempt{},
		ipRequests:     map[string]adminLoginRateEntry{},
		passwordChecks: make(chan struct{}, adminLoginMaxPasswordChecks),
		now:            time.Now,
	}
}

func (s *Server) loginLimiterForRequest() *adminLoginLimiter {
	s.loginLimiterMu.Lock()
	defer s.loginLimiterMu.Unlock()
	if s.loginLimiter == nil {
		s.loginLimiter = newAdminLoginLimiter()
	}
	return s.loginLimiter
}

func (l *adminLoginLimiter) blocked(key string) (bool, time.Duration) {
	if l == nil || strings.TrimSpace(key) == "" {
		return false, 0
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cleanupLocked(now)
	entry, ok := l.entries[key]
	if !ok || entry.failures < adminLoginFailureLimit {
		return false, 0
	}
	retryAfter := entry.windowStart.Add(adminLoginFailureWindow).Sub(now)
	if retryAfter <= 0 {
		delete(l.entries, key)
		return false, 0
	}
	return true, retryAfter
}

func (l *adminLoginLimiter) blockedIP(key string) (bool, time.Duration) {
	if l == nil || strings.TrimSpace(key) == "" {
		return false, 0
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cleanupLocked(now)
	entry, ok := l.entries[key]
	if !ok || entry.failures < adminLoginIPFailureLimit {
		return false, 0
	}
	retryAfter := entry.windowStart.Add(adminLoginFailureWindow).Sub(now)
	if retryAfter <= 0 {
		delete(l.entries, key)
		return false, 0
	}
	return true, retryAfter
}

func (l *adminLoginLimiter) allowRequest(ipKey string) (bool, time.Duration) {
	if l == nil || strings.TrimSpace(ipKey) == "" {
		return false, adminLoginRequestWindow
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cleanupLocked(now)
	if !now.Before(l.globalWindowStart.Add(adminLoginRequestWindow)) {
		l.globalWindowStart = now
		l.globalRequests = 0
	}
	ipEntry, ok := l.ipRequests[ipKey]
	if !ok || !now.Before(ipEntry.windowStart.Add(adminLoginRequestWindow)) {
		ipEntry = adminLoginRateEntry{windowStart: now}
	}
	if ipEntry.requests >= adminLoginIPRequestLimit {
		return false, ipEntry.windowStart.Add(adminLoginRequestWindow).Sub(now)
	}
	if l.globalRequests >= adminLoginGlobalRequestLimit {
		return false, l.globalWindowStart.Add(adminLoginRequestWindow).Sub(now)
	}
	ipEntry.requests++
	l.ipRequests[ipKey] = ipEntry
	l.globalRequests++
	return true, 0
}

func (l *adminLoginLimiter) tryPasswordCheck() bool {
	if l == nil {
		return false
	}
	select {
	case l.passwordChecks <- struct{}{}:
		return true
	default:
		return false
	}
}

func (l *adminLoginLimiter) releasePasswordCheck() {
	if l != nil {
		<-l.passwordChecks
	}
}

func (l *adminLoginLimiter) recordFailure(key string) {
	if l == nil || strings.TrimSpace(key) == "" {
		return
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cleanupLocked(now)
	entry, ok := l.entries[key]
	if !ok || !now.Before(entry.windowStart.Add(adminLoginFailureWindow)) {
		entry = adminLoginAttempt{windowStart: now}
	}
	entry.failures++
	l.entries[key] = entry
}

func (l *adminLoginLimiter) clear(key string) {
	if l == nil || strings.TrimSpace(key) == "" {
		return
	}
	l.mu.Lock()
	delete(l.entries, key)
	l.mu.Unlock()
}

func (l *adminLoginLimiter) cleanupLocked(now time.Time) {
	for key, entry := range l.entries {
		if !now.Before(entry.windowStart.Add(adminLoginFailureWindow)) {
			delete(l.entries, key)
		}
	}
	for key, entry := range l.ipRequests {
		if !now.Before(entry.windowStart.Add(adminLoginRequestWindow)) {
			delete(l.ipRequests, key)
		}
	}
}

func adminLoginKey(r *http.Request, username string) string {
	remote := adminLoginRemoteHost(r)
	return strings.ToLower(strings.TrimSpace(username)) + "\x00" + remote
}

func adminLoginIPKey(r *http.Request) string {
	return "ip\x00" + adminLoginRemoteHost(r)
}

func adminLoginRemoteHost(r *http.Request) string {
	remote := strings.TrimSpace(r.RemoteAddr)
	if host, _, err := net.SplitHostPort(remote); err == nil {
		remote = host
	}
	if remote == "" {
		remote = "unknown"
	}
	return remote
}
