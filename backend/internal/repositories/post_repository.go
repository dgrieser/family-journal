package repositories

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/services"

	"github.com/jmoiron/sqlx"
)

var errPostNotFoundOrForbidden = fmt.Errorf("post not found or access denied")

func (r *Repository) SavePostWithRelations(familyID, ownerID int64, ownerFilter *int64, post *models.Post, tagNames, personNames []string) (err error) {
	tx, err := r.DB.Beginx()
	if err != nil {
		return err
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
		if err != nil {
			_ = tx.Rollback()
			return
		}
		if commitErr := tx.Commit(); commitErr != nil {
			err = commitErr
		}
	}()

	if post.ID == 0 {
		post.UserID = ownerID
		post.FamilyID = familyID
		query := `INSERT INTO posts (family_id, user_id, date, text, created_at, updated_at)
			VALUES (?, ?, ?, ?, NOW(), NOW())`
		res, execErr := tx.Exec(query, familyID, post.UserID, post.Date, post.Text)
		if execErr != nil {
			return execErr
		}
		id, err := lastInsertID(res)
		if err != nil {
			return err
		}
		post.ID = id
	} else {
		post.UserID = ownerID
		post.FamilyID = familyID
		query := `UPDATE posts SET text = ?, date = ?, updated_at = NOW() WHERE id = ? AND family_id = ?`
		args := []interface{}{post.Text, post.Date, post.ID, familyID}
		if ownerFilter != nil {
			query += ` AND user_id = ?`
			args = append(args, *ownerFilter)
		}
		res, execErr := tx.Exec(query, args...)
		if execErr != nil {
			return execErr
		}
		rowsAffected, rowsErr := res.RowsAffected()
		if rowsErr != nil {
			return rowsErr
		}
		if rowsAffected == 0 {
			// MySQL reports 0 rows when nothing changed; check that the row is visible.
			checkQuery := `SELECT COUNT(*) FROM posts WHERE id = ? AND family_id = ?`
			checkArgs := []interface{}{post.ID, familyID}
			if ownerFilter != nil {
				checkQuery += ` AND user_id = ?`
				checkArgs = append(checkArgs, *ownerFilter)
			}
			var visible int
			if err := tx.Get(&visible, checkQuery, checkArgs...); err != nil {
				return err
			}
			if visible == 0 {
				return errPostNotFoundOrForbidden
			}
		}
	}

	var tagModels []models.Hashtag
	for _, tag := range tagNames {
		model, execErr := findOrCreateHashtag(tx, familyID, tag, ownerID)
		if execErr != nil {
			return execErr
		}
		tagModels = append(tagModels, *model)
	}

	var personModels []models.Person
	for _, name := range personNames {
		model, execErr := findOrCreatePersonTx(tx, familyID, ownerID, name)
		if execErr != nil {
			return execErr
		}
		personModels = append(personModels, *model)
	}

	if execErr := replacePostTagsTx(tx, post.ID, tagModels); execErr != nil {
		return execErr
	}
	if execErr := replacePostMentionsTx(tx, post.ID, personModels); execErr != nil {
		return execErr
	}
	return nil
}

func (r *Repository) DeletePost(id, familyID int64, ownerFilter *int64) error {
	query := `DELETE FROM posts WHERE id = ? AND family_id = ?`
	args := []interface{}{id, familyID}
	if ownerFilter != nil {
		query += ` AND user_id = ?`
		args = append(args, *ownerFilter)
	}
	res, err := r.DB.Exec(query, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return models.ErrForbidden
	}
	return nil
}

func (r *Repository) GetPost(id, familyID int64) (*models.Post, error) {
	var post models.Post
	query := `SELECT p.id, p.family_id, p.user_id, p.date, p.text, p.created_at, p.updated_at, u.email AS author_email, u.display_name AS author_name FROM posts p JOIN users u ON u.id = p.user_id WHERE p.id = ? AND p.family_id = ?`
	if err := r.DB.Get(&post, query, id, familyID); err != nil {
		return nil, err
	}
	post.HydrateUser()
	return &post, nil
}

func (r *Repository) ListPosts(familyID int64, dateFilter services.DateFilter, hashtags, persons []string, search string, limit, offset int) ([]models.Post, error) {
	return r.listPosts(r.DB, familyID, dateFilter, hashtags, persons, search, limit, offset)
}

func (r *Repository) ListPostsPaginated(familyID int64, dateFilter services.DateFilter, hashtags, persons []string, search string, limit, offset int) ([]models.Post, int, error) {
	tx, err := r.beginReadSnapshotTx()
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()

	total, err := r.countPosts(tx, familyID, dateFilter, hashtags, persons, search)
	if err != nil {
		return nil, 0, err
	}
	if total == 0 {
		if err := tx.Commit(); err != nil {
			return nil, 0, err
		}
		return []models.Post{}, 0, nil
	}
	posts, err := r.listPosts(tx, familyID, dateFilter, hashtags, persons, search, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, err
	}
	return posts, total, nil
}

func (r *Repository) CountPosts(familyID int64, dateFilter services.DateFilter, hashtags, persons []string, search string) (int, error) {
	return r.countPosts(r.DB, familyID, dateFilter, hashtags, persons, search)
}

const postJoins = `LEFT JOIN post_hashtags ph ON ph.post_id = p.id
		LEFT JOIN hashtags h ON h.id = ph.hashtag_id
		LEFT JOIN mentions m ON m.post_id = p.id
		LEFT JOIN persons pe ON pe.id = m.person_id`

func buildPostListQuery(familyID int64, dateFilter services.DateFilter, hashtags, persons []string, search string) (string, []interface{}) {
	where, args := buildPostWhereClause(familyID, dateFilter, hashtags, persons, search)
	return `SELECT DISTINCT p.id, p.family_id, p.user_id, p.date, p.text, p.created_at, p.updated_at, u.email AS author_email, u.display_name AS author_name
		FROM posts p
		JOIN users u ON u.id = p.user_id
		` + postJoins + `
		` + where, args
}

func buildPostCountQuery(familyID int64, dateFilter services.DateFilter, hashtags, persons []string, search string) (string, []interface{}) {
	where, args := buildPostWhereClause(familyID, dateFilter, hashtags, persons, search)
	return `SELECT COUNT(DISTINCT p.id)
		FROM posts p
		` + postJoins + `
		` + where, args
}

func buildPostWhereClause(familyID int64, dateFilter services.DateFilter, hashtags, persons []string, search string) (string, []interface{}) {
	where := `WHERE p.family_id = ?`
	args := []interface{}{familyID}
	if dateFilter.Start != nil && dateFilter.End != nil && dateFilter.Start.Equal(*dateFilter.End) {
		where += ` AND p.date >= ? AND p.date < ?`
		args = append(args, dateFilter.Start.Format("2006-01-02"), dateFilter.Start.AddDate(0, 0, 1).Format("2006-01-02"))
	} else if dateFilter.Start != nil && dateFilter.End != nil {
		where += ` AND p.date >= ? AND p.date < ?`
		args = append(args, dateFilter.Start.Format("2006-01-02"), dateFilter.End.AddDate(0, 0, 1).Format("2006-01-02"))
	} else if dateFilter.Start != nil {
		where += ` AND p.date >= ?`
		args = append(args, dateFilter.Start.Format("2006-01-02"))
	} else if dateFilter.End != nil {
		where += ` AND p.date < ?`
		args = append(args, dateFilter.End.AddDate(0, 0, 1).Format("2006-01-02"))
	}
	if len(hashtags) > 0 {
		placeholders := strings.Repeat("?,", len(hashtags))
		placeholders = strings.TrimSuffix(placeholders, ",")
		where += fmt.Sprintf(" AND h.name_lower IN (%s)", placeholders)
		for _, tag := range hashtags {
			args = append(args, strings.ToLower(tag))
		}
	}
	if len(persons) > 0 {
		placeholders := strings.Repeat("?,", len(persons))
		placeholders = strings.TrimSuffix(placeholders, ",")
		where += fmt.Sprintf(" AND pe.name IN (%s)", placeholders)
		for _, person := range persons {
			args = append(args, person)
		}
	}
	if search != "" {
		where += " AND p.text LIKE ?"
		args = append(args, "%"+search+"%")
	}
	return where, args
}

func (r *Repository) listPosts(queryer sqlx.Ext, familyID int64, dateFilter services.DateFilter, hashtags, persons []string, search string, limit, offset int) ([]models.Post, error) {
	base, args := buildPostListQuery(familyID, dateFilter, hashtags, persons, search)
	base += " ORDER BY p.date DESC, p.created_at DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var posts []models.Post
	if err := sqlx.Select(queryer, &posts, base, args...); err != nil {
		return nil, err
	}
	for i := range posts {
		posts[i].HydrateUser()
	}
	return posts, nil
}

func (r *Repository) countPosts(queryer sqlx.Queryer, familyID int64, dateFilter services.DateFilter, hashtags, persons []string, search string) (int, error) {
	query, args := buildPostCountQuery(familyID, dateFilter, hashtags, persons, search)
	var total int
	if err := sqlx.Get(queryer, &total, query, args...); err != nil {
		return 0, err
	}
	return total, nil
}

func (r *Repository) ReplacePostTags(postID int64, tags []models.Hashtag) error {
	if _, err := r.DB.Exec(`DELETE FROM post_hashtags WHERE post_id = ?`, postID); err != nil {
		return err
	}
	for _, tag := range tags {
		if _, err := r.DB.Exec(`INSERT INTO post_hashtags (post_id, hashtag_id) VALUES (?, ?)`, postID, tag.ID); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) ReplacePostMentions(postID int64, persons []models.Person) error {
	if _, err := r.DB.Exec(`DELETE FROM mentions WHERE post_id = ?`, postID); err != nil {
		return err
	}
	for _, person := range persons {
		if _, err := r.DB.Exec(`INSERT INTO mentions (post_id, person_id) VALUES (?, ?)`, postID, person.ID); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) ListPostComments(postID int64) ([]models.Comment, error) {
	var comments []models.Comment
	query := `SELECT c.id, c.post_id, c.user_id, c.text, c.created_at, c.updated_at, u.email AS author_email
		FROM comments c JOIN users u ON u.id = c.user_id WHERE c.post_id = ? ORDER BY c.created_at ASC`
	if err := r.DB.Select(&comments, query, postID); err != nil {
		return nil, err
	}
	for i := range comments {
		comments[i].HydrateUser()
	}
	return comments, nil
}

func (r *Repository) ListPostTags(postID int64) ([]models.Hashtag, error) {
	var tags []models.Hashtag
	query := `SELECT h.id, h.name, h.created_at FROM hashtags h
		JOIN post_hashtags ph ON ph.hashtag_id = h.id WHERE ph.post_id = ?`
	if err := r.DB.Select(&tags, query, postID); err != nil {
		return nil, err
	}
	return tags, nil
}

func (r *Repository) ListPostPersons(postID int64) ([]models.Person, error) {
	var persons []models.Person
	query := `SELECT p.id, p.name, p.description, p.created_by_user_id, p.created_at, p.updated_at FROM persons p
		JOIN mentions m ON m.person_id = p.id WHERE m.post_id = ?`
	if err := r.DB.Select(&persons, query, postID); err != nil {
		return nil, err
	}
	return persons, nil
}

func (r *Repository) ListPostAttachments(postID int64) ([]models.Attachment, error) {
	var attachments []models.Attachment
	query := `SELECT id, post_id, file_name, file_type, file_size, created_at FROM attachments WHERE post_id = ?`
	if err := r.DB.Select(&attachments, query, postID); err != nil {
		return nil, err
	}
	return attachments, nil
}

func (r *Repository) ListPersonsForPosts(postIDs []int64) (map[int64][]models.Person, error) {
	results := make(map[int64][]models.Person)
	if len(postIDs) == 0 {
		return results, nil
	}
	query, args, err := sqlx.In(`SELECT m.post_id, p.id, p.family_id, p.is_child, p.name, p.description, p.created_by_user_id, p.created_at, p.updated_at
		FROM mentions m
		JOIN persons p ON p.id = m.person_id
		WHERE m.post_id IN (?)`, postIDs)
	if err != nil {
		return nil, err
	}
	query = r.DB.Rebind(query)
	type row struct {
		PostID      int64     `db:"post_id"`
		ID          int64     `db:"id"`
		FamilyID    int64     `db:"family_id"`
		IsChild     bool      `db:"is_child"`
		Name        string    `db:"name"`
		Description *string   `db:"description"`
		CreatedBy   int64     `db:"created_by_user_id"`
		CreatedAt   time.Time `db:"created_at"`
		UpdatedAt   time.Time `db:"updated_at"`
	}
	var rows []row
	if err := r.DB.Select(&rows, query, args...); err != nil {
		return nil, err
	}
	for _, item := range rows {
		results[item.PostID] = append(results[item.PostID], models.Person{
			ID:          item.ID,
			FamilyID:    item.FamilyID,
			IsChild:     item.IsChild,
			Name:        item.Name,
			Description: item.Description,
			CreatedBy:   item.CreatedBy,
			CreatedAt:   item.CreatedAt,
			UpdatedAt:   item.UpdatedAt,
		})
	}
	return results, nil
}

func (r *Repository) ListCommentsForPosts(postIDs []int64) (map[int64][]models.Comment, error) {
	results := make(map[int64][]models.Comment)
	if len(postIDs) == 0 {
		return results, nil
	}
	query, args, err := sqlx.In(`SELECT c.post_id, c.id, c.user_id, c.text, c.created_at, c.updated_at, u.email AS author_email, u.display_name AS author_name
		FROM comments c
		JOIN users u ON u.id = c.user_id
		WHERE c.post_id IN (?)
		ORDER BY c.created_at ASC`, postIDs)
	if err != nil {
		return nil, err
	}
	query = r.DB.Rebind(query)
	type row struct {
		PostID      int64     `db:"post_id"`
		ID          int64     `db:"id"`
		UserID      int64     `db:"user_id"`
		Text        string    `db:"text"`
		CreatedAt   time.Time `db:"created_at"`
		UpdatedAt   time.Time `db:"updated_at"`
		AuthorEmail string    `db:"author_email"`
		AuthorName  *string   `db:"author_name"`
	}
	var rows []row
	if err := r.DB.Select(&rows, query, args...); err != nil {
		return nil, err
	}
	for _, item := range rows {
		comment := models.Comment{
			ID:          item.ID,
			PostID:      item.PostID,
			UserID:      item.UserID,
			Text:        item.Text,
			CreatedAt:   item.CreatedAt,
			UpdatedAt:   item.UpdatedAt,
			AuthorEmail: item.AuthorEmail,
			AuthorName:  item.AuthorName,
		}
		comment.HydrateUser()
		results[item.PostID] = append(results[item.PostID], comment)
	}
	return results, nil
}

func (r *Repository) ListAttachmentsForPosts(postIDs []int64) (map[int64][]models.Attachment, error) {
	results := make(map[int64][]models.Attachment)
	if len(postIDs) == 0 {
		return results, nil
	}
	query, args, err := sqlx.In(`SELECT post_id, id, file_name, file_type, file_size, created_at
		FROM attachments WHERE post_id IN (?)`, postIDs)
	if err != nil {
		return nil, err
	}
	query = r.DB.Rebind(query)
	type row struct {
		PostID    int64     `db:"post_id"`
		ID        int64     `db:"id"`
		FileName  string    `db:"file_name"`
		FileType  string    `db:"file_type"`
		FileSize  int64     `db:"file_size"`
		CreatedAt time.Time `db:"created_at"`
	}
	var rows []row
	if err := r.DB.Select(&rows, query, args...); err != nil {
		return nil, err
	}
	for _, item := range rows {
		results[item.PostID] = append(results[item.PostID], models.Attachment{
			ID:        item.ID,
			PostID:    item.PostID,
			FileName:  item.FileName,
			FileType:  item.FileType,
			FileSize:  item.FileSize,
			CreatedAt: item.CreatedAt,
		})
	}
	return results, nil
}

func findOrCreatePersonTx(tx *sqlx.Tx, familyID, userID int64, name string) (*models.Person, error) {
	var person models.Person
	if err := tx.Get(&person, `SELECT id, family_id, is_child, name, description, created_by_user_id, created_at, updated_at
		FROM persons WHERE family_id = ? AND name = ?`, familyID, name); err == nil {
		return &person, nil
	} else if err != sql.ErrNoRows {
		return nil, err
	}
	person = models.Person{FamilyID: familyID, Name: name, CreatedBy: userID}
	res, err := tx.Exec(`INSERT INTO persons (family_id, name, description, created_by_user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, NOW(), NOW())`, familyID, person.Name, person.Description, person.CreatedBy)
	if err != nil {
		return nil, err
	}
	id, err := lastInsertID(res)
	if err != nil {
		return nil, err
	}
	if err := tx.Get(&person, `SELECT id, family_id, is_child, name, description, created_by_user_id, created_at, updated_at
		FROM persons WHERE id = ?`, id); err != nil {
		return nil, err
	}
	return &person, nil
}

func replacePostTagsTx(tx *sqlx.Tx, postID int64, tags []models.Hashtag) error {
	if _, err := tx.Exec(`DELETE FROM post_hashtags WHERE post_id = ?`, postID); err != nil {
		return err
	}
	for _, tag := range tags {
		if _, err := tx.Exec(`INSERT INTO post_hashtags (post_id, hashtag_id) VALUES (?, ?)`, postID, tag.ID); err != nil {
			return err
		}
	}
	return nil
}

func replacePostMentionsTx(tx *sqlx.Tx, postID int64, persons []models.Person) error {
	if _, err := tx.Exec(`DELETE FROM mentions WHERE post_id = ?`, postID); err != nil {
		return err
	}
	for _, person := range persons {
		if _, err := tx.Exec(`INSERT INTO mentions (post_id, person_id) VALUES (?, ?)`, postID, person.ID); err != nil {
			return err
		}
	}
	return nil
}
