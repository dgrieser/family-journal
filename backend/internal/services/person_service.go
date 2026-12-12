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
	if isChild && !scope.Can(CapChildWrite) {
		return nil, ErrPermission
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
	// Children own vault data: changing them or the child flag needs child.write.
	existing, err := s.Persons.GetPerson(person.ID, scope.FamilyID)
	if err != nil {
		return err
	}
	if (existing.IsChild || person.IsChild) && !scope.Can(CapChildWrite) {
		return ErrPermission
	}
	return s.Persons.UpdatePerson(person, scope.FamilyID, scope.OwnerFilter())
}

func (s *Service) DeletePerson(scope AccessScope, personID int64) error {
	if err := scope.Require(CapJournalWrite); err != nil {
		return err
	}
	// Deleting a child cascades to its vault data, so it needs child.write.
	existing, err := s.Persons.GetPerson(personID, scope.FamilyID)
	if err != nil {
		return err
	}
	if existing.IsChild && !scope.Can(CapChildWrite) {
		return ErrPermission
	}
	// The repository repeats the check atomically and also refuses persons that
	// still have vault data after the child flag was removed.
	return s.Persons.DeletePerson(personID, scope.FamilyID, scope.OwnerFilter(), scope.Can(CapChildWrite))
}
