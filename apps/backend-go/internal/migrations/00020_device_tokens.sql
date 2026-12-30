-- Phone app push: the device tokens the iOS (APNs) and Android (FCM) apps register. Like Web Push subscriptions, a
-- token belongs to the session that registered it and is used only while that session is live.

-- +goose Up
CREATE TABLE device_tokens (
  id text NOT NULL PRIMARY KEY,
  user_id text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  session_id text NOT NULL REFERENCES sessions (id) ON DELETE CASCADE,
  platform text NOT NULL CHECK (platform IN ('ios', 'android')),
  token text NOT NULL UNIQUE,
  -- APNs only: development builds get tokens from the sandbox service.
  sandbox boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_device_tokens_user_id ON device_tokens (user_id);
CREATE INDEX idx_device_tokens_session_id ON device_tokens (session_id);

-- +goose Down
DROP TABLE device_tokens;
