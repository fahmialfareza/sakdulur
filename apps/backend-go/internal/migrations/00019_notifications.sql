-- Notifications: an inbox per user (tree activity, membership, invites, birthday and death-anniversary reminders),
-- the categories each user wants, and the browsers subscribed to Web Push.

-- +goose Up
CREATE TABLE notifications (
  id text NOT NULL PRIMARY KEY,
  user_id text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  tree_id text REFERENCES trees (id) ON DELETE CASCADE,
  actor_id text REFERENCES users (id) ON DELETE SET NULL,
  kind text NOT NULL CHECK (kind IN ('tree_activity', 'member_joined', 'member_left', 'member_role_changed',
    'member_removed', 'invite_received', 'birthday', 'death_anniversary')),
  -- Names and details as they were when it happened (treeName, actorName, personName, role, years...).
  data jsonb NOT NULL DEFAULT '{}',
  -- Changes grouped into one tree_activity notification.
  count integer NOT NULL DEFAULT 1,
  -- Reminders are made once per person and day: "birthday:<personId>:<local date>".
  dedupe_key text,
  read_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_notifications_user_created ON notifications (user_id, created_at DESC, id DESC);
CREATE INDEX idx_notifications_user_unread ON notifications (user_id) WHERE read_at IS NULL;
CREATE UNIQUE INDEX idx_notifications_dedupe ON notifications (user_id, dedupe_key) WHERE dedupe_key IS NOT NULL;

-- No row = every category on, reminders at 08:00 Asia/Jakarta.
CREATE TABLE notification_settings (
  user_id text NOT NULL PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
  activity boolean NOT NULL DEFAULT true,
  membership boolean NOT NULL DEFAULT true,
  invites boolean NOT NULL DEFAULT true,
  reminders boolean NOT NULL DEFAULT true,
  timezone text,
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_notification_settings_timezone ON notification_settings (timezone);

-- A browser's Web Push subscription belongs to the session that made it: once that session is signed out or
-- expires, nothing more is pushed to it.
CREATE TABLE push_subscriptions (
  id text NOT NULL PRIMARY KEY,
  user_id text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  session_id text NOT NULL REFERENCES sessions (id) ON DELETE CASCADE,
  endpoint text NOT NULL UNIQUE,
  p256dh text NOT NULL,
  auth text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_push_subscriptions_user_id ON push_subscriptions (user_id);
CREATE INDEX idx_push_subscriptions_session_id ON push_subscriptions (session_id);

-- +goose Down
DROP TABLE push_subscriptions;
DROP TABLE notification_settings;
DROP TABLE notifications;
