package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/google/uuid"
)

// Web Push (RFC 8030 with VAPID). Off unless VAPID_PUBLIC_KEY and VAPID_PRIVATE_KEY are set; generate a pair with
// `go run . -vapid-keys`. VAPID_SUBJECT is a contact for the push services (mailto: address or https URL).
//
// Each subscription belongs to the session that created it and is used only while that session is live.

func vapidKeys() (public, private string) {
	return strings.TrimSpace(os.Getenv("VAPID_PUBLIC_KEY")), strings.TrimSpace(os.Getenv("VAPID_PRIVATE_KEY"))
}

func pushEnabled() bool {
	pub, priv := vapidKeys()
	return pub != "" && priv != ""
}

func vapidSubject() string {
	s := strings.TrimSpace(os.Getenv("VAPID_SUBJECT"))
	if s == "" {
		s = "https://sakdulur.com"
	}
	return strings.TrimPrefix(s, "mailto:") // webpush-go adds "mailto:" to anything that is not an https URL
}

// GenerateVAPIDKeys prints a new key pair for the environment.
func GenerateVAPIDKeys(w io.Writer) error {
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, "VAPID_PUBLIC_KEY="+pub+"\nVAPID_PRIVATE_KEY="+priv+"\n")
	return err
}

// pushHosts are the browsers' push services. Subscriptions elsewhere are refused, so the server never posts to
// an address a client made up.
var pushHosts = []string{
	"fcm.googleapis.com",        // Chrome, Edge on Android, Opera, Brave, Samsung Internet
	"push.services.mozilla.com", // Firefox
	"notify.windows.com",        // Edge on Windows
	"push.apple.com",            // Safari
}

func validPushEndpoint(raw string) bool {
	if len(raw) > 1024 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, h := range pushHosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

// validPushKey checks a base64url (padded or not) key of the expected decoded length.
func validPushKey(s string, size int) bool {
	if len(s) > 128 {
		return false
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
	return err == nil && len(b) == size
}

type pushSubscriptionRow struct {
	ID       string
	Endpoint string
	P256dh   string
	Auth     string
}

// maxPushSubscriptions per user; the oldest are dropped beyond it.
const maxPushSubscriptions = 20

func savePushSubscriptionRepo(ctx context.Context, userID, sessionID, endpoint, p256dh, auth string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// The same browser signed in again (or into another account) takes over its endpoint.
	err := DB.WithContext(ctx).Exec(`
		INSERT INTO push_subscriptions (id, user_id, session_id, endpoint, p256dh, auth)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (endpoint) DO UPDATE SET user_id = EXCLUDED.user_id, session_id = EXCLUDED.session_id,
			p256dh = EXCLUDED.p256dh, auth = EXCLUDED.auth, created_at = now()`,
		uuid.Must(uuid.NewV7()).String(), userID, sessionID, endpoint, p256dh, auth).Error
	if err != nil {
		return err
	}
	return DB.WithContext(ctx).Exec(`
		DELETE FROM push_subscriptions WHERE user_id = ? AND id NOT IN (
			SELECT id FROM push_subscriptions WHERE user_id = ? ORDER BY created_at DESC LIMIT ?)`,
		userID, userID, maxPushSubscriptions).Error
}

func deletePushSubscriptionRepo(ctx context.Context, userID, endpoint string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return DB.WithContext(ctx).Exec(`DELETE FROM push_subscriptions WHERE user_id = ? AND endpoint = ?`, userID, endpoint).Error
}

func livePushSubscriptions(ctx context.Context, userID string) ([]pushSubscriptionRow, error) {
	var rows []pushSubscriptionRow
	err := DB.WithContext(ctx).Raw(`
		SELECT ps.id, ps.endpoint, ps.p256dh, ps.auth FROM push_subscriptions ps
		JOIN sessions s ON s.id = ps.session_id AND s.revoked_at IS NULL AND s.expires_at > now()
		WHERE ps.user_id = ?`, userID).Scan(&rows).Error
	return rows, err
}

// pushMessage is what public/sw.js shows.
type pushMessage struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
	Tag   string `json:"tag"`
}

var pushHTTPClient = &http.Client{Timeout: 10 * time.Second}

// sendPush delivers one message; tests replace it.
var sendPush = func(ctx context.Context, sub pushSubscriptionRow, payload []byte, ttl int) (int, error) {
	pub, priv := vapidKeys()
	res, err := webpush.SendNotificationWithContext(ctx, payload, &webpush.Subscription{
		Endpoint: sub.Endpoint,
		Keys:     webpush.Keys{P256dh: sub.P256dh, Auth: sub.Auth},
	}, &webpush.Options{
		HTTPClient:      pushHTTPClient,
		Subscriber:      vapidSubject(),
		VAPIDPublicKey:  pub,
		VAPIDPrivateKey: priv,
		TTL:             ttl,
		Urgency:         webpush.UrgencyNormal,
	})
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	return res.StatusCode, nil
}

// pushNotification sends a new notification to the recipient's browsers (Web Push) and phone apps (mobile_push.go).
func pushNotification(ctx context.Context, r recipient, n Notification) {
	title, body := notificationText(r.lang(), n)
	tag := n.ID
	if n.Kind == KindTreeActivity {
		tag = "activity:" + n.TreeID // a newer burst of changes replaces the older one on screen
	}
	webPush(ctx, r.UserID, pushMessage{ID: n.ID, Title: title, Body: body, URL: notificationURL(n), Tag: tag})
	pushToDevices(ctx, r.UserID, mobileMessage{ID: n.ID, Title: title, Body: body, URL: notificationURL(n), Tag: tag, Thread: n.TreeID})
}

// webPush sends to the user's live browser subscriptions.
func webPush(ctx context.Context, userID string, msg pushMessage) {
	if !pushEnabled() {
		return
	}
	subs, err := livePushSubscriptions(ctx, userID)
	if err != nil {
		slog.Error("push subscriptions", "error", err)
		return
	}
	if len(subs) == 0 {
		return
	}
	payload, err := json.Marshal(msg)
	if err != nil {
		return
	}
	ttl := int((24 * time.Hour).Seconds())
	for _, sub := range subs {
		status, err := sendPush(ctx, sub, payload, ttl)
		host := ""
		if u, perr := url.Parse(sub.Endpoint); perr == nil {
			host = u.Hostname()
		}
		switch {
		case err != nil:
			slog.Warn("push failed", "host", host, "error", err)
		case status == http.StatusNotFound || status == http.StatusGone:
			// The browser dropped the subscription (unsubscribed, site data cleared): forget it.
			if err := DB.WithContext(ctx).Exec(`DELETE FROM push_subscriptions WHERE id = ?`, sub.ID).Error; err != nil {
				slog.Error("push subscription cleanup", "error", err)
			}
		case status >= 400:
			slog.Warn("push rejected", "host", host, "status", status)
		default:
			slog.Debug("push sent", "host", host, "status", status)
		}
	}
}
