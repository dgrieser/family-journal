-- Handover protocol: planned handovers of a child between members, with status notes
-- and a take/return checklist. Reminder lead time is a per-user setting.

CREATE TABLE IF NOT EXISTS handovers (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  person_id BIGINT NULL,
  from_user_id BIGINT NULL,
  to_user_id BIGINT NULL,
  scheduled_at DATETIME NOT NULL,
  location VARCHAR(500) NULL,
  event_id BIGINT NULL,
  status ENUM('planned','done') NOT NULL DEFAULT 'planned',
  sleep VARCHAR(1000) NULL,
  health VARCHAR(1000) NULL,
  medication VARCHAR(1000) NULL,
  homework VARCHAR(1000) NULL,
  mood VARCHAR(1000) NULL,
  notes TEXT NULL,
  done_at DATETIME NULL,
  done_by_user_id BIGINT NULL,
  post_id BIGINT NULL,
  created_by_user_id BIGINT NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  INDEX idx_handovers_family (family_id, status, scheduled_at),
  INDEX idx_handovers_due (status, scheduled_at),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (person_id) REFERENCES persons(id) ON DELETE SET NULL,
  FOREIGN KEY (from_user_id) REFERENCES users(id) ON DELETE SET NULL,
  FOREIGN KEY (to_user_id) REFERENCES users(id) ON DELETE SET NULL,
  FOREIGN KEY (event_id) REFERENCES events(id) ON DELETE SET NULL,
  FOREIGN KEY (done_by_user_id) REFERENCES users(id) ON DELETE SET NULL,
  FOREIGN KEY (post_id) REFERENCES posts(id) ON DELETE SET NULL,
  FOREIGN KEY (created_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS handover_items (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  handover_id BIGINT NOT NULL,
  text VARCHAR(1000) NOT NULL,
  direction ENUM('take','return') NOT NULL DEFAULT 'take',
  checked BOOLEAN NOT NULL DEFAULT FALSE,
  sort_order INT NOT NULL DEFAULT 0,
  INDEX idx_handover_items_handover (handover_id, sort_order),
  FOREIGN KEY (handover_id) REFERENCES handovers(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS handover_settings (
  user_id BIGINT PRIMARY KEY,
  remind_hours INT NOT NULL DEFAULT 3,
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
