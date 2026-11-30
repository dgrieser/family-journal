package services

import "familyjournal/backend/internal/models"

func (s *Service) ListPersons(scope AccessScope, search string, childrenOnly bool, pagination PaginationParams) (PaginatedResponse[models.Person], error) {
	persons, totalItems, err := s.Persons.ListPersonsPaginated(scope.FamilyID, search, childrenOnly, pagination.PageSize, pagination.Offset())
	if err != nil {
		return PaginatedResponse[models.Person]{}, err
	}
	return NewPaginatedResponse(ensureSlice(persons), totalItems, pagination), nil
}

func (s *Service) ListChildren(scope AccessScope) ([]models.Person, error) {
	children, err := s.Persons.ListChildren(scope.FamilyID)
	return ensureSlice(children), err
}

func (s *Service) GetPerson(scope AccessScope, id int64) (*models.Person, error) {
	return s.Persons.GetPerson(id, scope.FamilyID)
}

func (s *Service) CreatePerson(scope AccessScope, name string, description *string, isChild bool) (*models.Person, error) {
	if err := scope.Require(CapJournalWrite); err != nil {
		return nil, err
	}
	person := &models.Person{FamilyID: scope.FamilyID, Name: name, Description: description, IsChild: isChild, CreatedBy: scope.UserID}
	if err := s.Persons.CreatePerson(person); err != nil {
		return nil, err
	}
	return person, nil
}

func (s *Service) UpdatePerson(scope AccessScope, person *models.Person) error {
	if err := scope.Require(CapJournalWrite); err != nil {
		return err
	}
	return s.Persons.UpdatePerson(person, scope.FamilyID, scope.OwnerFilter())
}

func (s *Service) DeletePerson(scope AccessScope, personID int64) error {
	if err := scope.Require(CapJournalWrite); err != nil {
		return err
	}
	return s.Persons.DeletePerson(personID, scope.FamilyID, scope.OwnerFilter())
}
