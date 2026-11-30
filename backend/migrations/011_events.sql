-- Calendar events (core). Times are stored in UTC. Recurrence uses an RFC 5545 RRULE
-- that is expanded in the family timezone.

CREATE TABLE IF NOT EXISTS events (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  title VARCHAR(255) NOT NULL,
  description TEXT NULL,
  location VARCHAR(500) NULL,
  contact_id BIGINT NULL,
  starts_at DATETIME NOT NULL,
  ends_at DATETIME NOT NULL,
  all_day BOOLEAN NOT NULL DEFAULT FALSE,
  rrule VARCHAR(500) NULL,
  category VARCHAR(60) NULL,
  color VARCHAR(20) NULL,
  visibility ENUM('family','private') NOT NULL DEFAULT 'family',
  source ENUM('manual','holiday','campaign','timetable','external','handover') NOT NULL DEFAULT 'manual',
  source_ref VARCHAR(190) NULL,
  created_by_user_id BIGINT NULL,
  updated_by_user_id BIGINT NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  INDEX idx_events_family_time (family_id, starts_at),
  INDEX idx_events_source (source, source_ref),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (created_by_user_id) REFERENCES users(id) ON DELETE SET NULL,
  FOREIGN KEY (updated_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS event_participants (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  event_id BIGINT NOT NULL,
  person_id BIGINT NULL,
  user_id BIGINT NULL,
  INDEX idx_event_participants_event (event_id),
  INDEX idx_event_participants_person (person_id),
  FOREIGN KEY (event_id) REFERENCES events(id) ON DELETE CASCADE,
  FOREIGN KEY (person_id) REFERENCES persons(id) ON DELETE CASCADE,
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS event_exceptions (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  event_id BIGINT NOT NULL,
  original_start DATETIME NOT NULL,
  cancelled BOOLEAN NOT NULL DEFAULT FALSE,
  title VARCHAR(255) NULL,
  description TEXT NULL,
  location VARCHAR(500) NULL,
  starts_at DATETIME NULL,
  ends_at DATETIME NULL,
  UNIQUE KEY uniq_event_exceptions (event_id, original_start),
  FOREIGN KEY (event_id) REFERENCES events(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS event_confirmations (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  event_id BIGINT NOT NULL,
  user_id BIGINT NOT NULL,
  status ENUM('pending','accepted','declined') NOT NULL DEFAULT 'pending',
  comment VARCHAR(500) NULL,
  requested_by_user_id BIGINT NULL,
  created_at DATETIME NOT NULL,
  decided_at DATETIME NULL,
  UNIQUE KEY uniq_event_confirmations (event_id, user_id),
  FOREIGN KEY (event_id) REFERENCES events(id) ON DELETE CASCADE,
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
  FOREIGN KEY (requested_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS event_reminders (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  event_id BIGINT NOT NULL,
  user_id BIGINT NOT NULL,
  minutes_before INT NOT NULL,
  UNIQUE KEY uniq_event_reminders (event_id, user_id, minutes_before),
  FOREIGN KEY (event_id) REFERENCES events(id) ON DELETE CASCADE,
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
