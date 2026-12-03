package app

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
)

// loginFrom posts a login from the given client address.
func loginFrom(t *testing.T, addr, identifier, password string) int {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"identifier": identifier, "password": password})
	req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = addr + ":4321"
	rec := httptest.NewRecorder()
	testRouter.ServeHTTP(rec, req)
	return rec.Code
}

// Wrong passwords from one address are throttled there, without locking the owner out from another one.
func TestLoginThrottleIsPerAddress(t *testing.T) {
	if RedisClient == nil {
		t.Skip("login throttling needs Redis")
	}
	resetDB(t)
	const email = "owner@example.test"
	signupVerified(t, "Owner", email)

	const attacker, owner = "198.51.100.7", "203.0.113.20"
	for i := 0; i < 10; i++ {
		if got := loginFrom(t, attacker, email, "wrong-password"); got != 401 {
			t.Fatalf("wrong password %d: got %d, want 401", i+1, got)
		}
	}
	if got := loginFrom(t, attacker, email, "wrong-password"); got != 429 {
		t.Errorf("11th wrong password from the same address: got %d, want 429", got)
	}
	if got := loginFrom(t, owner, email, strongPassword); got != 200 {
		t.Errorf("owner's correct password from another address: got %d, want 200", got)
	}
}
