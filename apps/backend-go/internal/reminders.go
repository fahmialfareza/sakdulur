package app

import (
	"context"
	"log/slog"
	"time"
	_ "time/tzdata" // users' time zones, whatever the server image has installed
)

// Birthday and death-anniversary reminders: from 08:00 in each user's time zone, one notification per relative
// whose day it is, for people with an exact day-precision date. A check runs every 15 minutes; the dedupe key
// makes each reminder once per person and local day, also with several server instances.

const (
	reminderHour     = 8
	reminderInterval = 15 * time.Minute
)

// StartReminders runs the reminder checks until ctx ends.
func StartReminders(ctx context.Context) {
	go func() {
		done := map[string]string{} // time zone -> local date already handled by this instance
		ticker := time.NewTicker(reminderInterval)
		defer ticker.Stop()
		for {
			runReminders(ctx, time.Now(), done)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func runReminders(ctx context.Context, now time.Time, done map[string]string) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("reminders panic", "panic", r)
		}
	}()
	qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	var zones []string
	err := DB.WithContext(qctx).Raw(`SELECT DISTINCT timezone FROM notification_settings WHERE timezone IS NOT NULL`).Scan(&zones).Error
	cancel()
	if err != nil {
		slog.Error("reminders: time zones", "error", err)
		return
	}
	zones = append(zones, defaultTimezone)
	seen := map[string]bool{}
	for _, tz := range zones {
		if seen[tz] {
			continue
		}
		seen[tz] = true
		loc, err := time.LoadLocation(tz)
		if err != nil {
			continue
		}
		local := now.In(loc)
		date := local.Format(time.DateOnly)
		if local.Hour() < reminderHour || done[tz] == date {
			continue
		}
		if err := sendReminders(ctx, tz, local); err != nil {
			slog.Error("reminders failed", "timezone", tz, "error", err)
			continue
		}
		done[tz] = date
	}
}

type reminderRow struct {
	UserID     string
	Locale     *string
	TreeID     string
	TreeName   string
	PersonID   string
	PersonName string
	Status     string
	BirthDate  *time.Time
	DeathDate  *time.Time
}

// reminderDays are the month-days celebrated on this local date: 29 February is marked on the 28th in other years.
func reminderDays(local time.Time) []string {
	days := []string{local.Format("01-02")}
	if local.Month() == time.February && local.Day() == 28 && !isLeap(local.Year()) {
		days = append(days, "02-29")
	}
	return days
}

func isLeap(y int) bool { return y%4 == 0 && (y%100 != 0 || y%400 == 0) }

// sendReminders makes today's reminders for the users in time zone tz (local is the time there).
func sendReminders(ctx context.Context, tz string, local time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var rows []reminderRow
	err := DB.WithContext(ctx).Raw(`
		SELECT m.user_id, u.locale, m.tree_id, t.name AS tree_name, p.id AS person_id, p.name AS person_name,
			p.status, p.birth_date, p.death_date
		FROM tree_members m
		JOIN users u ON u.id = m.user_id AND u.deleted_at IS NULL
		JOIN trees t ON t.id = m.tree_id AND t.deleted_at IS NULL
		LEFT JOIN notification_settings s ON s.user_id = m.user_id
		JOIN people p ON p.tree_id = m.tree_id AND p.deleted_at IS NULL
		WHERE COALESCE(s.reminders, true)
			AND COALESCE(s.timezone, ?) = ?
			AND (m.person_id IS NULL OR m.person_id <> p.id)
			AND (
				(p.status <> 'deceased' AND p.death_date IS NULL AND p.birth_date IS NOT NULL
					AND p.birth_date_precision = 'day' AND COALESCE(p.birth_date_qualifier, 'exact') = 'exact'
					AND to_char(p.birth_date AT TIME ZONE 'UTC', 'MM-DD') IN ?)
				OR (p.status = 'deceased' AND p.death_date IS NOT NULL
					AND p.death_date_precision = 'day' AND COALESCE(p.death_date_qualifier, 'exact') = 'exact'
					AND to_char(p.death_date AT TIME ZONE 'UTC', 'MM-DD') IN ?)
			)
		LIMIT 5000`,
		defaultTimezone, tz, reminderDays(local), reminderDays(local)).Scan(&rows).Error
	if err != nil {
		return err
	}
	date := local.Format(time.DateOnly)
	for _, r := range rows {
		kind, when := KindBirthday, r.BirthDate
		if r.Status == "deceased" {
			kind, when = KindDeathAnniversary, r.DeathDate
		}
		if when == nil {
			continue
		}
		years := local.Year() - when.UTC().Year()
		if years < 0 || (kind == KindDeathAnniversary && years < 1) {
			continue
		}
		data := NotificationData{TreeName: r.TreeName, PersonID: r.PersonID, PersonName: r.PersonName, Years: years}
		id, created, err := createNotification(ctx, r.UserID, r.TreeID, "", kind, data, 1, string(kind)+":"+r.PersonID+":"+date)
		if err != nil {
			logNotifyError(string(kind), err)
			continue
		}
		if created {
			pushNotification(ctx, recipient{UserID: r.UserID, Locale: r.Locale}, Notification{ID: id, Kind: kind, TreeID: r.TreeID, Data: data, Count: 1})
		}
	}
	return nil
}
