package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// inbox returns the user's notifications (newest first) and unread count, after background work finished.
func inbox(t *testing.T, user string) ([]map[string]any, int) {
	t.Helper()
	notifyWG.Wait()
	res := call(t, user, "GET", "/api/me/notifications", nil)
	if res.Status != 200 {
		t.Fatalf("inbox of %s: %d %v", user, res.Status, res.Body)
	}
	d := res.data().(map[string]any)
	items := []map[string]any{}
	for _, it := range d["items"].([]any) {
		items = append(items, it.(map[string]any))
	}
	return items, int(d["unread"].(float64))
}

func kinds(items []map[string]any) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it["kind"].(string))
	}
	return out
}

func TestTreeActivityNotifications(t *testing.T) {
	resetDB(t)
	if res := call(t, bob, "POST", "/api/trees/"+treeA+"/people", personForm); res.Status != 200 {
		t.Fatalf("create person: %d %v", res.Status, res.Body)
	}
	for _, u := range []string{alice, dave} {
		items, unread := inbox(t, u)
		if len(items) != 1 || items[0]["kind"] != "tree_activity" || unread != 1 {
			t.Fatalf("%s: got %v (unread %d), want one tree_activity", u, kinds(items), unread)
		}
		d := items[0]["data"].(map[string]any)
		if d["actorName"] != bob || d["treeName"] != "A" || items[0]["treeId"] != treeA {
			t.Errorf("%s: data = %v", u, items[0])
		}
	}
	for _, u := range []string{bob, carol, erin} { // the actor, and people outside the tree
		if items, _ := inbox(t, u); len(items) != 0 {
			t.Errorf("%s should not be notified: %v", u, kinds(items))
		}
	}

	// More changes by the same person join the unread notification.
	call(t, bob, "PUT", "/api/trees/"+treeA+"/people/"+pA1, personForm)
	items, _ := inbox(t, alice)
	if len(items) != 1 || items[0]["count"].(float64) != 2 {
		t.Fatalf("grouping: got %v", items)
	}

	// Once read, the next change starts a new one.
	if res := call(t, alice, "POST", "/api/me/notifications/read", map[string]any{}); res.Status != 200 {
		t.Fatalf("read all: %d", res.Status)
	}
	call(t, bob, "PUT", "/api/trees/"+treeA+"/people/"+pA1, personForm)
	items, unread := inbox(t, alice)
	if len(items) != 2 || unread != 1 || items[0]["read"] != false || items[1]["read"] != true {
		t.Fatalf("after read: %v (unread %d)", items, unread)
	}

	// A category turned off is not made.
	if res := call(t, dave, "PATCH", "/api/me/notifications/settings", map[string]any{"activity": false}); res.Status != 200 {
		t.Fatalf("settings: %d %v", res.Status, res.Body)
	}
	call(t, alice, "POST", "/api/trees/"+treeA+"/people", personForm)
	if items, _ := inbox(t, dave); len(items) != 1 {
		t.Errorf("dave turned activity off but got %v", kinds(items))
	}
	if items, _ := inbox(t, bob); len(items) != 1 || items[0]["data"].(map[string]any)["actorName"] != alice {
		t.Errorf("bob: %v", items)
	}
}

func TestMembershipNotifications(t *testing.T) {
	resetDB(t)
	call(t, alice, "PATCH", "/api/trees/"+treeA+"/members/"+dave, map[string]any{"role": "editor"})
	items, _ := inbox(t, dave)
	if len(items) != 1 || items[0]["kind"] != "member_role_changed" || items[0]["data"].(map[string]any)["role"] != "editor" {
		t.Fatalf("role change: %v", items)
	}

	// Leaving tells the owners; the one who left no longer sees that tree's notifications.
	call(t, bob, "POST", "/api/trees/"+treeA+"/people", personForm) // dave gets activity
	if res := call(t, dave, "DELETE", "/api/trees/"+treeA+"/members/"+dave, nil); res.Status != 200 {
		t.Fatalf("leave: %d", res.Status)
	}
	items, _ = inbox(t, alice)
	if len(items) != 2 || items[0]["kind"] != "member_left" {
		t.Fatalf("owner after leave: %v", kinds(items))
	}
	if items, unread := inbox(t, dave); len(items) != 0 || unread != 0 {
		t.Errorf("dave left tree A but still sees %v", kinds(items))
	}

	// Removed by an owner: the removed member is told, even though they left the tree.
	call(t, carol, "DELETE", "/api/trees/"+treeB+"/members/"+erin, nil)
	items, _ = inbox(t, erin)
	if len(items) != 1 || items[0]["kind"] != "member_removed" || items[0]["data"].(map[string]any)["treeName"] != "B" {
		t.Fatalf("removed: %v", items)
	}
}

func TestInviteNotifications(t *testing.T) {
	resetDB(t)
	DB.Exec("UPDATE users SET email = 'erin@example.com', email_verified_at = now() WHERE id = ?", erin)
	DB.Exec("UPDATE users SET email = 'carol@example.com' WHERE id = ?", carol) // not verified
	res := call(t, alice, "POST", "/api/trees/"+treeA+"/invites", map[string]any{"email": "erin@example.com", "role": "viewer"})
	if res.Status != 201 {
		t.Fatalf("invite: %d %v", res.Status, res.Body)
	}
	call(t, alice, "POST", "/api/trees/"+treeA+"/invites", map[string]any{"email": "carol@example.com", "role": "viewer"})
	if items, _ := inbox(t, erin); len(items) != 1 || items[0]["kind"] != "invite_received" {
		t.Fatalf("invitee: %v", kinds(items))
	}
	if items, _ := inbox(t, carol); len(items) != 0 {
		t.Errorf("unverified address got %v", kinds(items))
	}

	token := res.data().(map[string]any)["token"].(string)
	if res := call(t, erin, "POST", "/api/invites/accept", map[string]any{"token": token}); res.Status != 200 {
		t.Fatalf("accept: %d %v", res.Status, res.Body)
	}
	items, _ := inbox(t, alice)
	if len(items) != 1 || items[0]["kind"] != "member_joined" || items[0]["data"].(map[string]any)["memberName"] != erin {
		t.Fatalf("owner after join: %v", items)
	}
	if items, _ := inbox(t, bob); len(items) != 0 { // only owners hear about new members
		t.Errorf("editor got %v", kinds(items))
	}
}

func TestNotificationSettingsValidation(t *testing.T) {
	resetDB(t)
	res := call(t, alice, "GET", "/api/me/notifications/settings", nil)
	s := res.data().(map[string]any)["settings"].(map[string]any)
	if s["activity"] != true || s["reminders"] != true || s["timezone"] != defaultTimezone {
		t.Fatalf("defaults: %v", s)
	}
	expectStatus(t, alice, 400, []routeCase{
		{"PATCH", "/api/me/notifications/settings", map[string]any{}},
		{"PATCH", "/api/me/notifications/settings", map[string]any{"timezone": "Mars/Olympus"}},
		{"PATCH", "/api/me/notifications/settings", map[string]any{"timezone": "Local"}},
		{"PATCH", "/api/me/notifications/settings", map[string]any{"timezone": "../../etc/passwd"}},
	})
	res = call(t, alice, "PATCH", "/api/me/notifications/settings", map[string]any{"timezone": "Europe/Madrid", "invites": false})
	s = res.data().(map[string]any)
	if res.Status != 200 || s["timezone"] != "Europe/Madrid" || s["invites"] != false || s["membership"] != true {
		t.Fatalf("update: %d %v", res.Status, s)
	}
	expectStatus(t, "", 401, []routeCase{
		{"GET", "/api/me/notifications", nil},
		{"GET", "/api/me/notifications/settings", nil},
		{"POST", "/api/me/push-subscriptions", map[string]any{}},
	})
}

// A real-looking subscription: an uncompressed P-256 point and a 16-byte secret.
var testPushKeys = map[string]any{
	"p256dh": "BNcRdreALRFXTkOOUHK1EtK2wtaz5Ry4YfYCA_0QTpQtUbVlUls0VJXg7A8u-Ts1XbjhazAkj7I99e8QcYP7DkM",
	"auth":   "tBHItJI5svbpez7KI4CCXg",
}

type sentPush struct {
	endpoint string
	msg      pushMessage
}

// stubPush turns Web Push on with a throwaway key pair and records what would be sent.
func stubPush(t *testing.T, status int) (*[]sentPush, *sync.Mutex) {
	t.Helper()
	t.Setenv("VAPID_PUBLIC_KEY", "test-public")
	t.Setenv("VAPID_PRIVATE_KEY", "test-private")
	var mu sync.Mutex
	sent := []sentPush{}
	orig := sendPush
	sendPush = func(_ context.Context, sub pushSubscriptionRow, payload []byte, _ int) (int, error) {
		var m pushMessage
		_ = json.Unmarshal(payload, &m)
		mu.Lock()
		sent = append(sent, sentPush{sub.Endpoint, m})
		mu.Unlock()
		return status, nil
	}
	t.Cleanup(func() { notifyWG.Wait(); sendPush = orig })
	return &sent, &mu
}

func TestPushSubscriptions(t *testing.T) {
	resetDB(t)
	os.Unsetenv("VAPID_PUBLIC_KEY")
	expectStatus(t, alice, 503, []routeCase{{"POST", "/api/me/push-subscriptions", map[string]any{"endpoint": "https://fcm.googleapis.com/fcm/send/x", "keys": testPushKeys}}})

	sent, mu := stubPush(t, http.StatusCreated)
	sub := func(endpoint string) map[string]any {
		return map[string]any{"endpoint": endpoint, "keys": testPushKeys}
	}
	expectStatus(t, alice, 400, []routeCase{
		{"POST", "/api/me/push-subscriptions", sub("https://evil.example.com/push")},
		{"POST", "/api/me/push-subscriptions", sub("http://fcm.googleapis.com/fcm/send/x")},
		{"POST", "/api/me/push-subscriptions", sub("https://fcm.googleapis.com.evil.example/x")},
		{"POST", "/api/me/push-subscriptions", sub("https://fcm.googleapis.com:8443/x")},
		{"POST", "/api/me/push-subscriptions", map[string]any{"endpoint": "https://fcm.googleapis.com/fcm/send/x", "keys": map[string]any{"p256dh": "short", "auth": "x"}}},
	})

	aliceToken := tokenFor(t, alice)
	const endpoint = "https://fcm.googleapis.com/fcm/send/alice-1"
	if res := callWith(t, aliceToken, "POST", "/api/me/push-subscriptions", sub(endpoint)); res.Status != 201 {
		t.Fatalf("subscribe: %d %v", res.Status, res.Body)
	}
	if res := call(t, alice, "GET", "/api/me/notifications/settings", nil); res.data().(map[string]any)["vapidPublicKey"] != "test-public" {
		t.Errorf("settings should carry the public key: %v", res.Body)
	}

	call(t, bob, "POST", "/api/trees/"+treeA+"/people", personForm)
	call(t, bob, "POST", "/api/trees/"+treeA+"/people", personForm) // grouped: no second push
	notifyWG.Wait()
	mu.Lock()
	if len(*sent) != 1 || (*sent)[0].endpoint != endpoint || (*sent)[0].msg.URL != "/app/t/"+treeA || (*sent)[0].msg.Body != "u-bob made a change in A" {
		t.Fatalf("pushes: %+v", *sent)
	}
	*sent = (*sent)[:0]
	mu.Unlock()

	// Signed out: the subscription of that session gets nothing.
	if res := callWith(t, aliceToken, "POST", "/api/auth/logout", map[string]any{}); res.Status != 200 {
		t.Fatalf("logout: %d %v", res.Status, res.Body)
	}
	call(t, alice, "POST", "/api/me/notifications/read", map[string]any{})
	call(t, bob, "POST", "/api/trees/"+treeA+"/people", personForm)
	notifyWG.Wait()
	mu.Lock()
	if len(*sent) != 0 {
		t.Errorf("pushed to a signed-out session: %+v", *sent)
	}
	mu.Unlock()

	// Unsubscribe removes only the caller's own subscription.
	carolToken := tokenFor(t, carol)
	callWith(t, carolToken, "POST", "/api/me/push-subscriptions", sub("https://updates.push.services.mozilla.com/wpush/v2/carol"))
	call(t, erin, "DELETE", "/api/me/push-subscriptions", map[string]any{"endpoint": "https://updates.push.services.mozilla.com/wpush/v2/carol"})
	var n int64
	DB.Table("push_subscriptions").Where("user_id = ?", carol).Count(&n)
	if n != 1 {
		t.Errorf("erin removed carol's subscription")
	}
	callWith(t, carolToken, "DELETE", "/api/me/push-subscriptions", map[string]any{"endpoint": "https://updates.push.services.mozilla.com/wpush/v2/carol"})
	DB.Table("push_subscriptions").Where("user_id = ?", carol).Count(&n)
	if n != 0 {
		t.Errorf("unsubscribe kept the subscription")
	}
}

func TestPushGoneSubscriptionIsDropped(t *testing.T) {
	resetDB(t)
	stubPush(t, http.StatusGone)
	call(t, alice, "POST", "/api/me/push-subscriptions", map[string]any{"endpoint": "https://web.push.apple.com/QAbc", "keys": testPushKeys})
	call(t, bob, "POST", "/api/trees/"+treeA+"/people", personForm)
	notifyWG.Wait()
	var n int64
	DB.Table("push_subscriptions").Count(&n)
	if n != 0 {
		t.Errorf("a 410 subscription should be deleted, %d left", n)
	}
}

func TestReminders(t *testing.T) {
	resetDB(t)
	loc, _ := time.LoadLocation(defaultTimezone)
	now := time.Date(2026, 12, 30, 9, 0, 0, 0, loc)
	DB.Exec(`UPDATE people SET birth_date = '1990-12-30T00:00:00Z', birth_date_precision = 'day' WHERE id = ?`, pA1)
	DB.Exec(`UPDATE people SET birth_date = '1990-12-30T00:00:00Z', birth_date_precision = 'year' WHERE id = ?`, pA2) // day unknown
	DB.Exec(`UPDATE people SET status = 'deceased', death_date = '2016-12-30T00:00:00Z', death_date_precision = 'day' WHERE id = ?`, pB1)
	DB.Exec(`UPDATE tree_members SET person_id = ? WHERE tree_id = ? AND user_id = ?`, pA1, treeA, bob) // bob is pA1
	call(t, dave, "PATCH", "/api/me/notifications/settings", map[string]any{"reminders": false})
	call(t, carol, "PATCH", "/api/me/notifications/settings", map[string]any{"timezone": "America/Los_Angeles"}) // still 29 Dec there

	runReminders(context.Background(), now, map[string]string{})
	runReminders(context.Background(), now, map[string]string{}) // another instance: nothing twice

	items, _ := inbox(t, alice)
	if len(items) != 1 || items[0]["kind"] != "birthday" {
		t.Fatalf("alice: %v", items)
	}
	d := items[0]["data"].(map[string]any)
	if d["personId"] != pA1 || d["years"].(float64) != 36 {
		t.Errorf("birthday data: %v", d)
	}
	for _, u := range []string{bob, dave, carol} { // it's bob's own birthday; dave turned reminders off; carol's day hasn't come
		if items, _ := inbox(t, u); len(items) != 0 {
			t.Errorf("%s: %v", u, kinds(items))
		}
	}
	items, _ = inbox(t, erin)
	if len(items) != 1 || items[0]["kind"] != "death_anniversary" || items[0]["data"].(map[string]any)["years"].(float64) != 10 {
		t.Fatalf("erin: %v", items)
	}

	// Before 08:00 nothing is sent yet.
	resetDB(t)
	DB.Exec(`UPDATE people SET birth_date = '1990-12-30T00:00:00Z', birth_date_precision = 'day' WHERE id = ?`, pA1)
	runReminders(context.Background(), time.Date(2026, 12, 30, 7, 0, 0, 0, loc), map[string]string{})
	if items, _ := inbox(t, alice); len(items) != 0 {
		t.Errorf("before 08:00: %v", kinds(items))
	}
}

func TestReminderDays(t *testing.T) {
	if got := reminderDays(time.Date(2027, 2, 28, 9, 0, 0, 0, time.UTC)); len(got) != 2 || got[1] != "02-29" {
		t.Errorf("28 Feb 2027: %v", got)
	}
	if got := reminderDays(time.Date(2028, 2, 28, 9, 0, 0, 0, time.UTC)); len(got) != 1 {
		t.Errorf("28 Feb 2028 (leap year): %v", got)
	}
}

func TestNotificationText(t *testing.T) {
	n := Notification{Kind: KindTreeActivity, TreeID: "t", Count: 3, Data: NotificationData{TreeName: "Keluarga", ActorName: "Budi"}}
	if _, body := notificationText("id", n); body != "Budi membuat 3 perubahan di Keluarga" {
		t.Errorf("id: %q", body)
	}
	n = Notification{Kind: KindMemberRoleChanged, Data: NotificationData{TreeName: "Familia", ActorName: "Ana", Role: "viewer"}}
	if _, body := notificationText("es", n); body != "Ana te hizo lector de Familia" {
		t.Errorf("es: %q", body)
	}
	n = Notification{Kind: KindDeathAnniversary, Data: NotificationData{PersonName: "Kakek", Years: 1}}
	if title, body := notificationText("en", n); title != "Sakdulur" || body != "Kakek passed away 1 year ago today" {
		t.Errorf("en: %q %q", title, body)
	}
}

// The real sender: encrypts the payload and signs a VAPID header the push service can check.
func TestSendPushRequest(t *testing.T) {
	var buf strings.Builder
	if err := GenerateVAPIDKeys(&buf); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		k, v, _ := strings.Cut(line, "=")
		t.Setenv(k, v)
	}
	t.Setenv("VAPID_SUBJECT", "mailto:push@example.com")
	var got *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()
	status, err := sendPush(context.Background(), pushSubscriptionRow{Endpoint: srv.URL + "/push/1", P256dh: testPushKeys["p256dh"].(string), Auth: testPushKeys["auth"].(string)}, []byte(`{"title":"x"}`), 60)
	if err != nil || status != http.StatusCreated {
		t.Fatalf("send: %d %v", status, err)
	}
	if got.Header.Get("Content-Encoding") != "aes128gcm" || got.Header.Get("TTL") != "60" || !strings.HasPrefix(got.Header.Get("Authorization"), "vapid t=") {
		t.Errorf("headers: %v", got.Header)
	}
}

// Changes made at the same moment still join one notification (the advisory lock in addTreeActivity).
func TestTreeActivityGroupingIsConcurrencySafe(t *testing.T) {
	resetDB(t)
	var wg sync.WaitGroup
	created := make(chan bool, 20)
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, c, err := addTreeActivity(context.Background(), alice, treeA, bob, NotificationData{TreeName: "A", ActorName: bob}, 1)
			if err != nil {
				t.Error(err)
			}
			created <- c
		}()
	}
	wg.Wait()
	close(created)
	n := 0
	for c := range created {
		if c {
			n++
		}
	}
	var rows []struct{ Count int }
	DB.Raw("SELECT count FROM notifications WHERE user_id = ?", alice).Scan(&rows)
	if n != 1 || len(rows) != 1 || rows[0].Count != 20 {
		t.Fatalf("created %d, rows %+v; want one notification counting 20", n, rows)
	}
}
