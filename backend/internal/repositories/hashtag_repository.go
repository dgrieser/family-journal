package repositories

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"familyjournal/backend/internal/models"

	"github.com/jmoiron/sqlx"
)

const hashtagSelect = `SELECT h.id, h.family_id, h.name, h.created_at, h.created_by_user_id, COALESCE(u.email, '') AS creator_email
	FROM hashtags h LEFT JOIN users u ON u.id = h.created_by_user_id`

func (r *Repository) CreateHashtag(tag *models.Hashtag) error {
	return createHashtag(r.DB, tag)
}

func createHashtag(db sqlx.Ext, tag *models.Hashtag) error {
	res, err := db.Exec(`INSERT INTO hashtags (family_id, name, name_lower, created_at, created_by_user_id) VALUES (?, ?, ?, NOW(), ?)`,
		tag.FamilyID, tag.Name, strings.ToLower(tag.Name), tag.CreatedByUserID)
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
	if err := sqlx.Get(db, tag, hashtagSelect+` WHERE h.id = ?`, id); err != nil {
		return err
	}
	tag.HydrateCreator()
	return nil
}

// ListHashtags returns the family tags that are used by at least one post.
func (r *Repository) ListHashtags(familyID int64) ([]models.Hashtag, error) {
	var tags []models.Hashtag
	query := `SELECT DISTINCT h.id, h.family_id, h.name, h.created_at, h.created_by_user_id
		FROM hashtags h
		JOIN post_hashtags ph ON ph.hashtag_id = h.id
		WHERE h.family_id = ?
		ORDER BY h.name ASC`
	if err := r.DB.Select(&tags, query, familyID); err != nil {
		return nil, err
	}
	return tags, nil
}

// ListAllHashtags returns every tag of the family, with usage counts.
func (r *Repository) ListAllHashtags(familyID int64) ([]models.Hashtag, error) {
	var tags []models.Hashtag
	query := `SELECT h.id, h.family_id, h.name, h.created_at, h.created_by_user_id, COALESCE(u.email, '') AS creator_email,
			(SELECT COUNT(*) FROM post_hashtags ph WHERE ph.hashtag_id = h.id) AS usage_count
		FROM hashtags h
		LEFT JOIN users u ON u.id = h.created_by_user_id
		WHERE h.family_id = ?
		ORDER BY h.name ASC`
	if err := r.DB.Select(&tags, query, familyID); err != nil {
		return nil, err
	}
	for i := range tags {
		tags[i].HydrateCreator()
	}
	return tags, nil
}

func (r *Repository) UpdateHashtag(tag *models.Hashtag, familyID int64, ownerFilter *int64) error {
	query := `UPDATE hashtags SET name = ?, name_lower = ? WHERE id = ? AND family_id = ?`
	args := []interface{}{tag.Name, strings.ToLower(tag.Name), tag.ID, familyID}
	if ownerFilter != nil {
		query += ` AND created_by_user_id = ?`
		args = append(args, *ownerFilter)
	}
	if _, err := r.DB.Exec(query, args...); err != nil {
		if isDuplicateKeyError(err) {
			return models.ErrDuplicate
		}
		return err
	}
	fetch := hashtagSelect + ` WHERE h.id = ? AND h.family_id = ?`
	fargs := []interface{}{tag.ID, familyID}
	if ownerFilter != nil {
		fetch += ` AND h.created_by_user_id = ?`
		fargs = append(fargs, *ownerFilter)
	}
	if err := r.DB.Get(tag, fetch, fargs...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return models.ErrForbidden
		}
		return err
	}
	tag.HydrateCreator()
	return nil
}

func (r *Repository) DeleteHashtag(id, familyID int64, ownerFilter *int64) error {
	query := `DELETE FROM hashtags WHERE id = ? AND family_id = ?`
	args := []interface{}{id, familyID}
	if ownerFilter != nil {
		query += ` AND created_by_user_id = ?`
		args = append(args, *ownerFilter)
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

func (r *Repository) FindOrCreateHashtag(familyID int64, name string, userID int64) (*models.Hashtag, error) {
	return findOrCreateHashtag(r.DB, familyID, name, userID)
}

func findOrCreateHashtag(db sqlx.Ext, familyID int64, name string, userID int64) (*models.Hashtag, error) {
	lowerName := strings.ToLower(name)
	var tag models.Hashtag
	query := hashtagSelect + ` WHERE h.family_id = ? AND h.name_lower = ?`
	if err := sqlx.Get(db, &tag, query, familyID, lowerName); err == nil {
		return &tag, nil
	} else if err != sql.ErrNoRows {
		return nil, err
	}
	tag = models.Hashtag{FamilyID: familyID, Name: name, CreatedByUserID: &userID}
	if err := createHashtag(db, &tag); err != nil {
		if errors.Is(err, models.ErrDuplicate) {
			if err2 := sqlx.Get(db, &tag, query, familyID, lowerName); err2 != nil {
				return nil, err2
			}
			return &tag, nil
		}
		return nil, err
	}
	return &tag, nil
}

func (r *Repository) ListTagsForPosts(postIDs []int64) (map[int64][]models.Hashtag, error) {
	results := make(map[int64][]models.Hashtag)
	if len(postIDs) == 0 {
		return results, nil
	}
	query, args, err := sqlx.In(`SELECT ph.post_id, h.id, h.family_id, h.name, h.created_at, h.created_by_user_id
		FROM post_hashtags ph
		JOIN hashtags h ON h.id = ph.hashtag_id
		WHERE ph.post_id IN (?)`, postIDs)
	if err != nil {
		return nil, err
	}
	query = r.DB.Rebind(query)
	type row struct {
		PostID          int64     `db:"post_id"`
		ID              int64     `db:"id"`
		FamilyID        int64     `db:"family_id"`
		Name            string    `db:"name"`
		CreatedAt       time.Time `db:"created_at"`
		CreatedByUserID *int64    `db:"created_by_user_id"`
	}
	var rows []row
	if err := r.DB.Select(&rows, query, args...); err != nil {
		return nil, err
	}
	for _, item := range rows {
		results[item.PostID] = append(results[item.PostID], models.Hashtag{
			ID:              item.ID,
			FamilyID:        item.FamilyID,
			Name:            item.Name,
			CreatedAt:       item.CreatedAt,
			CreatedByUserID: item.CreatedByUserID,
		})
	}
	return results, nil
}
