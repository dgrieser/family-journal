package services

import (
	"strings"

	"familyjournal/backend/internal/models"
)

func (s *Service) ListAllHashtags(scope AccessScope) ([]models.Hashtag, error) {
	tags, err := s.Hashtags.ListAllHashtags(scope.FamilyID)
	if err != nil {
		return nil, err
	}
	return ensureSlice(tags), nil
}

func (s *Service) CreateHashtag(scope AccessScope, name string) (*models.Hashtag, error) {
	if err := scope.Require(CapJournalWrite); err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	userID := scope.UserID
	tag := &models.Hashtag{FamilyID: scope.FamilyID, Name: name, CreatedByUserID: &userID}
	if err := s.Hashtags.CreateHashtag(tag); err != nil {
		return nil, err
	}
	return tag, nil
}

func (s *Service) UpdateHashtag(scope AccessScope, tag *models.Hashtag) error {
	if err := scope.Require(CapJournalWrite); err != nil {
		return err
	}
	tag.Name = strings.TrimSpace(tag.Name)
	return s.Hashtags.UpdateHashtag(tag, scope.FamilyID, scope.OwnerFilter())
}

func (s *Service) DeleteHashtag(scope AccessScope, id int64) error {
	if err := scope.Require(CapJournalWrite); err != nil {
		return err
	}
	return s.Hashtags.DeleteHashtag(id, scope.FamilyID, scope.OwnerFilter())
}
