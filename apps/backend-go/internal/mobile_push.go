package app

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/oauth2"
	googlejwt "golang.org/x/oauth2/jwt"
)

// Phone app push: APNs for the iOS app, FCM for the Android app. Each is off unless configured:
//
//	APNS_KEY_ID, APNS_TEAM_ID, APNS_PRIVATE_KEY (the .p8, newlines or \n), APNS_TOPIC (the app's bundle id)
//	FCM_SERVICE_ACCOUNT_JSON (a Firebase service account allowed to send messages)
//
// The apps register their device token (POST /api/me/devices); like Web Push subscriptions, a token is used only
// while the session that registered it is live.

// ---- device tokens ----

var (
	apnsTokenPattern = regexp.MustCompile(`^[0-9a-fA-F]{64,200}$`)
	fcmTokenPattern  = regexp.MustCompile(`^[A-Za-z0-9_:\-]+$`)
)

func validDeviceToken(platform, token string) bool {
	switch platform {
	case "ios":
		return apnsTokenPattern.MatchString(token)
	case "android":
		return len(token) >= 20 && len(token) <= 4096 && fcmTokenPattern.MatchString(token)
	}
	return false
}

// maxDeviceTokens per user; the oldest are dropped beyond it.
const maxDeviceTokens = 20

func saveDeviceTokenRepo(ctx context.Context, userID, sessionID, platform, token string, sandbox bool) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := DB.WithContext(ctx).Exec(`
		INSERT INTO device_tokens (id, user_id, session_id, platform, token, sandbox)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (token) DO UPDATE SET user_id = EXCLUDED.user_id, session_id = EXCLUDED.session_id,
			platform = EXCLUDED.platform, sandbox = EXCLUDED.sandbox, created_at = now()`,
		uuid.Must(uuid.NewV7()).String(), userID, sessionID, platform, token, sandbox).Error
	if err != nil {
		return err
	}
	return DB.WithContext(ctx).Exec(`
		DELETE FROM device_tokens WHERE user_id = ? AND id NOT IN (
			SELECT id FROM device_tokens WHERE user_id = ? ORDER BY created_at DESC LIMIT ?)`,
		userID, userID, maxDeviceTokens).Error
}

func deleteDeviceTokenRepo(ctx context.Context, userID, token string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return DB.WithContext(ctx).Exec(`DELETE FROM device_tokens WHERE user_id = ? AND token = ?`, userID, token).Error
}

type deviceTokenRow struct {
	ID       string
	Platform string
	Token    string
	Sandbox  bool
}

func liveDeviceTokens(ctx context.Context, userID string) ([]deviceTokenRow, error) {
	var rows []deviceTokenRow
	err := DB.WithContext(ctx).Raw(`
		SELECT d.id, d.platform, d.token, d.sandbox FROM device_tokens d
		JOIN sessions s ON s.id = d.session_id AND s.revoked_at IS NULL AND s.expires_at > now()
		WHERE d.user_id = ?`, userID).Scan(&rows).Error
	return rows, err
}

// mobileMessage is what the apps show and open.
type mobileMessage struct {
	ID, Title, Body, URL, Tag, Thread string
}

// pushToDevices sends a new notification to the user's live phone app tokens.
func pushToDevices(ctx context.Context, userID string, m mobileMessage) {
	if !apnsEnabled() && !fcmEnabled() {
		return
	}
	devices, err := liveDeviceTokens(ctx, userID)
	if err != nil {
		slog.Error("device tokens", "error", err)
		return
	}
	for _, d := range devices {
		var gone bool
		var err error
		switch {
		case d.Platform == "ios" && apnsEnabled():
			gone, err = sendAPNs(ctx, d.Token, d.Sandbox, m)
		case d.Platform == "android" && fcmEnabled():
			gone, err = sendFCM(ctx, d.Token, m)
		default:
			continue
		}
		if err != nil {
			slog.Warn("mobile push failed", "platform", d.Platform, "error", err)
		}
		if gone {
			// The app was uninstalled or its token replaced: forget it.
			if err := DB.WithContext(ctx).Exec(`DELETE FROM device_tokens WHERE id = ?`, d.ID).Error; err != nil {
				slog.Error("device token cleanup", "error", err)
			}
		}
	}
}

var mobileHTTPClient = &http.Client{Timeout: 15 * time.Second} // HTTP/2 over TLS, which APNs requires

// ---- APNs ----

func apnsEnabled() bool {
	return os.Getenv("APNS_KEY_ID") != "" && os.Getenv("APNS_TEAM_ID") != "" && os.Getenv("APNS_PRIVATE_KEY") != "" && os.Getenv("APNS_TOPIC") != ""
}

var apnsAuth struct {
	sync.Mutex
	key    *ecdsa.PrivateKey
	keyPEM string
	token  string
	issued time.Time
}

// apnsBearer is the provider token: an ES256 JWT, reused for 40 minutes (Apple wants 20 to 60).
func apnsBearer() (string, error) {
	apnsAuth.Lock()
	defer apnsAuth.Unlock()
	pem := strings.ReplaceAll(os.Getenv("APNS_PRIVATE_KEY"), `\n`, "\n")
	if apnsAuth.key == nil || apnsAuth.keyPEM != pem {
		key, err := jwt.ParseECPrivateKeyFromPEM([]byte(pem))
		if err != nil {
			return "", fmt.Errorf("APNS_PRIVATE_KEY: %w", err)
		}
		apnsAuth.key, apnsAuth.keyPEM, apnsAuth.token = key, pem, ""
	}
	if apnsAuth.token != "" && time.Since(apnsAuth.issued) < 40*time.Minute {
		return apnsAuth.token, nil
	}
	now := time.Now()
	tok := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{"iss": os.Getenv("APNS_TEAM_ID"), "iat": now.Unix()})
	tok.Header["kid"] = os.Getenv("APNS_KEY_ID")
	s, err := tok.SignedString(apnsAuth.key)
	if err != nil {
		return "", err
	}
	apnsAuth.token, apnsAuth.issued = s, now
	return s, nil
}

var apnsHosts = map[bool]string{false: "https://api.push.apple.com", true: "https://api.sandbox.push.apple.com"}

// sendAPNs delivers one alert; gone=true when the token is no longer valid. Tests replace it.
var sendAPNs = func(ctx context.Context, token string, sandbox bool, m mobileMessage) (gone bool, err error) {
	bearer, err := apnsBearer()
	if err != nil {
		return false, err
	}
	aps := map[string]any{"alert": map[string]string{"title": m.Title, "body": m.Body}, "sound": "default"}
	if m.Thread != "" {
		aps["thread-id"] = m.Thread
	}
	payload, err := json.Marshal(map[string]any{"aps": aps, "url": m.URL, "id": m.ID})
	if err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apnsHosts[sandbox]+"/3/device/"+token, bytes.NewReader(payload))
	if err != nil {
		return false, err
	}
	req.Header.Set("authorization", "bearer "+bearer)
	req.Header.Set("apns-topic", os.Getenv("APNS_TOPIC"))
	req.Header.Set("apns-push-type", "alert")
	req.Header.Set("apns-priority", "10")
	req.Header.Set("apns-expiration", fmt.Sprint(time.Now().Add(24*time.Hour).Unix()))
	if m.Tag != "" && len(m.Tag) <= 64 {
		req.Header.Set("apns-collapse-id", m.Tag)
	}
	res, err := mobileHTTPClient.Do(req)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusOK {
		return false, nil
	}
	var body struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&body)
	switch body.Reason {
	case "BadDeviceToken", "Unregistered", "DeviceTokenNotForTopic", "ExpiredToken":
		return true, nil
	}
	if res.StatusCode == http.StatusGone {
		return true, nil
	}
	return false, fmt.Errorf("apns %d %s", res.StatusCode, body.Reason)
}

// ---- FCM (HTTP v1) ----

type fcmAccount struct {
	ProjectID   string `json:"project_id"`
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	TokenURI    string `json:"token_uri"`
}

func fcmEnabled() bool { return os.Getenv("FCM_SERVICE_ACCOUNT_JSON") != "" }

var fcmAuth struct {
	sync.Mutex
	raw     string
	project string
	source  oauth2.TokenSource
}

// fcmCredentials returns the project and an access-token source (tokens are cached until they expire).
func fcmCredentials() (string, oauth2.TokenSource, error) {
	fcmAuth.Lock()
	defer fcmAuth.Unlock()
	raw := os.Getenv("FCM_SERVICE_ACCOUNT_JSON")
	if fcmAuth.source != nil && fcmAuth.raw == raw {
		return fcmAuth.project, fcmAuth.source, nil
	}
	var acc fcmAccount
	if err := json.Unmarshal([]byte(raw), &acc); err != nil {
		return "", nil, fmt.Errorf("FCM_SERVICE_ACCOUNT_JSON: %w", err)
	}
	if acc.ProjectID == "" || acc.ClientEmail == "" || acc.PrivateKey == "" {
		return "", nil, errors.New("FCM_SERVICE_ACCOUNT_JSON: project_id, client_email and private_key are required")
	}
	if acc.TokenURI == "" {
		acc.TokenURI = "https://oauth2.googleapis.com/token"
	}
	cfg := &googlejwt.Config{
		Email:      acc.ClientEmail,
		PrivateKey: []byte(acc.PrivateKey),
		TokenURL:   acc.TokenURI,
		Scopes:     []string{"https://www.googleapis.com/auth/firebase.messaging"},
	}
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, mobileHTTPClient)
	fcmAuth.raw, fcmAuth.project, fcmAuth.source = raw, acc.ProjectID, cfg.TokenSource(ctx)
	return fcmAuth.project, fcmAuth.source, nil
}

// fcmEndpoint is where messages are sent; tests point it elsewhere.
var fcmEndpoint = "https://fcm.googleapis.com/v1/projects/%s/messages:send"

// sendFCM delivers one notification; gone=true when the token is no longer valid. Tests replace it.
var sendFCM = func(ctx context.Context, token string, m mobileMessage) (gone bool, err error) {
	project, source, err := fcmCredentials()
	if err != nil {
		return false, err
	}
	access, err := source.Token()
	if err != nil {
		return false, fmt.Errorf("fcm auth: %w", err)
	}
	payload, err := json.Marshal(fcmRequest(token, m))
	if err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf(fcmEndpoint, project), bytes.NewReader(payload))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	access.SetAuthHeader(req)
	res, err := mobileHTTPClient.Do(req)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusOK {
		return false, nil
	}
	var body struct {
		Error struct {
			Status  string `json:"status"`
			Details []struct {
				ErrorCode string `json:"errorCode"`
			} `json:"details"`
		} `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&body)
	code := body.Error.Status
	for _, d := range body.Error.Details {
		if d.ErrorCode != "" {
			code = d.ErrorCode
		}
	}
	if res.StatusCode == http.StatusNotFound || code == "UNREGISTERED" {
		return true, nil
	}
	return false, fmt.Errorf("fcm %d %s", res.StatusCode, code)
}

// fcmRequest is the HTTP v1 message: shown by Android itself when the app is in the background, with the page to
// open in data (the app reads it from the launch intent).
func fcmRequest(token string, m mobileMessage) map[string]any {
	notification := map[string]any{"channel_id": "notifications"}
	if m.Tag != "" {
		notification["tag"] = m.Tag
	}
	android := map[string]any{"priority": "high", "ttl": "86400s", "notification": notification}
	if m.Tag != "" {
		android["collapse_key"] = m.Tag
	}
	return map[string]any{"message": map[string]any{
		"token":        token,
		"notification": map[string]string{"title": m.Title, "body": m.Body},
		"data":         map[string]string{"url": m.URL, "id": m.ID},
		"android":      android,
	}}
}
