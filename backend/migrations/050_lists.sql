-- Lists and to-dos (packing, shopping, wishlist, todo) with reusable templates.

CREATE TABLE IF NOT EXISTS lists (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  title VARCHAR(255) NOT NULL,
  kind ENUM('packing','shopping','wishlist','todo') NOT NULL DEFAULT 'todo',
  visibility ENUM('family','parents','private') NOT NULL DEFAULT 'family',
  pinned BOOLEAN NOT NULL DEFAULT FALSE,
  person_id BIGINT NULL,
  created_by_user_id BIGINT NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  INDEX idx_lists_family (family_id, pinned, updated_at),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (person_id) REFERENCES persons(id) ON DELETE SET NULL,
  FOREIGN KEY (created_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS list_items (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  list_id BIGINT NOT NULL,
  text VARCHAR(1000) NOT NULL,
  quantity VARCHAR(40) NULL,
  done BOOLEAN NOT NULL DEFAULT FALSE,
  done_by_user_id BIGINT NULL,
  done_at DATETIME NULL,
  assignee_user_id BIGINT NULL,
  due_at DATETIME NULL,
  remind_at DATETIME NULL,
  sort_order INT NOT NULL DEFAULT 0,
  created_by_user_id BIGINT NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  INDEX idx_list_items_list (list_id, sort_order),
  INDEX idx_list_items_assignee (assignee_user_id, done),
  INDEX idx_list_items_due (done, due_at),
  INDEX idx_list_items_remind (done, remind_at),
  FOREIGN KEY (list_id) REFERENCES lists(id) ON DELETE CASCADE,
  FOREIGN KEY (done_by_user_id) REFERENCES users(id) ON DELETE SET NULL,
  FOREIGN KEY (assignee_user_id) REFERENCES users(id) ON DELETE SET NULL,
  FOREIGN KEY (created_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS list_templates (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  title VARCHAR(255) NOT NULL,
  kind ENUM('packing','shopping','wishlist','todo') NOT NULL DEFAULT 'packing',
  created_by_user_id BIGINT NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  INDEX idx_list_templates_family (family_id, title),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (created_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS list_template_items (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  template_id BIGINT NOT NULL,
  text VARCHAR(1000) NOT NULL,
  quantity VARCHAR(40) NULL,
  sort_order INT NOT NULL DEFAULT 0,
  INDEX idx_list_template_items_template (template_id, sort_order),
  FOREIGN KEY (template_id) REFERENCES list_templates(id) ON DELETE CASCADE
);
