-- Finances: expenses with split between parents, categories with optional default
-- split, recurring plans. Amounts are stored in cents, shares in basis points (sum 10000).

CREATE TABLE IF NOT EXISTS expense_categories (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  default_key VARCHAR(40) NULL,
  name VARCHAR(120) NOT NULL,
  color VARCHAR(20) NULL,
  sort_order INT NOT NULL DEFAULT 0,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  UNIQUE KEY uniq_expense_categories_key (family_id, default_key),
  INDEX idx_expense_categories_family (family_id, sort_order),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS expense_category_shares (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  category_id BIGINT NOT NULL,
  user_id BIGINT NOT NULL,
  share_basis_points INT NOT NULL,
  UNIQUE KEY uniq_expense_category_shares (category_id, user_id),
  FOREIGN KEY (category_id) REFERENCES expense_categories(id) ON DELETE CASCADE,
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS expense_plans (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  title VARCHAR(255) NOT NULL,
  amount_cents BIGINT NOT NULL,
  currency CHAR(3) NOT NULL,
  category_id BIGINT NULL,
  person_id BIGINT NULL,
  paid_by_user_id BIGINT NULL,
  split_mode ENUM('equal','custom','full_self') NOT NULL DEFAULT 'equal',
  plan_interval ENUM('weekly','monthly','yearly') NOT NULL DEFAULT 'monthly',
  every_n INT NOT NULL DEFAULT 1,
  start_on DATE NOT NULL,
  end_on DATE NULL,
  next_run DATE NULL,
  notes TEXT NULL,
  created_by_user_id BIGINT NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  INDEX idx_expense_plans_family (family_id),
  INDEX idx_expense_plans_next (next_run),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (category_id) REFERENCES expense_categories(id) ON DELETE SET NULL,
  FOREIGN KEY (person_id) REFERENCES persons(id) ON DELETE SET NULL,
  FOREIGN KEY (paid_by_user_id) REFERENCES users(id) ON DELETE SET NULL,
  FOREIGN KEY (created_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS expense_plan_shares (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  plan_id BIGINT NOT NULL,
  user_id BIGINT NOT NULL,
  share_basis_points INT NOT NULL,
  UNIQUE KEY uniq_expense_plan_shares (plan_id, user_id),
  FOREIGN KEY (plan_id) REFERENCES expense_plans(id) ON DELETE CASCADE,
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS expenses (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id BIGINT NOT NULL,
  person_id BIGINT NULL,
  category_id BIGINT NULL,
  title VARCHAR(255) NOT NULL,
  amount_cents BIGINT NOT NULL,
  currency CHAR(3) NOT NULL,
  spent_on DATE NOT NULL,
  paid_by_user_id BIGINT NULL,
  split_mode ENUM('equal','custom','full_self') NOT NULL DEFAULT 'equal',
  notes TEXT NULL,
  receipt_file_id BIGINT NULL,
  plan_id BIGINT NULL,
  created_by_user_id BIGINT NULL,
  created_at DATETIME NOT NULL,
  updated_at DATETIME NOT NULL,
  INDEX idx_expenses_family_date (family_id, spent_on),
  UNIQUE KEY uniq_expenses_plan_date (plan_id, spent_on),
  FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
  FOREIGN KEY (person_id) REFERENCES persons(id) ON DELETE SET NULL,
  FOREIGN KEY (category_id) REFERENCES expense_categories(id) ON DELETE SET NULL,
  FOREIGN KEY (paid_by_user_id) REFERENCES users(id) ON DELETE SET NULL,
  FOREIGN KEY (receipt_file_id) REFERENCES files(id) ON DELETE SET NULL,
  FOREIGN KEY (plan_id) REFERENCES expense_plans(id) ON DELETE SET NULL,
  FOREIGN KEY (created_by_user_id) REFERENCES users(id) ON DELETE SET NULL
);

-- Shares keep their row when a user is deleted (user_id NULL) so that sums stay complete.
CREATE TABLE IF NOT EXISTS expense_shares (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  expense_id BIGINT NOT NULL,
  user_id BIGINT NULL,
  share_basis_points INT NOT NULL,
  INDEX idx_expense_shares_expense (expense_id),
  INDEX idx_expense_shares_user (user_id),
  FOREIGN KEY (expense_id) REFERENCES expenses(id) ON DELETE CASCADE,
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE SET NULL
);
