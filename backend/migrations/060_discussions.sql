-- Discussion threads between family members. Messages are never edited or deleted, so
-- the record of a thread stays complete. Closing and reopening are kept as events in
-- the message list (kind 'closed' / 'reopened').

CREATE TABLE IF NOT EXISTS discussions (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  title VARCHAR(200) NOT NULL,
  topic ENUM('school','health','holidays','money','other') NOT NULL DEFAULT 'other',
  status ENUM('open','closed') NOT NULL DEFAULT 'open',
  result_note TEXT NULL,
  person_id BIGINT NULL,
  related_type VARCHAR(40) NULL,
  related_id BIGINT NULL,
  created_by BIGINT NULL,
  closed_by BIGINT NULL,
  closed_at DATETIME NULL,
  last_message_at DATETIME NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  INDEX idx_discussions_family_status (family_id, status, updated_at),
  INDEX idx_discussions_related (related_type, related_id),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (person_id) REFERENCES persons(id) ON DELETE SET NULL,
  FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL,
  FOREIGN KEY (closed_by) REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS discussion_participants (
  discussion_id BIGINT NOT NULL,
  user_id BIGINT NOT NULL,
  created_at DATETIME NOT NULL,
  PRIMARY KEY (discussion_id, user_id),
  INDEX idx_discussion_participants_user (user_id),
  FOREIGN KEY (discussion_id) REFERENCES discussions(id) ON DELETE CASCADE,
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS discussion_messages (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  discussion_id BIGINT NOT NULL,
  user_id BIGINT NULL,
  kind ENUM('message','closed','reopened') NOT NULL DEFAULT 'message',
  text TEXT NOT NULL,
  created_at DATETIME NOT NULL,
  INDEX idx_discussion_messages_thread (discussion_id, id),
  INDEX idx_discussion_messages_user (user_id),
  FOREIGN KEY (discussion_id) REFERENCES discussions(id) ON DELETE CASCADE,
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS discussion_reads (
  user_id BIGINT NOT NULL,
  discussion_id BIGINT NOT NULL,
  last_read_message_id BIGINT NOT NULL DEFAULT 0,
  updated_at DATETIME NOT NULL,
  PRIMARY KEY (user_id, discussion_id),
  INDEX idx_discussion_reads_discussion (discussion_id),
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
  FOREIGN KEY (discussion_id) REFERENCES discussions(id) ON DELETE CASCADE
);
