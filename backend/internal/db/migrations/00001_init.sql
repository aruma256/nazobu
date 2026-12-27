-- +goose Up
CREATE TABLE users (
  id TEXT NOT NULL,
  display_name TEXT NOT NULL,
  avatar_url TEXT NULL,
  notifications_enabled INT NOT NULL DEFAULT 1,
  role TEXT NOT NULL DEFAULT 'member',
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  PRIMARY KEY (id),
  CONSTRAINT chk_users_role CHECK (role IN ('admin', 'member')),
  CONSTRAINT chk_users_notifications_enabled CHECK (notifications_enabled IN (0, 1))
);

CREATE TABLE user_identities (
  user_id TEXT NOT NULL,
  provider TEXT NOT NULL,
  subject TEXT NOT NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  PRIMARY KEY (provider, subject),
  CONSTRAINT fk_user_identities_user_id FOREIGN KEY (user_id) REFERENCES users(id),
  CONSTRAINT chk_user_identities_provider CHECK (provider = 'discord')
);
CREATE INDEX idx_user_identities_user_id ON user_identities (user_id);

CREATE TABLE sessions (
  id TEXT NOT NULL,
  user_id TEXT NOT NULL,
  token_hash TEXT NOT NULL,
  expires_at DATETIME NOT NULL,
  created_at DATETIME NOT NULL,
  PRIMARY KEY (id),
  CONSTRAINT uq_sessions_token_hash UNIQUE (token_hash),
  CONSTRAINT fk_sessions_user_id FOREIGN KEY (user_id) REFERENCES users(id)
);
CREATE INDEX idx_sessions_user_id ON sessions (user_id);

CREATE TABLE oauth_authorization_codes (
  id TEXT NOT NULL,
  code_hash TEXT NOT NULL,
  user_id TEXT NOT NULL,
  client_id TEXT NOT NULL,
  redirect_uri TEXT NOT NULL,
  scope TEXT NOT NULL,
  code_challenge TEXT NOT NULL,
  expires_at DATETIME NOT NULL,
  created_at DATETIME NOT NULL,
  PRIMARY KEY (id),
  CONSTRAINT uq_oauth_authorization_codes_code_hash UNIQUE (code_hash),
  CONSTRAINT fk_oauth_authorization_codes_user_id FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE oauth_tokens (
  id TEXT NOT NULL,
  user_id TEXT NOT NULL,
  client_id TEXT NOT NULL,
  scope TEXT NOT NULL,
  access_token_hash TEXT NOT NULL,
  access_token_expires_at DATETIME NOT NULL,
  refresh_token_hash TEXT NOT NULL,
  refresh_token_expires_at DATETIME NOT NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  PRIMARY KEY (id),
  CONSTRAINT uq_oauth_tokens_access_token_hash UNIQUE (access_token_hash),
  CONSTRAINT uq_oauth_tokens_refresh_token_hash UNIQUE (refresh_token_hash),
  CONSTRAINT fk_oauth_tokens_user_id FOREIGN KEY (user_id) REFERENCES users(id)
);
CREATE INDEX idx_oauth_tokens_user_id ON oauth_tokens (user_id);

CREATE TABLE events (
  id TEXT NOT NULL,
  title TEXT NOT NULL,
  url TEXT NOT NULL,
  catchphrase TEXT NOT NULL DEFAULT '',
  image_url TEXT NULL,
  doors_open_minutes_before INT NULL,
  entry_deadline_minutes_before INT NULL,
  expected_duration_minutes INT NOT NULL DEFAULT 120,
  discord_spoiler_channel_id TEXT NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  PRIMARY KEY (id),
  CONSTRAINT uq_events_url UNIQUE (url),
  CONSTRAINT uq_events_discord_spoiler_channel_id UNIQUE (discord_spoiler_channel_id)
);

CREATE TABLE tickets (
  id TEXT NOT NULL,
  event_id TEXT NOT NULL,
  start_at DATETIME NOT NULL,
  meeting_at DATETIME NULL,
  price_per_person INT NOT NULL,
  max_participants INT NOT NULL,
  unregistered_participants_count INT NOT NULL DEFAULT 0,
  purchased_by TEXT NOT NULL,
  meeting_place TEXT NOT NULL,
  memo TEXT NOT NULL DEFAULT '',
  day_before_notified_at DATETIME NULL,
  meeting_notified_at DATETIME NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  PRIMARY KEY (id),
  CONSTRAINT fk_tickets_event_id     FOREIGN KEY (event_id)     REFERENCES events(id),
  CONSTRAINT fk_tickets_purchased_by FOREIGN KEY (purchased_by) REFERENCES users(id)
);
CREATE INDEX idx_tickets_event_id ON tickets (event_id);
CREATE INDEX idx_tickets_start_at ON tickets (start_at);
CREATE INDEX idx_tickets_purchased_by_start_at ON tickets (purchased_by, start_at);

CREATE TABLE ticket_participants (
  ticket_id TEXT NOT NULL,
  user_id TEXT NOT NULL,
  settled_at DATETIME NULL,
  created_at DATETIME NOT NULL,
  PRIMARY KEY (ticket_id, user_id),
  CONSTRAINT fk_ticket_participants_ticket_id FOREIGN KEY (ticket_id) REFERENCES tickets(id),
  CONSTRAINT fk_ticket_participants_user_id   FOREIGN KEY (user_id)   REFERENCES users(id)
);
CREATE INDEX idx_ticket_participants_user_id ON ticket_participants (user_id);

CREATE TABLE recruitments (
  id TEXT NOT NULL,
  message TEXT NOT NULL,
  created_by_subject TEXT NOT NULL,
  created_at DATETIME NOT NULL,
  PRIMARY KEY (id)
);

CREATE TABLE recruitment_participants (
  recruitment_id TEXT NOT NULL,
  subject TEXT NOT NULL,
  created_at DATETIME NOT NULL,
  PRIMARY KEY (recruitment_id, subject),
  CONSTRAINT fk_recruitment_participants_recruitment_id FOREIGN KEY (recruitment_id) REFERENCES recruitments(id)
);
