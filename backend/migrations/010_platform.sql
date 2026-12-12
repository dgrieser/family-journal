-- Shared infrastructure: generic files, notifications, share links, job state, LLM usage.

CREATE TABLE IF NOT EXISTS files (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  owner_type VARCHAR(40) NOT NULL,
  owner_id BIGINT NULL,
  file_name VARCHAR(255) NOT NULL,
  original_name VARCHAR(255) NOT NULL,
  file_type VARCHAR(120) NOT NULL,
  file_size BIGINT NOT NULL,
  sha256 CHAR(64) NOT NULL,
  created_by_user_id BIGINT NULL,
  created_at DATETIME NOT NULL,
  INDEX idx_files_owner (owner_type, owner_id),
  INDEX idx_files_family (family_id),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (created_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS notifications (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  user_id BIGINT NOT NULL,
  family_id BIGINT NOT NULL,
  kind VARCHAR(60) NOT NULL,
  title VARCHAR(255) NOT NULL,
  body TEXT NULL,
  link VARCHAR(500) NULL,
  dedupe_key VARCHAR(190) NULL,
  hidden BOOLEAN NOT NULL DEFAULT FALSE,
  read_at DATETIME NULL,
  emailed_at DATETIME NULL,
  created_at DATETIME NOT NULL,
  INDEX idx_notifications_user (user_id, read_at, created_at),
  UNIQUE KEY uniq_notifications_dedupe (user_id, dedupe_key),
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS notification_prefs (
  user_id BIGINT NOT NULL,
  kind VARCHAR(60) NOT NULL,
  in_app BOOLEAN NOT NULL DEFAULT TRUE,
  email BOOLEAN NOT NULL DEFAULT FALSE,
  PRIMARY KEY (user_id, kind),
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS share_links (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  target_type VARCHAR(40) NOT NULL,
  target_id BIGINT NOT NULL,
  token_hash CHAR(64) NOT NULL,
  permission ENUM('read','check') NOT NULL DEFAULT 'read',
  expires_at DATETIME NULL,
  revoked_at DATETIME NULL,
  created_by_user_id BIGINT NULL,
  created_at DATETIME NOT NULL,
  UNIQUE KEY uniq_share_links_token (token_hash),
  INDEX idx_share_links_target (target_type, target_id),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (created_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS job_runs (
  name VARCHAR(100) PRIMARY KEY,
  last_run_at DATETIME NULL,
  last_error TEXT NULL
);

CREATE TABLE IF NOT EXISTS llm_usage (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  user_id BIGINT NULL,
  purpose VARCHAR(60) NOT NULL,
  model VARCHAR(120) NULL,
  input_tokens INT NOT NULL DEFAULT 0,
  output_tokens INT NOT NULL DEFAULT 0,
  success BOOLEAN NOT NULL DEFAULT TRUE,
  created_at DATETIME NOT NULL,
  INDEX idx_llm_usage_family_time (family_id, created_at),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE SET NULL
);
