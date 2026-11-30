package services

import "familyjournal/backend/internal/models"

func (s *Service) AddComment(scope AccessScope, comment *models.Comment) error {
	if err := scope.Require(CapJournalWrite); err != nil {
		return err
	}
	if _, err := s.Posts.GetPost(comment.PostID, scope.FamilyID); err != nil {
		return err
	}
	comment.UserID = scope.UserID
	return s.Comments.CreateComment(comment)
}

// UpdateComment lets only the author change the text of a comment.
func (s *Service) UpdateComment(scope AccessScope, comment *models.Comment) error {
	if err := scope.Require(CapJournalWrite); err != nil {
		return err
	}
	own := scope.UserID
	return s.Comments.UpdateComment(comment, scope.FamilyID, &own)
}

func (s *Service) DeleteComment(scope AccessScope, commentID int64) error {
	if err := scope.Require(CapJournalWrite); err != nil {
		return err
	}
	return s.Comments.DeleteComment(commentID, scope.FamilyID, scope.OwnerFilter())
}
