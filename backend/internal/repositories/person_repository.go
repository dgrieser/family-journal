package repositories

import (
	"database/sql"
	"strings"

	"familyjournal/backend/internal/models"

	"github.com/jmoiron/sqlx"
)

const personSelect = `SELECT p.id, p.family_id, p.is_child, p.name, p.description, p.created_by_user_id, p.created_at, p.updated_at, u.email AS creator_email
	FROM persons p JOIN users u ON u.id = p.created_by_user_id`

func (r *Repository) CreatePerson(person *models.Person) error {
	query := `INSERT INTO persons (family_id, name, description, is_child, created_by_user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, NOW(), NOW())`
	res, err := r.DB.Exec(query, person.FamilyID, person.Name, person.Description, person.IsChild, person.CreatedBy)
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
	if err := r.DB.Get(person, personSelect+` WHERE p.id = ?`, id); err != nil {
		return err
	}
	person.HydrateCreator()
	return nil
}

func (r *Repository) GetPerson(id, familyID int64) (*models.Person, error) {
	var person models.Person
	if err := r.DB.Get(&person, personSelect+` WHERE p.id = ? AND p.family_id = ?`, id, familyID); err != nil {
		return nil, err
	}
	person.HydrateCreator()
	return &person, nil
}

func (r *Repository) UpdatePerson(person *models.Person, familyID int64, ownerFilter *int64) error {
	query := `UPDATE persons SET name = ?, description = ?, is_child = ?, updated_at = NOW() WHERE id = ? AND family_id = ?`
	args := []interface{}{person.Name, person.Description, person.IsChild, person.ID, familyID}
	if ownerFilter != nil {
		query += ` AND created_by_user_id = ?`
		args = append(args, *ownerFilter)
	}
	res, err := r.DB.Exec(query, args...)
	if err != nil {
		if isDuplicateKeyError(err) {
			return models.ErrDuplicate
		}
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		// MySQL reports 0 rows when nothing changed; check whether the row is visible at all.
		if _, err := r.GetPerson(person.ID, familyID); err != nil {
			return models.ErrForbidden
		}
		if ownerFilter != nil {
			var owner int64
			if err := r.DB.Get(&owner, `SELECT created_by_user_id FROM persons WHERE id = ?`, person.ID); err != nil || owner != *ownerFilter {
				return models.ErrForbidden
			}
		}
	}
	return nil
}

// DeletePerson deletes a person. Without allowChild it refuses children and
// persons that still have child vault data (profile or records), because the
// delete cascades to that data.
func (r *Repository) DeletePerson(id, familyID int64, ownerFilter *int64, allowChild bool) error {
	query := `DELETE FROM persons WHERE id = ? AND family_id = ?`
	args := []interface{}{id, familyID}
	if ownerFilter != nil {
		query += ` AND created_by_user_id = ?`
		args = append(args, *ownerFilter)
	}
	if !allowChild {
		query += ` AND is_child = FALSE
			AND NOT EXISTS (SELECT 1 FROM child_profiles WHERE person_id = persons.id)
			AND NOT EXISTS (SELECT 1 FROM child_records WHERE person_id = persons.id)`
	}
	res, err := r.DB.Exec(query, args...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return models.ErrForbidden
	}
	return nil
}

func buildPersonQuery(familyID int64, search string, childrenOnly bool) (string, []interface{}) {
	conditions := []string{`p.family_id = ?`}
	args := []interface{}{familyID}
	if trimmed := strings.TrimSpace(search); trimmed != "" {
		conditions = append(conditions, `p.name LIKE ?`)
		args = append(args, "%"+trimmed+"%")
	}
	if childrenOnly {
		conditions = append(conditions, `p.is_child = TRUE`)
	}
	return ` WHERE ` + strings.Join(conditions, ` AND `), args
}

func (r *Repository) ListPersons(familyID int64, search string, limit, offset int) ([]models.Person, error) {
	return r.listPersons(r.DB, familyID, search, false, limit, offset)
}

func (r *Repository) ListChildren(familyID int64) ([]models.Person, error) {
	return r.listPersons(r.DB, familyID, "", true, 1000, 0)
}

func (r *Repository) ListPersonsPaginated(familyID int64, search string, childrenOnly bool, limit, offset int) ([]models.Person, int, error) {
	tx, err := r.beginReadSnapshotTx()
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()

	total, err := r.countPersons(tx, familyID, search, childrenOnly)
	if err != nil {
		return nil, 0, err
	}
	if total == 0 {
		if err := tx.Commit(); err != nil {
			return nil, 0, err
		}
		return []models.Person{}, 0, nil
	}
	persons, err := r.listPersons(tx, familyID, search, childrenOnly, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, err
	}
	return persons, total, nil
}

func (r *Repository) CountPersons(familyID int64, search string) (int, error) {
	return r.countPersons(r.DB, familyID, search, false)
}

func (r *Repository) listPersons(queryer sqlx.Ext, familyID int64, search string, childrenOnly bool, limit, offset int) ([]models.Person, error) {
	var persons []models.Person
	whereClause, args := buildPersonQuery(familyID, search, childrenOnly)
	query := personSelect + whereClause + ` ORDER BY p.is_child DESC, p.name ASC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	if err := sqlx.Select(queryer, &persons, query, args...); err != nil {
		return nil, err
	}
	for i := range persons {
		persons[i].HydrateCreator()
	}
	return persons, nil
}

func (r *Repository) countPersons(queryer sqlx.Queryer, familyID int64, search string, childrenOnly bool) (int, error) {
	var total int
	whereClause, args := buildPersonQuery(familyID, search, childrenOnly)
	if err := sqlx.Get(queryer, &total, `SELECT COUNT(*) FROM persons p`+whereClause, args...); err != nil {
		return 0, err
	}
	return total, nil
}

func (r *Repository) FindOrCreatePerson(familyID, userID int64, name string) (*models.Person, error) {
	var person models.Person
	query := personSelect + ` WHERE p.family_id = ? AND p.name = ?`
	if err := r.DB.Get(&person, query, familyID, name); err == nil {
		person.HydrateCreator()
		return &person, nil
	} else if err != sql.ErrNoRows {
		return nil, err
	}
	person = models.Person{FamilyID: familyID, Name: name, CreatedBy: userID}
	if err := r.CreatePerson(&person); err != nil {
		if err = resolveDuplicateInsert(err, func() error {
			if err2 := r.DB.Get(&person, query, familyID, name); err2 != nil {
				return err2
			}
			person.HydrateCreator()
			return nil
		}); err != nil {
			return nil, err
		}
		return &person, nil
	}
	return &person, nil
}
