-- Calendar additions on top of 011_events.sql: reminder log, subscription feeds,
-- external calendars and the holiday cache. All times are UTC.

CREATE TABLE IF NOT EXISTS event_reminder_log (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  event_id BIGINT NOT NULL,
  user_id BIGINT NOT NULL,
  minutes_before INT NOT NULL,
  occurrence_start DATETIME NOT NULL,
  sent_at DATETIME NOT NULL,
  UNIQUE KEY uniq_event_reminder_log (event_id, user_id, minutes_before, occurrence_start),
  INDEX idx_event_reminder_log_sent (sent_at),
  FOREIGN KEY (event_id) REFERENCES events(id) ON DELETE CASCADE,
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS calendar_feeds (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  user_id BIGINT NOT NULL,
  name VARCHAR(120) NOT NULL,
  token_hash CHAR(64) NOT NULL,
  filter JSON NOT NULL,
  last_used_at DATETIME NULL,
  created_at DATETIME NOT NULL,
  UNIQUE KEY uniq_calendar_feeds_token (token_hash),
  INDEX idx_calendar_feeds_user (family_id, user_id),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS external_calendars (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  user_id BIGINT NOT NULL,
  name VARCHAR(120) NOT NULL,
  url VARCHAR(2000) NOT NULL,
  color VARCHAR(20) NULL,
  visibility ENUM('family','private') NOT NULL DEFAULT 'family',
  etag VARCHAR(255) NULL,
  last_sync_at DATETIME NULL,
  last_error VARCHAR(500) NULL,
  created_at DATETIME NOT NULL,
  INDEX idx_external_calendars_family (family_id),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

-- Events imported from an external calendar disappear with the calendar.
ALTER TABLE events
  ADD COLUMN external_calendar_id BIGINT NULL AFTER source_ref,
  ADD INDEX idx_events_external (external_calendar_id, source_ref),
  ADD CONSTRAINT fk_events_external_calendar FOREIGN KEY (external_calendar_id) REFERENCES external_calendars(id) ON DELETE CASCADE;

-- Public and school holidays from the OpenHolidays API. Public data, shared by all
-- families with the same country and subdivision ('' = whole country).
CREATE TABLE IF NOT EXISTS holidays (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  country CHAR(2) NOT NULL,
  subdivision VARCHAR(20) NOT NULL DEFAULT '',
  type ENUM('public','school') NOT NULL,
  external_id VARCHAR(64) NOT NULL,
  name_de VARCHAR(255) NOT NULL,
  name_en VARCHAR(255) NOT NULL,
  start_date DATE NOT NULL,
  end_date DATE NOT NULL,
  fetched_at DATETIME NOT NULL,
  UNIQUE KEY uniq_holidays_external (country, subdivision, type, external_id),
  INDEX idx_holidays_range (country, subdivision, start_date)
);

-- Which years were fetched for a region (a year may have no school holidays at all).
CREATE TABLE IF NOT EXISTS holiday_fetches (
  country CHAR(2) NOT NULL,
  subdivision VARCHAR(20) NOT NULL DEFAULT '',
  year SMALLINT NOT NULL,
  fetched_at DATETIME NOT NULL,
  PRIMARY KEY (country, subdivision, year)
);
