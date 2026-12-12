-- Child info vault: one profile per child (person with is_child) and typed records
-- (diagnoses, medications, allergies, vaccinations, sizes, contacts, therapies).
-- contact_id refers to the contact book (contacts table) without a foreign key: the
-- contact details needed for the emergency sheet are copied into data, so a record
-- stays complete when the contact is deleted.

CREATE TABLE IF NOT EXISTS child_profiles (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  person_id BIGINT NOT NULL,
  birth_date DATE NULL,
  care_level TINYINT NULL,
  care_level_since DATE NULL,
  insurance_provider VARCHAR(160) NULL,
  insurance_number VARCHAR(80) NULL,
  school_or_kita VARCHAR(160) NULL,
  class_name VARCHAR(60) NULL,
  notes TEXT NULL,
  updated_by_user_id BIGINT NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  UNIQUE KEY uniq_child_profiles_person (person_id),
  INDEX idx_child_profiles_family (family_id),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (person_id) REFERENCES persons(id) ON DELETE CASCADE,
  FOREIGN KEY (updated_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS child_records (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  person_id BIGINT NOT NULL,
  type ENUM('diagnosis','medication','allergy','vaccination','size','emergency_contact','doctor','therapy') NOT NULL,
  data JSON NOT NULL,
  valid_from DATE NULL,
  valid_to DATE NULL,
  contact_id BIGINT NULL,
  created_by_user_id BIGINT NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  INDEX idx_child_records_person_type (family_id, person_id, type),
  INDEX idx_child_records_contact (contact_id),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (person_id) REFERENCES persons(id) ON DELETE CASCADE,
  FOREIGN KEY (created_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);
