package models

import "time"

type Attachment struct {
	ID     int64 `db:"id" json:"id"`
	PostID int64 `db:"post_id" json:"post_id"`
	// UploadedByUserID is the member who uploaded the file. NULL for attachments from
	// before migration 062 and after the uploader's account was deleted.
	UploadedByUserID *int64    `db:"uploaded_by_user_id" json:"uploaded_by_user_id,omitempty"`
	FileName         string    `db:"file_name" json:"file_name"`
	FileType         string    `db:"file_type" json:"file_type"`
	FileSize         int64     `db:"file_size" json:"file_size"`
	CreatedAt        time.Time `db:"created_at" json:"created_at"`
}
