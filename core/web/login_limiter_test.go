package web

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAdminLoginLimiterBlocksAfterFailureLimit(t *testing.T) {
	now := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	limiter := newAdminLoginLimiter()
	limiter.now = func() time.Time { return now }

	for attempt := 0; attempt < adminLoginFailureLimit; attempt++ {
		limiter.recordFailure("admin\x00127.0.0.1")
	}

	blocked, retryAfter := limiter.blocked("admin\x00127.0.0.1")
	if !blocked {
		t.Fatal("expected login attempts to be blocked")
	}
	if retryAfter != adminLoginFailureWindow {
		t.Fatalf("retryAfter = %s, expected %s", retryAfter, adminLoginFailureWindow)
	}
}

func TestAdminLoginLimiterClearsOnSuccess(t *testing.T) {
	limiter := newAdminLoginLimiter()
	key := "admin\x00127.0.0.1"
	limiter.recordFailure(key)
	limiter.clear(key)

	blocked, _ := limiter.blocked(key)
	if blocked {
		t.Fatal("expected successful login to clear failures")
	}
}

func TestAdminLoginLimiterExpiresFailures(t *testing.T) {
	now := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	limiter := newAdminLoginLimiter()
	limiter.now = func() time.Time { return now }
	key := "admin\x00127.0.0.1"
	for attempt := 0; attempt < adminLoginFailureLimit; attempt++ {
		limiter.recordFailure(key)
	}

	now = now.Add(adminLoginFailureWindow)
	blocked, _ := limiter.blocked(key)
	if blocked {
		t.Fatal("expected failures to expire")
	}
}

func TestAdminLoginKeyUsesRemoteHost(t *testing.T) {
	request := httptest.NewRequest("POST", "/api/login", nil)
	request.RemoteAddr = "192.0.2.10:4321"
	if got, want := adminLoginKey(request, " Admin "), "admin\x00192.0.2.10"; got != want {
		t.Fatalf("adminLoginKey = %q, expected %q", got, want)
	}
}

func TestAdminLoginLimiterEnforcesPerIPAndGlobalRequestRates(t *testing.T) {
	now := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	limiter := newAdminLoginLimiter()
	limiter.now = func() time.Time { return now }

	for attempt := 0; attempt < adminLoginIPRequestLimit; attempt++ {
		if allowed, _ := limiter.allowRequest("ip\x00127.0.0.1"); !allowed {
			t.Fatalf("request %d was unexpectedly rejected", attempt+1)
		}
	}
	if allowed, retryAfter := limiter.allowRequest("ip\x00127.0.0.1"); allowed || retryAfter != adminLoginRequestWindow {
		t.Fatalf("per-IP limit result = allowed %v, retryAfter %s", allowed, retryAfter)
	}

	limiter = newAdminLoginLimiter()
	limiter.now = func() time.Time { return now }
	for attempt := 0; attempt < adminLoginGlobalRequestLimit; attempt++ {
		if allowed, _ := limiter.allowRequest("ip\x00192.0.2." + strconv.Itoa(attempt+1)); !allowed {
			t.Fatalf("global request %d was unexpectedly rejected", attempt+1)
		}
	}
	if allowed, retryAfter := limiter.allowRequest("ip\x00198.51.100.1"); allowed || retryAfter != adminLoginRequestWindow {
		t.Fatalf("global limit result = allowed %v, retryAfter %s", allowed, retryAfter)
	}
}

func TestAdminLoginLimiterCapsConcurrentPasswordChecks(t *testing.T) {
	limiter := newAdminLoginLimiter()
	for attempt := 0; attempt < adminLoginMaxPasswordChecks; attempt++ {
		if !limiter.tryPasswordCheck() {
			t.Fatalf("password check slot %d was unexpectedly unavailable", attempt+1)
		}
	}
	if limiter.tryPasswordCheck() {
		t.Fatal("expected password check slots to be capped")
	}
	limiter.releasePasswordCheck()
	if !limiter.tryPasswordCheck() {
		t.Fatal("expected a released password check slot to be reusable")
	}
}

func TestAdminLoginFailureLimitAppliesAcrossUsernamesByIP(t *testing.T) {
	server := newAccessCodeTestServer(t, false, "")
	for attempt := 0; attempt < adminLoginIPFailureLimit; attempt++ {
		request := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"username":"missing-`+string(rune('a'+attempt))+`","password":"wrong"}`))
		request.RemoteAddr = "192.0.2.10:1234"
		response := httptest.NewRecorder()
		server.handleLogin(response, request)
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("unknown username attempt %d status=%d body=%s", attempt+1, response.Code, response.Body.String())
		}
	}
	request := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"username":"admin","password":"wrong"}`))
	request.RemoteAddr = "192.0.2.10:1234"
	response := httptest.NewRecorder()
	server.handleLogin(response, request)
	if response.Code != http.StatusTooManyRequests {
		t.Fatalf("login after IP failures status=%d body=%s", response.Code, response.Body.String())
	}
}
