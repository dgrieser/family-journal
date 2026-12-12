-- School timetables per child with an optional A/B week rhythm. Lesson times are
-- wall-clock times ('HH:MM') in the family timezone.

CREATE TABLE IF NOT EXISTS timetables (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  person_id BIGINT NOT NULL,
  name VARCHAR(160) NOT NULL,
  valid_from DATE NULL,
  valid_to DATE NULL,
  week_mode ENUM('none','ab') NOT NULL DEFAULT 'none',
  ab_reference_monday DATE NULL,
  created_by_user_id BIGINT NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  INDEX idx_timetables_person (family_id, person_id),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (person_id) REFERENCES persons(id) ON DELETE CASCADE,
  FOREIGN KEY (created_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS timetable_lessons (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  timetable_id BIGINT NOT NULL,
  weekday TINYINT NOT NULL,
  period TINYINT NULL,
  starts CHAR(5) NOT NULL,
  ends CHAR(5) NOT NULL,
  subject VARCHAR(80) NOT NULL,
  subject_long VARCHAR(160) NULL,
  teacher VARCHAR(120) NULL,
  room VARCHAR(80) NULL,
  color VARCHAR(20) NULL,
  week ENUM('all','a','b') NOT NULL DEFAULT 'all',
  INDEX idx_timetable_lessons_tt (timetable_id, weekday, starts),
  FOREIGN KEY (timetable_id) REFERENCES timetables(id) ON DELETE CASCADE
);
