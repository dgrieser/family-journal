-- Document vault: folder tree per family and documents that point to a stored file.
-- system_key marks folders created by the app ('child:<person id>' root folder per
-- child, 'parents' for the family-wide parents-only folder); it is unique per family
-- so lazy creation is idempotent. parents_only is inherited by sub-folders (resolved
-- in the service by walking up the tree).

CREATE TABLE IF NOT EXISTS document_folders (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  parent_id BIGINT NULL,
  name VARCHAR(160) NOT NULL,
  person_id BIGINT NULL,
  parents_only BOOLEAN NOT NULL DEFAULT FALSE,
  system_key VARCHAR(40) NULL,
  created_by_user_id BIGINT NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  UNIQUE KEY uniq_document_folders_system (family_id, system_key),
  INDEX idx_document_folders_parent (family_id, parent_id),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (parent_id) REFERENCES document_folders(id) ON DELETE CASCADE,
  FOREIGN KEY (person_id) REFERENCES persons(id) ON DELETE SET NULL,
  FOREIGN KEY (created_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS documents (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  folder_id BIGINT NOT NULL,
  title VARCHAR(255) NOT NULL,
  category ENUM('medical_report','prescription','school','authority','insurance','court','contract','other') NOT NULL DEFAULT 'other',
  document_date DATE NULL,
  file_id BIGINT NULL,
  tags VARCHAR(1000) NOT NULL DEFAULT '',
  notes TEXT NULL,
  created_by_user_id BIGINT NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  INDEX idx_documents_folder (family_id, folder_id),
  INDEX idx_documents_date (family_id, document_date),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (folder_id) REFERENCES document_folders(id) ON DELETE CASCADE,
  FOREIGN KEY (file_id) REFERENCES files(id) ON DELETE SET NULL,
  FOREIGN KEY (created_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);
