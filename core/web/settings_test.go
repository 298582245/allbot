package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChangePasswordRevokesAllAdminSessions(t *testing.T) {
	server := newAccessCodeTestServer(t, false, "")
	database := server.adapterManager.GetDatabase()
	if err := database.SetSetting("admin.password", "old-password", ""); err != nil {
		t.Fatalf("SetSetting returned error: %v", err)
	}
	first, _, err := server.createAdminSession()
	if err != nil {
		t.Fatalf("createAdminSession returned error: %v", err)
	}
	second, _, err := server.createAdminSession()
	if err != nil {
		t.Fatalf("createAdminSession returned error: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/settings/password", strings.NewReader(`{"old_password":"old-password","new_password":"new-password"}`))
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: first})
	response := httptest.NewRecorder()

	server.handleChangePassword(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("handleChangePassword status = %d, body = %s", response.Code, response.Body.String())
	}
	if server.validAdminToken(first) || server.validAdminToken(second) {
		t.Fatal("expected password change to invalidate every admin session")
	}
	if valid, err := database.VerifyAdminPassword("new-password"); err != nil || !valid {
		t.Fatalf("VerifyAdminPassword(new password) = %v, %v", valid, err)
	}
	cookie := accessCodeResponseCookie(t, response, sessionCookieName)
	if cookie.Value != "" || cookie.MaxAge != -1 {
		t.Fatalf("session clear cookie = value %q maxAge %d, expected empty value and maxAge -1", cookie.Value, cookie.MaxAge)
	}
}
