package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Notifications (migration 00019)
//
// Handlers call the notify* functions after a change succeeded. They read what they need from the request and
// then work in the background, so a notification never slows down or fails the change itself. Each notification
// lands in the recipient's inbox (GET /api/me/notifications) and, when it is new, is pushed to their browsers
// (push.go). The person who made the change is never notified of it.

type NotificationKind string

const (
	KindTreeActivity      NotificationKind = "tree_activity"
	KindMemberJoined      NotificationKind = "member_joined"
	KindMemberLeft        NotificationKind = "member_left"
	KindMemberRoleChanged NotificationKind = "member_role_changed"
	KindMemberRemoved     NotificationKind = "member_removed"
	KindInviteReceived    NotificationKind = "invite_received"
	KindBirthday          NotificationKind = "birthday"
	KindDeathAnniversary  NotificationKind = "death_anniversary"
)

// notificationCategory is the notification_settings column that turns a kind on or off.
var notificationCategory = map[NotificationKind]string{
	KindTreeActivity:      "activity",
	KindMemberJoined:      "membership",
	KindMemberLeft:        "membership",
	KindMemberRoleChanged: "membership",
	KindMemberRemoved:     "membership",
	KindInviteReceived:    "invites",
	KindBirthday:          "reminders",
	KindDeathAnniversary:  "reminders",
}

// NotificationData keeps names as they were when it happened, so the inbox still reads well after a rename.
type NotificationData struct {
	TreeName   string `json:"treeName,omitempty"`
	ActorName  string `json:"actorName,omitempty"`
	MemberName string `json:"memberName,omitempty"`
	PersonID   string `json:"personId,omitempty"`
	PersonName string `json:"personName,omitempty"`
	Role       string `json:"role,omitempty"`
	Years      int    `json:"years,omitempty"`
}

type Notification struct {
	ID        string           `json:"id"`
	Kind      NotificationKind `json:"kind"`
	TreeID    string           `json:"treeId,omitempty"`
	Data      NotificationData `json:"data"`
	Count     int              `json:"count"`
	Read      bool             `json:"read"`
	CreatedAt time.Time        `json:"createdAt"`
	UpdatedAt time.Time        `json:"updatedAt"`
}

// recipient is a user to notify, with the language their push text is written in.
type recipient struct {
	UserID string
	Locale *string
}

func (r recipient) lang() string {
	if r.Locale != nil && validLocale(*r.Locale) {
		return *r.Locale
	}
	return "en"
}

// ---- background work ----

var notifyWG sync.WaitGroup

// notifyInBackground runs fn after the response, with its own deadline. Panics are logged, never fatal.
func notifyInBackground(name string, fn func(ctx context.Context)) {
	notifyWG.Add(1)
	go func() {
		defer notifyWG.Done()
		defer func() {
			if r := recover(); r != nil {
				slog.Error("notification panic", "notification", name, "panic", r)
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		fn(ctx)
	}()
}

// WaitNotifications waits (up to the context's deadline) for notifications still being sent; used on shutdown.
func WaitNotifications(ctx context.Context) {
	done := make(chan struct{})
	go func() { notifyWG.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// ---- store ----

// createNotification adds one notification. With a dedupe key it is made at most once (created=false when it
// already existed).
func createNotification(ctx context.Context, userID, treeID, actorID string, kind NotificationKind, data NotificationData, count int, dedupeKey string) (string, bool, error) {
	return insertNotification(DB.WithContext(ctx), userID, treeID, actorID, kind, data, count, dedupeKey)
}

func insertNotification(db *gorm.DB, userID, treeID, actorID string, kind NotificationKind, data NotificationData, count int, dedupeKey string) (string, bool, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return "", false, err
	}
	id := uuid.Must(uuid.NewV7()).String()
	var ids []string
	err = db.Raw(`
		INSERT INTO notifications (id, user_id, tree_id, actor_id, kind, data, count, dedupe_key)
		VALUES (?, ?, ?, ?, ?, ?::jsonb, ?, ?)
		ON CONFLICT (user_id, dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING
		RETURNING id`,
		id, userID, nullable(treeID), nullable(actorID), string(kind), string(raw), count, nullable(dedupeKey)).
		Scan(&ids).Error
	if err != nil || len(ids) == 0 {
		return "", false, err
	}
	return ids[0], true, nil
}

// activityGroupWindow: changes by the same person in the same tree join their unread notification for this long.
const activityGroupWindow = time.Hour

// addTreeActivity counts changes into the recipient's open tree_activity notification for this actor and tree,
// or starts a new one (created=true: only then is it pushed, so a busy editor sends one push, not dozens).
// Quick successive changes are handled at the same time; a transaction-scoped advisory lock per recipient, tree
// and actor makes them join one notification, also across API instances.
func addTreeActivity(ctx context.Context, userID, treeID, actorID string, data NotificationData, changes int) (id string, created bool, err error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return "", false, err
	}
	err = DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?, 0))`, "activity:"+userID+":"+treeID+":"+actorID).Error; err != nil {
			return err
		}
		var ids []string
		err := tx.Raw(`
			UPDATE notifications SET count = count + ?, data = ?::jsonb, updated_at = now()
			WHERE id = (
				SELECT id FROM notifications
				WHERE user_id = ? AND tree_id = ? AND actor_id = ? AND kind = ? AND read_at IS NULL AND updated_at > ?
				ORDER BY updated_at DESC LIMIT 1
			)
			RETURNING id`,
			changes, string(raw), userID, treeID, actorID, string(KindTreeActivity), time.Now().Add(-activityGroupWindow)).
			Scan(&ids).Error
		if err != nil {
			return err
		}
		if len(ids) > 0 {
			id = ids[0]
			return nil
		}
		id, created, err = insertNotification(tx, userID, treeID, actorID, KindTreeActivity, data, changes, "")
		return err
	})
	return id, created, err
}

type notificationRow struct {
	ID        string
	Kind      string
	TreeID    *string
	Data      string
	Count     int
	ReadAt    *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (r notificationRow) toModel() Notification {
	n := Notification{ID: r.ID, Kind: NotificationKind(r.Kind), Count: r.Count, Read: r.ReadAt != nil, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
	if r.TreeID != nil {
		n.TreeID = *r.TreeID
	}
	_ = json.Unmarshal([]byte(r.Data), &n.Data)
	return n
}

// listNotificationsRepo returns the newest notifications, older than the cursor (the last item's id) when given.
// Notifications of trees the user has since left are kept out.
func listNotificationsRepo(ctx context.Context, userID, before string, limit int) ([]Notification, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	q := DB.WithContext(ctx).Table("notifications n").
		Select("n.id, n.kind, n.tree_id, n.data::text AS data, n.count, n.read_at, n.created_at, n.updated_at").
		Where("n.user_id = ?", userID).
		Where(`n.tree_id IS NULL OR n.kind IN ? OR EXISTS (
			SELECT 1 FROM tree_members m JOIN trees t ON t.id = m.tree_id AND t.deleted_at IS NULL
			WHERE m.tree_id = n.tree_id AND m.user_id = n.user_id)`,
			[]string{string(KindMemberRemoved), string(KindInviteReceived)})
	if before != "" {
		q = q.Where("(n.created_at, n.id) < (SELECT created_at, id FROM notifications WHERE id = ? AND user_id = ?)", before, userID)
	}
	var rows []notificationRow
	if err := q.Order("n.created_at DESC, n.id DESC").Limit(limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]Notification, len(rows))
	for i, r := range rows {
		out[i] = r.toModel()
	}
	return out, nil
}

func unreadNotificationsRepo(ctx context.Context, userID string) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var n int64
	err := DB.WithContext(ctx).Table("notifications n").
		Where("n.user_id = ? AND n.read_at IS NULL", userID).
		Where(`n.tree_id IS NULL OR n.kind IN ? OR EXISTS (
			SELECT 1 FROM tree_members m JOIN trees t ON t.id = m.tree_id AND t.deleted_at IS NULL
			WHERE m.tree_id = n.tree_id AND m.user_id = n.user_id)`,
			[]string{string(KindMemberRemoved), string(KindInviteReceived)}).
		Count(&n).Error
	return n, err
}

// markNotificationsReadRepo marks the given notifications (all of them when ids is empty) as read.
func markNotificationsReadRepo(ctx context.Context, userID string, ids []string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	q := DB.WithContext(ctx).Table("notifications").Where("user_id = ? AND read_at IS NULL", userID)
	if len(ids) > 0 {
		q = q.Where("id IN ?", ids)
	}
	return q.Update("read_at", time.Now()).Error
}

// ---- settings ----

type NotificationSettings struct {
	Activity   bool   `json:"activity"`
	Membership bool   `json:"membership"`
	Invites    bool   `json:"invites"`
	Reminders  bool   `json:"reminders"`
	Timezone   string `json:"timezone"`
}

// defaultTimezone is used for reminders until the app reports the user's own.
const defaultTimezone = "Asia/Jakarta"

func getNotificationSettingsRepo(ctx context.Context, userID string) (NotificationSettings, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	s := NotificationSettings{Activity: true, Membership: true, Invites: true, Reminders: true, Timezone: defaultTimezone}
	var rows []struct {
		Activity, Membership, Invites, Reminders bool
		Timezone                                 *string
	}
	err := DB.WithContext(ctx).Raw(`SELECT activity, membership, invites, reminders, timezone FROM notification_settings WHERE user_id = ?`, userID).
		Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return s, err
	}
	r := rows[0]
	s.Activity, s.Membership, s.Invites, s.Reminders = r.Activity, r.Membership, r.Invites, r.Reminders
	if r.Timezone != nil {
		s.Timezone = *r.Timezone
	}
	return s, nil
}

// updateNotificationSettingsRepo writes only the given columns (keys of notificationCategory values, "timezone").
func updateNotificationSettingsRepo(ctx context.Context, userID string, updates map[string]any) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cols := []string{"user_id"}
	marks := []string{"?"}
	sets := []string{"updated_at = now()"}
	args := []any{userID}
	for _, col := range []string{"activity", "membership", "invites", "reminders", "timezone"} {
		v, ok := updates[col]
		if !ok {
			continue
		}
		cols = append(cols, col)
		marks = append(marks, "?")
		sets = append(sets, col+" = EXCLUDED."+col)
		args = append(args, v)
	}
	sql := fmt.Sprintf(`INSERT INTO notification_settings (%s) VALUES (%s) ON CONFLICT (user_id) DO UPDATE SET %s`,
		strings.Join(cols, ", "), strings.Join(marks, ", "), strings.Join(sets, ", "))
	return DB.WithContext(ctx).Exec(sql, args...).Error
}

// ---- recipients ----

// treeRecipients returns the tree's members, except the given users, who want this kind of notification.
func treeRecipients(ctx context.Context, treeID string, kind NotificationKind, roles []TreeRole, except ...string) ([]recipient, error) {
	col := notificationCategory[kind]
	q := DB.WithContext(ctx).Table("tree_members m").
		Select("m.user_id, u.locale").
		Joins("JOIN users u ON u.id = m.user_id AND u.deleted_at IS NULL").
		Joins("LEFT JOIN notification_settings s ON s.user_id = m.user_id").
		Where("m.tree_id = ?", treeID).
		Where("COALESCE(s." + col + ", true)")
	if len(except) > 0 {
		q = q.Where("m.user_id NOT IN ?", except)
	}
	if len(roles) > 0 {
		rs := make([]string, len(roles))
		for i, r := range roles {
			rs[i] = string(r)
		}
		q = q.Where("m.role IN ?", rs)
	}
	var out []recipient
	err := q.Scan(&out).Error
	return out, err
}

// userRecipient returns the user if they want this kind of notification (ok=false otherwise).
func userRecipient(ctx context.Context, userID string, kind NotificationKind) (recipient, bool, error) {
	col := notificationCategory[kind]
	var out []recipient
	err := DB.WithContext(ctx).Table("users u").
		Select("u.id AS user_id, u.locale").
		Joins("LEFT JOIN notification_settings s ON s.user_id = u.id").
		Where("u.id = ? AND u.deleted_at IS NULL", userID).
		Where("COALESCE(s." + col + ", true)").
		Scan(&out).Error
	if err != nil || len(out) == 0 {
		return recipient{}, false, err
	}
	return out[0], true, nil
}

// ---- events (called by handlers after a change succeeded) ----

// notifyTreeActivity tells the tree's other members that the current user changed it (changes = how many
// people, relationships or families).
func notifyTreeActivity(c *gin.Context, changes int) {
	if changes <= 0 {
		return
	}
	access, actor := currentAccess(c), currentUser(c)
	treeID, actorID, actorName := access.TreeID, actor.ID, actor.Name
	notifyInBackground("tree_activity", func(ctx context.Context) {
		recipients, err := treeRecipients(ctx, treeID, KindTreeActivity, nil, actorID)
		if err != nil || len(recipients) == 0 {
			logNotifyError("tree_activity", err)
			return
		}
		tree, err := getTreeRepo(ctx, treeID)
		if err != nil {
			logNotifyError("tree_activity", err)
			return
		}
		data := NotificationData{TreeName: tree.Name, ActorName: actorName}
		for _, r := range recipients {
			id, created, err := addTreeActivity(ctx, r.UserID, treeID, actorID, data, changes)
			if err != nil {
				logNotifyError("tree_activity", err)
				continue
			}
			if created {
				pushNotification(ctx, r, Notification{ID: id, Kind: KindTreeActivity, TreeID: treeID, Data: data, Count: changes})
			}
		}
	})
}

// notifyMemberJoined tells the tree's owners that a user joined (by email invite or invite link).
func notifyMemberJoined(treeID, treeName string, member *User, role TreeRole) {
	memberID, memberName := member.ID, member.Name
	notifyInBackground("member_joined", func(ctx context.Context) {
		recipients, err := treeRecipients(ctx, treeID, KindMemberJoined, []TreeRole{TreeRoleOwner}, memberID)
		if err != nil {
			logNotifyError("member_joined", err)
			return
		}
		data := NotificationData{TreeName: treeName, MemberName: memberName, Role: string(role)}
		deliver(ctx, recipients, treeID, memberID, KindMemberJoined, data)
	})
}

// notifyMemberRoleChanged tells a member that an owner changed their role.
func notifyMemberRoleChanged(c *gin.Context, userID string, role TreeRole) {
	treeID, actor := currentAccess(c).TreeID, currentUser(c)
	if userID == actor.ID {
		return
	}
	actorID, actorName := actor.ID, actor.Name
	notifyInBackground("member_role_changed", func(ctx context.Context) {
		tree, err := getTreeRepo(ctx, treeID)
		if err != nil {
			logNotifyError("member_role_changed", err)
			return
		}
		notifyUser(ctx, userID, treeID, actorID, KindMemberRoleChanged, NotificationData{TreeName: tree.Name, ActorName: actorName, Role: string(role)})
	})
}

// notifyMemberRemoved tells a removed member (removed by an owner), or the owners that a member left.
// treeName is read before the removal by the caller.
func notifyMemberRemoved(c *gin.Context, userID, treeName string) {
	treeID, actor := currentAccess(c).TreeID, currentUser(c)
	actorID, actorName := actor.ID, actor.Name
	if userID == actorID {
		notifyInBackground("member_left", func(ctx context.Context) {
			recipients, err := treeRecipients(ctx, treeID, KindMemberLeft, []TreeRole{TreeRoleOwner}, actorID)
			if err != nil {
				logNotifyError("member_left", err)
				return
			}
			deliver(ctx, recipients, treeID, actorID, KindMemberLeft, NotificationData{TreeName: treeName, MemberName: actorName})
		})
		return
	}
	notifyInBackground("member_removed", func(ctx context.Context) {
		notifyUser(ctx, userID, treeID, actorID, KindMemberRemoved, NotificationData{TreeName: treeName, ActorName: actorName})
	})
}

// notifyInviteReceived tells someone invited by email who already has a verified account with that address.
func notifyInviteReceived(c *gin.Context, email, treeName string, role TreeRole) {
	treeID, actor := currentAccess(c).TreeID, currentUser(c)
	actorID, actorName := actor.ID, actor.Name
	notifyInBackground("invite_received", func(ctx context.Context) {
		row, err := findUserByEmail(ctx, email)
		if err != nil || row.EmailVerifiedAt == nil || row.ID == actorID {
			return // no account with this address (or not proven yet): the email is enough
		}
		notifyUser(ctx, row.ID, treeID, actorID, KindInviteReceived, NotificationData{TreeName: treeName, ActorName: actorName, Role: string(role)})
	})
}

func notifyUser(ctx context.Context, userID, treeID, actorID string, kind NotificationKind, data NotificationData) {
	r, ok, err := userRecipient(ctx, userID, kind)
	if err != nil || !ok {
		logNotifyError(string(kind), err)
		return
	}
	deliver(ctx, []recipient{r}, treeID, actorID, kind, data)
}

func deliver(ctx context.Context, recipients []recipient, treeID, actorID string, kind NotificationKind, data NotificationData) {
	for _, r := range recipients {
		id, created, err := createNotification(ctx, r.UserID, treeID, actorID, kind, data, 1, "")
		if err != nil {
			logNotifyError(string(kind), err)
			continue
		}
		if created {
			pushNotification(ctx, r, Notification{ID: id, Kind: kind, TreeID: treeID, Data: data, Count: 1})
		}
	}
}

func logNotifyError(kind string, err error) {
	if err != nil {
		slog.Error("notification failed", "kind", kind, "error", err)
	}
}

// ---- text and links (push messages; the apps write the inbox text themselves from kind and data) ----

// notificationURL is the app page a notification opens.
func notificationURL(n Notification) string {
	switch n.Kind {
	case KindTreeActivity, KindMemberRoleChanged:
		return "/app/t/" + n.TreeID
	case KindMemberJoined, KindMemberLeft:
		return "/app/t/" + n.TreeID + "/members"
	case KindBirthday, KindDeathAnniversary:
		return "/app/t/" + n.TreeID + "?person=" + n.Data.PersonID
	default:
		return "/app/notifications"
	}
}

var roleNames = map[string]map[string]string{
	"en": {"owner": "owner", "editor": "editor", "viewer": "viewer"},
	"id": {"owner": "pemilik", "editor": "editor", "viewer": "pembaca"},
	"es": {"owner": "propietario", "editor": "editor", "viewer": "lector"},
}

// notificationText is the push message's title and body in the recipient's language.
func notificationText(lang string, n Notification) (title, body string) {
	d := n.Data
	role := roleNames[lang][d.Role]
	title = d.TreeName
	switch n.Kind {
	case KindTreeActivity:
		body = pick(lang, n.Count == 1,
			[3]string{"%[1]s made a change in %[2]s", "%[1]s membuat perubahan di %[2]s", "%[1]s hizo un cambio en %[2]s"},
			[3]string{"%[1]s made %[3]d changes in %[2]s", "%[1]s membuat %[3]d perubahan di %[2]s", "%[1]s hizo %[3]d cambios en %[2]s"})
		body = fmt.Sprintf(body, d.ActorName, d.TreeName, n.Count)
	case KindMemberJoined:
		body = fmt.Sprintf(tr(lang, "%[1]s joined %[2]s as %[3]s", "%[1]s bergabung dengan %[2]s sebagai %[3]s", "%[1]s se unió a %[2]s como %[3]s"), d.MemberName, d.TreeName, role)
	case KindMemberLeft:
		body = fmt.Sprintf(tr(lang, "%[1]s left %[2]s", "%[1]s keluar dari %[2]s", "%[1]s salió de %[2]s"), d.MemberName, d.TreeName)
	case KindMemberRoleChanged:
		body = fmt.Sprintf(tr(lang, "%[1]s made you %[3]s of %[2]s", "%[1]s menjadikan Anda %[3]s di %[2]s", "%[1]s te hizo %[3]s de %[2]s"), d.ActorName, d.TreeName, role)
	case KindMemberRemoved:
		body = fmt.Sprintf(tr(lang, "%[1]s removed you from %[2]s", "%[1]s mengeluarkan Anda dari %[2]s", "%[1]s te quitó de %[2]s"), d.ActorName, d.TreeName)
	case KindInviteReceived:
		body = fmt.Sprintf(tr(lang, "%[1]s invited you to %[2]s. Open the invitation email to join.",
			"%[1]s mengundang Anda ke %[2]s. Buka email undangan untuk bergabung.",
			"%[1]s te invitó a %[2]s. Abre el correo de invitación para unirte."), d.ActorName, d.TreeName)
	case KindBirthday:
		if d.Years > 0 {
			body = fmt.Sprintf(tr(lang, "%[1]s turns %[2]d today", "%[1]s berulang tahun ke-%[2]d hari ini", "%[1]s cumple %[2]d años hoy"), d.PersonName, d.Years)
		} else {
			body = fmt.Sprintf(tr(lang, "It's %[1]s's birthday today", "Hari ini %[1]s berulang tahun", "Hoy es el cumpleaños de %[1]s"), d.PersonName)
		}
	case KindDeathAnniversary:
		body = pick(lang, d.Years == 1,
			[3]string{"%[1]s passed away 1 year ago today", "Hari ini genap 1 tahun %[1]s berpulang", "Hoy se cumple 1 año del fallecimiento de %[1]s"},
			[3]string{"%[1]s passed away %[2]d years ago today", "Hari ini genap %[2]d tahun %[1]s berpulang", "Hoy se cumplen %[2]d años del fallecimiento de %[1]s"})
		body = fmt.Sprintf(body, d.PersonName, d.Years)
	}
	if title == "" {
		title = "Sakdulur"
	}
	return title, body
}

func tr(lang, en, id, es string) string {
	switch lang {
	case "id":
		return id
	case "es":
		return es
	}
	return en
}

func pick(lang string, one bool, singular, plural [3]string) string {
	s := plural
	if one {
		s = singular
	}
	return tr(lang, s[0], s[1], s[2])
}
