package repositories

import "familyjournal/backend/internal/models"

func (r *Repository) CreateComment(comment *models.Comment) error {
	res, err := r.DB.Exec(`INSERT INTO comments (post_id, user_id, text, created_at, updated_at)
		VALUES (?, ?, ?, NOW(), NOW())`, comment.PostID, comment.UserID, comment.Text)
	if err != nil {
		return err
	}
	id, err := lastInsertID(res)
	if err != nil {
		return err
	}
	return r.loadComment(comment, id)
}

func (r *Repository) UpdateComment(comment *models.Comment, familyID int64, ownerFilter *int64) error {
	query := `UPDATE comments c JOIN posts p ON p.id = c.post_id SET c.text = ?, c.updated_at = NOW() WHERE c.id = ? AND p.family_id = ?`
	args := []interface{}{comment.Text, comment.ID, familyID}
	if ownerFilter != nil {
		query += ` AND c.user_id = ?`
		args = append(args, *ownerFilter)
	}
	res, err := r.DB.Exec(query, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// Nothing changed or not allowed: check visibility.
		var visible int
		check := `SELECT COUNT(*) FROM comments c JOIN posts p ON p.id = c.post_id WHERE c.id = ? AND p.family_id = ?`
		cargs := []interface{}{comment.ID, familyID}
		if ownerFilter != nil {
			check += ` AND c.user_id = ?`
			cargs = append(cargs, *ownerFilter)
		}
		if err := r.DB.Get(&visible, check, cargs...); err != nil {
			return err
		}
		if visible == 0 {
			return models.ErrForbidden
		}
	}
	return r.loadComment(comment, comment.ID)
}

func (r *Repository) DeleteComment(id, familyID int64, ownerFilter *int64) error {
	query := `DELETE c FROM comments c JOIN posts p ON p.id = c.post_id WHERE c.id = ? AND p.family_id = ?`
	args := []interface{}{id, familyID}
	if ownerFilter != nil {
		query += ` AND c.user_id = ?`
		args = append(args, *ownerFilter)
	}
	res, err := r.DB.Exec(query, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return models.ErrForbidden
	}
	return nil
}

func (r *Repository) loadComment(comment *models.Comment, commentID int64) error {
	query := `SELECT c.id, c.post_id, c.user_id, c.text, c.created_at, c.updated_at, u.email AS author_email, u.display_name AS author_name
		FROM comments c
		JOIN users u ON u.id = c.user_id
		WHERE c.id = ?`
	if err := r.DB.Get(comment, query, commentID); err != nil {
		return err
	}
	comment.HydrateUser()
	return nil
}
