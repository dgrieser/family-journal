-- Contact book and contact campaigns (appointment search). Times are UTC DATETIME.
-- Phone and opening hours are wall-clock values ("HH:MM") in the family timezone.

CREATE TABLE IF NOT EXISTS contacts (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  kind ENUM('practice','doctor','clinic','therapist','authority','school','other') NOT NULL DEFAULT 'practice',
  name VARCHAR(200) NOT NULL,
  organization VARCHAR(200) NULL,
  specialty VARCHAR(200) NULL,
  website VARCHAR(500) NULL,
  website_host VARCHAR(255) NULL,
  street VARCHAR(200) NULL,
  postal_code VARCHAR(20) NULL,
  city VARCHAR(120) NULL,
  country VARCHAR(80) NULL,
  notes TEXT NULL,
  created_by_user_id BIGINT NULL,
  updated_by_user_id BIGINT NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  INDEX idx_contacts_family_name (family_id, name),
  INDEX idx_contacts_family_host (family_id, website_host),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (created_by_user_id) REFERENCES users(id) ON DELETE SET NULL,
  FOREIGN KEY (updated_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS contact_phones (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  contact_id BIGINT NOT NULL,
  label VARCHAR(60) NULL,
  number VARCHAR(60) NOT NULL,
  number_normalized VARCHAR(40) NOT NULL,
  is_primary BOOLEAN NOT NULL DEFAULT FALSE,
  sort_order INT NOT NULL DEFAULT 0,
  INDEX idx_contact_phones_contact (contact_id),
  INDEX idx_contact_phones_normalized (number_normalized),
  FOREIGN KEY (contact_id) REFERENCES contacts(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS contact_emails (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  contact_id BIGINT NOT NULL,
  label VARCHAR(60) NULL,
  email VARCHAR(255) NOT NULL,
  sort_order INT NOT NULL DEFAULT 0,
  INDEX idx_contact_emails_contact (contact_id),
  FOREIGN KEY (contact_id) REFERENCES contacts(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS contact_hours (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  contact_id BIGINT NOT NULL,
  kind ENUM('phone','opening') NOT NULL DEFAULT 'phone',
  weekday TINYINT NOT NULL,
  opens CHAR(5) NOT NULL,
  closes CHAR(5) NOT NULL,
  note VARCHAR(200) NULL,
  INDEX idx_contact_hours_contact (contact_id),
  FOREIGN KEY (contact_id) REFERENCES contacts(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS campaigns (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  title VARCHAR(255) NOT NULL,
  goal TEXT NULL,
  person_id BIGINT NULL,
  status ENUM('active','paused','done','cancelled') NOT NULL DEFAULT 'active',
  followup_days_email INT NOT NULL DEFAULT 5,
  started_at DATETIME NOT NULL,
  closed_at DATETIME NULL,
  result_note TEXT NULL,
  created_by_user_id BIGINT NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  INDEX idx_campaigns_family_status (family_id, status),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (person_id) REFERENCES persons(id) ON DELETE SET NULL,
  FOREIGN KEY (created_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);

-- The service refuses to delete a contact that is used in a campaign, so the protocol
-- never loses its contact. The FK cascades only so that deleting a family works.
CREATE TABLE IF NOT EXISTS campaign_entries (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  campaign_id BIGINT NOT NULL,
  contact_id BIGINT NOT NULL,
  status ENUM('open','no_answer','callback','awaiting_reply','waitlist','appointment','declined','not_suitable') NOT NULL DEFAULT 'open',
  priority TINYINT NOT NULL DEFAULT 2,
  next_action_at DATETIME NULL,
  waitlist_position INT NULL,
  waitlist_estimate VARCHAR(120) NULL,
  note TEXT NULL,
  sort_order INT NOT NULL DEFAULT 0,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  UNIQUE KEY uniq_campaign_entries_contact (campaign_id, contact_id),
  INDEX idx_campaign_entries_family_next (family_id, next_action_at),
  INDEX idx_campaign_entries_contact (contact_id),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (campaign_id) REFERENCES campaigns(id) ON DELETE CASCADE,
  FOREIGN KEY (contact_id) REFERENCES contacts(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS contact_attempts (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  entry_id BIGINT NOT NULL,
  occurred_at DATETIME NOT NULL,
  channel ENUM('phone','email','letter','fax','web_form','in_person','other') NOT NULL DEFAULT 'phone',
  direction ENUM('outbound','inbound') NOT NULL DEFAULT 'outbound',
  used_value VARCHAR(500) NULL,
  outcome ENUM('reached','no_answer','busy','voicemail_left','line_closed','wrong_number','sent','reply_received','bounced') NOT NULL,
  spoken_with VARCHAR(200) NULL,
  duration_minutes INT NULL,
  notes TEXT NULL,
  new_status ENUM('open','no_answer','callback','awaiting_reply','waitlist','appointment','declined','not_suitable') NULL,
  next_action_at DATETIME NULL,
  created_by_user_id BIGINT NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  INDEX idx_contact_attempts_entry (entry_id, occurred_at),
  INDEX idx_contact_attempts_family (family_id, occurred_at),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (entry_id) REFERENCES campaign_entries(id) ON DELETE CASCADE,
  FOREIGN KEY (created_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);

-- Link between an entry and the calendar event of an appointment. The event is read
-- through the link, so moves in the calendar show up. When the event is deleted in the
-- calendar, event_id becomes NULL and the row keeps the original times as a snapshot
-- ("deleted in the calendar").
CREATE TABLE IF NOT EXISTS campaign_appointments (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  entry_id BIGINT NOT NULL,
  event_id BIGINT NULL,
  attempt_id BIGINT NULL,
  kind ENUM('first_consultation','diagnostics','follow_up','other') NOT NULL DEFAULT 'first_consultation',
  starts_at DATETIME NOT NULL,
  ends_at DATETIME NOT NULL,
  location VARCHAR(500) NULL,
  notes TEXT NULL,
  created_by_user_id BIGINT NULL,
  created_at DATETIME NOT NULL,
  INDEX idx_campaign_appointments_entry (entry_id),
  INDEX idx_campaign_appointments_event (event_id),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (entry_id) REFERENCES campaign_entries(id) ON DELETE CASCADE,
  FOREIGN KEY (event_id) REFERENCES events(id) ON DELETE SET NULL,
  FOREIGN KEY (attempt_id) REFERENCES contact_attempts(id) ON DELETE SET NULL,
  FOREIGN KEY (created_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);
