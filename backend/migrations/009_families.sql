-- Families: shared workspace with member roles.
-- Existing data was readable by every user before, so all existing users move
-- into one shared family. That keeps the current behaviour for reads.

CREATE TABLE IF NOT EXISTS families (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(120) NOT NULL,
  timezone VARCHAR(64) NOT NULL DEFAULT 'Europe/Berlin',
  currency CHAR(3) NOT NULL DEFAULT 'EUR',
  country CHAR(2) NOT NULL DEFAULT 'DE',
  subdivision VARCHAR(10) NULL,
  llm_enabled BOOLEAN NOT NULL DEFAULT FALSE,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS family_members (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  user_id BIGINT NOT NULL,
  role ENUM('owner','parent','caregiver','viewer') NOT NULL DEFAULT 'viewer',
  relationship VARCHAR(60) NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  UNIQUE KEY uniq_family_members_user (user_id),
  INDEX idx_family_members_family (family_id),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS family_invites (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  email VARCHAR(255) NOT NULL,
  role ENUM('owner','parent','caregiver','viewer') NOT NULL DEFAULT 'viewer',
  relationship VARCHAR(60) NULL,
  token_hash CHAR(64) NOT NULL,
  invited_by_user_id BIGINT NULL,
  expires_at DATETIME NOT NULL,
  accepted_at DATETIME NULL,
  accepted_by_user_id BIGINT NULL,
  created_at DATETIME NOT NULL,
  UNIQUE KEY uniq_family_invites_token (token_hash),
  INDEX idx_family_invites_family (family_id),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (invited_by_user_id) REFERENCES users(id) ON DELETE SET NULL,
  FOREIGN KEY (accepted_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);

ALTER TABLE users
  ADD COLUMN display_name VARCHAR(120) NULL,
  ADD COLUMN locale VARCHAR(8) NOT NULL DEFAULT 'de';

INSERT INTO families (name, created_at, updated_at)
SELECT 'Familie', NOW(), NOW() FROM DUAL
WHERE EXISTS (SELECT 1 FROM users) OR EXISTS (SELECT 1 FROM hashtags);

SET @fj_family := (SELECT MIN(id) FROM families);
SET @fj_owner := COALESCE(
  (SELECT MIN(id) FROM users WHERE role = 'admin' AND active = TRUE),
  (SELECT MIN(id) FROM users WHERE active = TRUE),
  (SELECT MIN(id) FROM users WHERE role = 'admin'),
  (SELECT MIN(id) FROM users)
);

INSERT INTO family_members (family_id, user_id, role, created_at, updated_at)
SELECT @fj_family, u.id,
  CASE
    WHEN u.id = @fj_owner THEN 'owner'
    WHEN u.role = 'admin' THEN 'parent'
    ELSE 'caregiver'
  END,
  NOW(), NOW()
FROM users u
WHERE @fj_family IS NOT NULL;

-- posts
ALTER TABLE posts ADD COLUMN family_id BIGINT NULL AFTER id;
UPDATE posts SET family_id = @fj_family;
ALTER TABLE posts
  MODIFY family_id BIGINT NOT NULL,
  ADD INDEX idx_posts_family_date (family_id, date),
  ADD CONSTRAINT fk_posts_family FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE;

-- persons: unique per family instead of per user; merge duplicates first.
ALTER TABLE persons ADD COLUMN family_id BIGINT NULL AFTER id;
ALTER TABLE persons ADD COLUMN is_child BOOLEAN NOT NULL DEFAULT FALSE;
UPDATE persons SET family_id = @fj_family;

CREATE TEMPORARY TABLE fj_person_merge AS
SELECT p.id AS dup_id, keep.keep_id
FROM persons p
JOIN (SELECT family_id, name, MIN(id) AS keep_id FROM persons GROUP BY family_id, name) keep
  ON keep.family_id = p.family_id AND keep.name = p.name
WHERE p.id <> keep.keep_id;

-- Map every mention to its target person, then drop mentions that would duplicate an
-- earlier mention of the same target in the same post.
CREATE TEMPORARY TABLE fj_mention_drop AS
SELECT id FROM (
  SELECT m.id, ROW_NUMBER() OVER (PARTITION BY m.post_id, COALESCE(pm.keep_id, m.person_id) ORDER BY m.id) AS rn
  FROM mentions m LEFT JOIN fj_person_merge pm ON pm.dup_id = m.person_id
  WHERE m.person_id IS NOT NULL
) ranked
WHERE rn > 1;

DELETE m FROM mentions m JOIN fj_mention_drop d ON d.id = m.id;
UPDATE mentions m JOIN fj_person_merge pm ON pm.dup_id = m.person_id SET m.person_id = pm.keep_id;
DROP TEMPORARY TABLE fj_mention_drop;
-- Keep the descriptions of merged duplicates (they were private to their creator).
CREATE TABLE merged_person_descriptions (
  original_person_id BIGINT PRIMARY KEY,
  person_id BIGINT NOT NULL,
  created_by_user_id BIGINT NOT NULL,
  description TEXT NOT NULL,
  FOREIGN KEY (person_id) REFERENCES persons(id) ON DELETE CASCADE,
  FOREIGN KEY (created_by_user_id) REFERENCES users(id) ON DELETE CASCADE
);
INSERT INTO merged_person_descriptions (original_person_id, person_id, created_by_user_id, description)
SELECT p.id, pm.keep_id, p.created_by_user_id, p.description
FROM persons p JOIN fj_person_merge pm ON pm.dup_id = p.id
WHERE p.description IS NOT NULL;
DELETE p FROM persons p JOIN fj_person_merge pm ON pm.dup_id = p.id;
DROP TEMPORARY TABLE fj_person_merge;

ALTER TABLE persons ADD INDEX idx_persons_created_by (created_by_user_id);
ALTER TABLE persons
  DROP INDEX uniq_person_user,
  MODIFY family_id BIGINT NOT NULL,
  ADD UNIQUE KEY uniq_person_family_name (family_id, name),
  ADD CONSTRAINT fk_persons_family FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE;

-- hashtags: unique per family
ALTER TABLE hashtags ADD COLUMN family_id BIGINT NULL AFTER id;
UPDATE hashtags SET family_id = @fj_family;
ALTER TABLE hashtags
  DROP INDEX name,
  DROP INDEX uniq_hashtag_name_lower,
  MODIFY family_id BIGINT NOT NULL,
  ADD UNIQUE KEY uniq_hashtag_family_name_lower (family_id, name_lower),
  ADD CONSTRAINT fk_hashtags_family FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE;

-- Default tags for the existing family (editable like every other tag).
INSERT INTO hashtags (family_id, name, name_lower, created_at)
SELECT @fj_family, t.name, LOWER(t.name), NOW()
FROM (
  SELECT 'Arzt' AS name UNION ALL SELECT 'Therapie' UNION ALL SELECT 'Medikation'
  UNION ALL SELECT 'Schule' UNION ALL SELECT 'Kita' UNION ALL SELECT 'Uebergabe'
  UNION ALL SELECT 'Krankheit' UNION ALL SELECT 'Vorfall' UNION ALL SELECT 'Termin'
  UNION ALL SELECT 'Pflegekasse' UNION ALL SELECT 'Jugendamt' UNION ALL SELECT 'Entwicklung'
) t
WHERE @fj_family IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM hashtags h WHERE h.family_id = @fj_family AND h.name_lower = LOWER(t.name));
