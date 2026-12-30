package app

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/golang-jwt/jwt/v5"
)

const (
	testAPNsToken = "a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90"
	testFCMToken  = "fcm-token_abc:APA91bHPRgkF3JUikC4ENAHEeMrd41Zxv3hVZjC9KtT8OvPVGJ-hQMRKRrZuJAEcl7B338qju59zJMjw2DELjzEvxwYv7hH5Ynpc1ODQ0aT4U4OFEeco8ohsN5PjL1iC2dNtk2BAokeMCg2ZXKqpc8FXKmhX94kIxQ"
)

func pemKey(t *testing.T, key any) string {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

type sentMobile struct {
	platform, token string
	sandbox         bool
	msg             mobileMessage
}

// stubMobile turns APNs and FCM on and records what would be sent; gone marks every token invalid.
func stubMobile(t *testing.T, gone bool) (*[]sentMobile, *sync.Mutex) {
	t.Helper()
	t.Setenv("APNS_KEY_ID", "KEY1234567")
	t.Setenv("APNS_TEAM_ID", "TEAM123456")
	t.Setenv("APNS_TOPIC", "com.fahmialfareza.sakdulur")
	t.Setenv("APNS_PRIVATE_KEY", "unused by the stub")
	t.Setenv("FCM_SERVICE_ACCOUNT_JSON", `{"project_id":"p"}`)
	var mu sync.Mutex
	sent := []sentMobile{}
	origA, origF := sendAPNs, sendFCM
	sendAPNs = func(_ context.Context, token string, sandbox bool, m mobileMessage) (bool, error) {
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, sentMobile{"ios", token, sandbox, m})
		return gone, nil
	}
	sendFCM = func(_ context.Context, token string, m mobileMessage) (bool, error) {
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, sentMobile{"android", token, false, m})
		return gone, nil
	}
	t.Cleanup(func() { notifyWG.Wait(); sendAPNs, sendFCM = origA, origF })
	return &sent, &mu
}

func TestDeviceTokenRegistration(t *testing.T) {
	resetDB(t)
	expectStatus(t, "", 401, []routeCase{{"POST", "/api/me/devices", map[string]any{"platform": "ios", "token": testAPNsToken}}})
	expectStatus(t, alice, 400, []routeCase{
		{"POST", "/api/me/devices", map[string]any{"platform": "windows", "token": testAPNsToken}},
		{"POST", "/api/me/devices", map[string]any{"platform": "ios", "token": "not-hex"}},
		{"POST", "/api/me/devices", map[string]any{"platform": "ios", "token": "abcd"}},
		{"POST", "/api/me/devices", map[string]any{"platform": "android", "token": "short"}},
		{"POST", "/api/me/devices", map[string]any{"platform": "android", "token": "has spaces and <tags> in it, which no token has"}},
	})
	expectStatus(t, alice, 201, []routeCase{
		{"POST", "/api/me/devices", map[string]any{"platform": "ios", "token": testAPNsToken, "sandbox": true}},
		{"POST", "/api/me/devices", map[string]any{"platform": "android", "token": testFCMToken, "sandbox": true}},
	})
	var rows []deviceTokenRow
	DB.Raw("SELECT platform, sandbox FROM device_tokens ORDER BY platform").Scan(&rows)
	if len(rows) != 2 || rows[0].Platform != "android" || rows[0].Sandbox || !rows[1].Sandbox {
		t.Fatalf("stored: %+v (sandbox only applies to ios)", rows)
	}
	// The same device signing in to another account moves the token there.
	expectStatus(t, carol, 201, []routeCase{{"POST", "/api/me/devices", map[string]any{"platform": "ios", "token": testAPNsToken}}})
	var owner string
	DB.Raw("SELECT user_id FROM device_tokens WHERE token = ?", testAPNsToken).Scan(&owner)
	if owner != carol {
		t.Errorf("token owner = %s, want carol", owner)
	}
	// Removing only touches the caller's own tokens.
	call(t, alice, "DELETE", "/api/me/devices", map[string]any{"token": testAPNsToken})
	DB.Raw("SELECT user_id FROM device_tokens WHERE token = ?", testAPNsToken).Scan(&owner)
	if owner != carol {
		t.Errorf("alice removed carol's token")
	}
	call(t, carol, "DELETE", "/api/me/devices", map[string]any{"token": testAPNsToken})
	var n int64
	DB.Table("device_tokens").Where("token = ?", testAPNsToken).Count(&n)
	if n != 0 {
		t.Errorf("token not removed")
	}
}

func TestMobilePushDelivery(t *testing.T) {
	resetDB(t)
	sent, mu := stubMobile(t, false)
	aliceToken := tokenFor(t, alice)
	callWith(t, aliceToken, "POST", "/api/me/devices", map[string]any{"platform": "ios", "token": testAPNsToken, "sandbox": true})
	callWith(t, aliceToken, "POST", "/api/me/devices", map[string]any{"platform": "android", "token": testFCMToken})

	call(t, bob, "POST", "/api/trees/"+treeA+"/people", personForm)
	call(t, bob, "POST", "/api/trees/"+treeA+"/people", personForm) // grouped: no second push
	notifyWG.Wait()
	mu.Lock()
	if len(*sent) != 2 {
		t.Fatalf("pushes: %+v", *sent)
	}
	for _, s := range *sent {
		want := mobileMessage{ID: s.msg.ID, Title: "A", Body: "u-bob made a change in A", URL: "/app/t/" + treeA, Tag: "activity:" + treeA, Thread: treeA}
		if s.msg != want || s.msg.ID == "" {
			t.Errorf("%s message: %+v", s.platform, s.msg)
		}
		if s.platform == "ios" && !s.sandbox {
			t.Errorf("ios token registered as sandbox was sent to production")
		}
	}
	*sent = (*sent)[:0]
	mu.Unlock()

	// Signed out: nothing goes to that session's devices.
	callWith(t, aliceToken, "POST", "/api/auth/logout", map[string]any{})
	call(t, alice, "POST", "/api/me/notifications/read", map[string]any{})
	call(t, bob, "POST", "/api/trees/"+treeA+"/people", personForm)
	notifyWG.Wait()
	mu.Lock()
	if len(*sent) != 0 {
		t.Errorf("pushed to a signed-out session: %+v", *sent)
	}
	mu.Unlock()
}

func TestMobilePushDropsInvalidTokens(t *testing.T) {
	resetDB(t)
	stubMobile(t, true)
	call(t, alice, "POST", "/api/me/devices", map[string]any{"platform": "android", "token": testFCMToken})
	call(t, bob, "POST", "/api/trees/"+treeA+"/people", personForm)
	notifyWG.Wait()
	var n int64
	DB.Table("device_tokens").Count(&n)
	if n != 0 {
		t.Errorf("an invalid token should be deleted, %d left", n)
	}
}

// The real APNs sender: HTTP/2, ES256 provider token, headers and payload Apple expects.
func TestSendAPNsRequest(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	t.Setenv("APNS_KEY_ID", "KEY1234567")
	t.Setenv("APNS_TEAM_ID", "TEAM123456")
	t.Setenv("APNS_TOPIC", "com.fahmialfareza.sakdulur")
	t.Setenv("APNS_PRIVATE_KEY", strings.ReplaceAll(pemKey(t, key), "\n", `\n`)) // escaped newlines are accepted
	var got *http.Request
	var body map[string]any
	status, reason := http.StatusOK, ""
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(status)
		if reason != "" {
			_, _ = w.Write([]byte(`{"reason":"` + reason + `"}`))
		}
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	origHosts, origClient := apnsHosts, mobileHTTPClient
	apnsHosts = map[bool]string{false: srv.URL, true: srv.URL + "/sandbox"}
	mobileHTTPClient = srv.Client()
	defer func() { apnsHosts, mobileHTTPClient = origHosts, origClient }()

	m := mobileMessage{ID: "n1", Title: "Tree", Body: "Hello", URL: "/app/t/t1", Tag: "activity:t1", Thread: "t1"}
	gone, err := sendAPNs(context.Background(), testAPNsToken, true, m)
	if err != nil || gone {
		t.Fatalf("send: gone=%v err=%v", gone, err)
	}
	if got.ProtoMajor != 2 || got.URL.Path != "/sandbox/3/device/"+testAPNsToken {
		t.Errorf("request: %s %s", got.Proto, got.URL.Path)
	}
	for h, want := range map[string]string{"apns-topic": "com.fahmialfareza.sakdulur", "apns-push-type": "alert", "apns-priority": "10", "apns-collapse-id": "activity:t1"} {
		if got.Header.Get(h) != want {
			t.Errorf("%s = %q, want %q", h, got.Header.Get(h), want)
		}
	}
	bearer := strings.TrimPrefix(got.Header.Get("authorization"), "bearer ")
	tok, err := jwt.Parse(bearer, func(*jwt.Token) (any, error) { return &key.PublicKey, nil }, jwt.WithValidMethods([]string{"ES256"}))
	if err != nil || tok.Header["kid"] != "KEY1234567" || tok.Claims.(jwt.MapClaims)["iss"] != "TEAM123456" {
		t.Errorf("provider token: %v %v", err, tok)
	}
	aps := body["aps"].(map[string]any)
	if aps["alert"].(map[string]any)["body"] != "Hello" || aps["thread-id"] != "t1" || body["url"] != "/app/t/t1" || body["id"] != "n1" {
		t.Errorf("payload: %v", body)
	}

	status, reason = http.StatusGone, "Unregistered"
	if gone, err := sendAPNs(context.Background(), testAPNsToken, false, m); !gone || err != nil {
		t.Errorf("410 Unregistered: gone=%v err=%v", gone, err)
	}
	status, reason = http.StatusTooManyRequests, "TooManyRequests"
	if gone, err := sendAPNs(context.Background(), testAPNsToken, false, m); gone || err == nil {
		t.Errorf("429 should be an error and keep the token: gone=%v err=%v", gone, err)
	}
}

// The real FCM sender: service-account OAuth token, then the HTTP v1 message.
func TestSendFCMRequest(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	var msg map[string]any
	var auth string
	tokenCalls := 0
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			tokenCalls++
			_ = r.ParseForm()
			if r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" || r.Form.Get("assertion") == "" {
				http.Error(w, "bad grant", 400)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"access-1","token_type":"Bearer","expires_in":3600}`))
		case r.URL.Path == "/v1/projects/family-test/messages:send":
			auth = r.Header.Get("Authorization")
			_ = json.NewDecoder(r.Body).Decode(&msg)
			if fail {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":{"code":404,"status":"NOT_FOUND","details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"UNREGISTERED"}]}}`))
				return
			}
			_, _ = w.Write([]byte(`{"name":"projects/family-test/messages/1"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	acc, _ := json.Marshal(map[string]string{"type": "service_account", "project_id": "family-test", "client_email": "push@family-test.iam.gserviceaccount.com", "private_key": pemKey(t, key), "token_uri": srv.URL + "/token"})
	t.Setenv("FCM_SERVICE_ACCOUNT_JSON", string(acc))
	origEndpoint := fcmEndpoint
	fcmEndpoint = srv.URL + "/v1/projects/%s/messages:send"
	defer func() { fcmEndpoint = origEndpoint }()

	m := mobileMessage{ID: "n1", Title: "Tree", Body: "Hello", URL: "/app/t/t1", Tag: "activity:t1"}
	for range 2 {
		if gone, err := sendFCM(context.Background(), testFCMToken, m); gone || err != nil {
			t.Fatalf("send: gone=%v err=%v", gone, err)
		}
	}
	if auth != "Bearer access-1" || tokenCalls != 1 {
		t.Errorf("auth %q, token requests %d (the access token should be reused)", auth, tokenCalls)
	}
	message := msg["message"].(map[string]any)
	android := message["android"].(map[string]any)
	if message["token"] != testFCMToken || message["notification"].(map[string]any)["body"] != "Hello" ||
		message["data"].(map[string]any)["url"] != "/app/t/t1" || android["collapse_key"] != "activity:t1" ||
		android["notification"].(map[string]any)["channel_id"] != "notifications" {
		t.Errorf("message: %v", msg)
	}
	fail = true
	if gone, err := sendFCM(context.Background(), testFCMToken, m); !gone || err != nil {
		t.Errorf("UNREGISTERED: gone=%v err=%v", gone, err)
	}
}
