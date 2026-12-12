-- Private incident log. Only the author reads and writes entries (no other member, no
-- system admin). Entries belong to the author: they are removed with the user account.
-- Attachments are rows in files with owner_type 'incident'.

CREATE TABLE IF NOT EXISTS incidents (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  user_id BIGINT NOT NULL,
  occurred_at DATETIME NOT NULL,
  location VARCHAR(255) NULL,
  persons JSON NULL,
  category VARCHAR(40) NOT NULL DEFAULT 'other',
  original_text TEXT NOT NULL,
  factual_text TEXT NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  INDEX idx_incidents_author (family_id, user_id, occurred_at),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
