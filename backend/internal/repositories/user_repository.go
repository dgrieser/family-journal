package repositories

import "familyjournal/backend/internal/models"

const userColumns = `id, email, password_hash, role, active, display_name, locale, created_at, updated_at`

func (r *Repository) CreateUser(user *models.User) error {
	if user.Locale == "" {
		user.Locale = "de"
	}
	query := `INSERT INTO users (email, password_hash, role, active, display_name, locale, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, NOW(), NOW())`
	res, err := r.DB.Exec(query, user.Email, user.Password, user.Role, user.IsActive, user.DisplayName, user.Locale)
	if err != nil {
		if isDuplicateKeyError(err) {
			return models.ErrDuplicate
		}
		return err
	}
	id, err := lastInsertID(res)
	if err != nil {
		return err
	}
	return r.DB.Get(user, `SELECT `+userColumns+` FROM users WHERE id = ?`, id)
}

func (r *Repository) GetUserByEmail(email string) (*models.User, error) {
	var user models.User
	if err := r.DB.Get(&user, `SELECT `+userColumns+` FROM users WHERE email = ?`, email); err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *Repository) GetUserByID(id int64) (*models.User, error) {
	var user models.User
	if err := r.DB.Get(&user, `SELECT `+userColumns+` FROM users WHERE id = ?`, id); err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *Repository) UpdateUserProfile(id int64, email string) error {
	_, err := r.DB.Exec(`UPDATE users SET email = ?, updated_at = NOW() WHERE id = ?`, email, id)
	if isDuplicateKeyError(err) {
		return models.ErrDuplicate
	}
	return err
}

func (r *Repository) UpdateUserPreferences(id int64, displayName *string, locale string) error {
	_, err := r.DB.Exec(`UPDATE users SET display_name = ?, locale = ?, updated_at = NOW() WHERE id = ?`, displayName, locale, id)
	return err
}

func (r *Repository) UpdateUserPassword(id int64, passwordHash string) error {
	_, err := r.DB.Exec(`UPDATE users SET password_hash = ?, updated_at = NOW() WHERE id = ?`, passwordHash, id)
	return err
}

func (r *Repository) ListUsers() ([]models.User, error) {
	var users []models.User
	query := `SELECT id, email, role, active, display_name, locale, created_at, updated_at FROM users ORDER BY created_at DESC`
	if err := r.DB.Select(&users, query); err != nil {
		return nil, err
	}
	return users, nil
}

func (r *Repository) GetAdminEmails() ([]string, error) {
	var emails []string
	if err := r.DB.Select(&emails, `SELECT email FROM users WHERE role = ? AND active = TRUE`, "admin"); err != nil {
		return nil, err
	}
	return emails, nil
}

func (r *Repository) UpdateUserRole(id int64, role string) error {
	_, err := r.DB.Exec(`UPDATE users SET role = ?, updated_at = NOW() WHERE id = ?`, role, id)
	return err
}

func (r *Repository) UpdateUserActive(id int64, active bool) error {
	_, err := r.DB.Exec(`UPDATE users SET active = ?, updated_at = NOW() WHERE id = ?`, active, id)
	return err
}

// DeleteUser removes a user (used to roll back a failed invited registration).
func (r *Repository) DeleteUser(id int64) error {
	_, err := r.DB.Exec(`DELETE FROM users WHERE id = ?`, id)
	return err
}
