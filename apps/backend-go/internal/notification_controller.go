package app

import (
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/newrelic/go-agent/v3/newrelic"
)

// GET /api/me/notifications?before=<id>&limit=<n>: newest first, with the unread count.
func listNotifications(c *gin.Context) {
	defer newrelic.FromContext(c.Request.Context()).StartSegment("handler/listNotifications").End()
	limit := 30
	if v, err := strconv.Atoi(c.Query("limit")); err == nil && v > 0 && v <= 100 {
		limit = v
	}
	user := currentUser(c)
	items, err := listNotificationsRepo(c, user.ID, c.Query("before"), limit+1)
	if err != nil {
		abortServerError(c, err)
		return
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		next = items[limit-1].ID
	}
	unread, err := unreadNotificationsRepo(c, user.ID)
	if err != nil {
		abortServerError(c, err)
		return
	}
	responseSuccess(c, gin.H{"items": items, "unread": unread, "next": next}, 200)
}

// POST /api/me/notifications/read {ids?: string[]}: marks those read, or all of them without ids.
func readNotifications(c *gin.Context) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || len(body.IDs) > 200 {
		responseError(c, "Invalid request body", 400)
		return
	}
	if err := markNotificationsReadRepo(c, currentUser(c).ID, body.IDs); err != nil {
		abortServerError(c, err)
		return
	}
	responseSuccess(c, true, 200)
}

// GET /api/me/notifications/settings: the categories, the reminder time zone, and the Web Push key.
func getNotificationSettings(c *gin.Context) {
	s, err := getNotificationSettingsRepo(c, currentUser(c).ID)
	if err != nil {
		abortServerError(c, err)
		return
	}
	pub := ""
	if pushEnabled() {
		pub, _ = vapidKeys()
	}
	responseSuccess(c, gin.H{"settings": s, "vapidPublicKey": pub}, 200)
}

// PATCH /api/me/notifications/settings {activity?, membership?, invites?, reminders?, timezone?}
func updateNotificationSettings(c *gin.Context) {
	var body struct {
		Activity   *bool   `json:"activity"`
		Membership *bool   `json:"membership"`
		Invites    *bool   `json:"invites"`
		Reminders  *bool   `json:"reminders"`
		Timezone   *string `json:"timezone"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		responseError(c, "Invalid request body", 400)
		return
	}
	updates := map[string]any{}
	for col, v := range map[string]*bool{"activity": body.Activity, "membership": body.Membership, "invites": body.Invites, "reminders": body.Reminders} {
		if v != nil {
			updates[col] = *v
		}
	}
	if body.Timezone != nil {
		tz := strings.TrimSpace(*body.Timezone)
		if !validTimezone(tz) {
			responseError(c, "Unknown time zone", 400)
			return
		}
		updates["timezone"] = tz
	}
	if len(updates) == 0 {
		responseError(c, "Invalid request body", 400)
		return
	}
	user := currentUser(c)
	if err := updateNotificationSettingsRepo(c, user.ID, updates); err != nil {
		abortServerError(c, err)
		return
	}
	s, err := getNotificationSettingsRepo(c, user.ID)
	if err != nil {
		abortServerError(c, err)
		return
	}
	responseSuccess(c, s, 200)
}

// validTimezone accepts IANA names ("Asia/Jakarta", "UTC"), not "Local" or file paths.
func validTimezone(tz string) bool {
	if tz == "" || len(tz) > 64 || tz == "Local" || strings.Contains(tz, "..") || strings.HasPrefix(tz, "/") {
		return false
	}
	_, err := time.LoadLocation(tz)
	return err == nil
}

type pushSubscriptionBody struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

// POST /api/me/push-subscriptions {endpoint, keys: {p256dh, auth}} (a browser's PushSubscription.toJSON()).
func addPushSubscription(c *gin.Context) {
	if !pushEnabled() {
		responseError(c, "Push notifications are not available", 503)
		return
	}
	var body pushSubscriptionBody
	if err := c.ShouldBindJSON(&body); err != nil || !validPushEndpoint(body.Endpoint) ||
		!validPushKey(body.Keys.P256dh, 65) || !validPushKey(body.Keys.Auth, 16) {
		responseError(c, "Invalid push subscription", 400)
		return
	}
	user := currentUser(c)
	if !limitByKey(c, "push-subscribe:"+user.ID, 30, time.Hour) {
		return
	}
	if err := savePushSubscriptionRepo(c, user.ID, currentSessionID(c), body.Endpoint, body.Keys.P256dh, body.Keys.Auth); err != nil {
		abortServerError(c, err)
		return
	}
	responseSuccess(c, true, 201)
}

// DELETE /api/me/push-subscriptions {endpoint}
func removePushSubscription(c *gin.Context) {
	var body struct {
		Endpoint string `json:"endpoint"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.Endpoint == "" || len(body.Endpoint) > 1024 {
		responseError(c, "Invalid request body", 400)
		return
	}
	if err := deletePushSubscriptionRepo(c, currentUser(c).ID, body.Endpoint); err != nil {
		abortServerError(c, err)
		return
	}
	responseSuccess(c, true, 200)
}

// POST /api/me/devices {platform: "ios"|"android", token, sandbox?}: the phone app's push token, for this session.
func addDeviceToken(c *gin.Context) {
	var body struct {
		Platform string `json:"platform"`
		Token    string `json:"token"`
		Sandbox  bool   `json:"sandbox"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || !validDeviceToken(body.Platform, body.Token) {
		responseError(c, "Invalid device token", 400)
		return
	}
	user := currentUser(c)
	if !limitByKey(c, "device-token:"+user.ID, 30, time.Hour) {
		return
	}
	sandbox := body.Platform == "ios" && body.Sandbox
	if err := saveDeviceTokenRepo(c, user.ID, currentSessionID(c), body.Platform, body.Token, sandbox); err != nil {
		abortServerError(c, err)
		return
	}
	responseSuccess(c, true, 201)
}

// DELETE /api/me/devices {token}
func removeDeviceToken(c *gin.Context) {
	var body struct {
		Token string `json:"token"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.Token == "" || len(body.Token) > 4096 {
		responseError(c, "Invalid request body", 400)
		return
	}
	if err := deleteDeviceTokenRepo(c, currentUser(c).ID, body.Token); err != nil {
		abortServerError(c, err)
		return
	}
	responseSuccess(c, true, 200)
}
