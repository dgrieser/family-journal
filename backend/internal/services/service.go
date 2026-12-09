package services

import (
	"errors"
	"regexp"

	"familyjournal/backend/internal/email"
	"familyjournal/backend/internal/models"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrInactiveUser       = errors.New("user is inactive")
	ErrInvalidEmail       = errors.New("invalid email address")
	ErrInvalidPassword    = errors.New("password must be between 6 and 72 characters")
	ErrEmailTaken         = errors.New("email address is already registered")
)

var hashtagRegex = regexp.MustCompile(`#([\pL\d_]+)`)
var mentionRegex = regexp.MustCompile(`@([\pL\d_]+)`)

type UserRepository interface {
	CreateUser(user *models.User) error
	GetUserByEmail(email string) (*models.User, error)
	GetUserByID(id int64) (*models.User, error)
	UpdateUserProfile(id int64, email string) error
	UpdateUserPreferences(id int64, displayName *string, locale string) error
	UpdateUserPassword(id int64, passwordHash string) error
	ListUsers() ([]models.User, error)
	GetAdminEmails() ([]string, error)
	UpdateUserRole(id int64, role string) error
	UpdateUserActive(id int64, active bool) error
	DeleteUser(id int64) error
}

type FamilyRepository interface {
	CreateFamilyWithOwner(name string, ownerID int64) (*models.Family, error)
	GetFamily(id int64) (*models.Family, error)
	UpdateFamily(f *models.Family) error
	GetMembershipByUser(userID int64) (*models.FamilyMember, error)
	GetMember(familyID, memberID int64) (*models.FamilyMember, error)
	ListMembers(familyID int64) ([]models.FamilyMember, error)
	AddMember(familyID, userID int64, role string, relationship *string) error
	UpdateMember(familyID, memberID int64, role string, relationship *string) error
	RemoveMember(familyID, memberID int64) error
	CountOtherActiveOwners(familyID, memberID int64) (int, error)
	CreateInvite(inv *models.FamilyInvite) error
	ListOpenInvites(familyID int64) ([]models.FamilyInvite, error)
	GetInviteByTokenHash(hash string) (*models.FamilyInvite, error)
	DeleteInvite(familyID, inviteID int64) error
	// AcceptInvite adds the user to the family; activate also activates the account in
	// the same transaction (registration with an invitation).
	AcceptInvite(inviteID, familyID, userID int64, role string, relationship *string, activate bool) error
}

type PersonRepository interface {
	CreatePerson(person *models.Person) error
	GetPerson(id, familyID int64) (*models.Person, error)
	UpdatePerson(person *models.Person, familyID int64, ownerFilter *int64) error
	DeletePerson(id, familyID int64, ownerFilter *int64, allowChild bool) error
	ListPersonsPaginated(familyID int64, search string, childrenOnly bool, limit, offset int) ([]models.Person, int, error)
	ListChildren(familyID int64) ([]models.Person, error)
	FindOrCreatePerson(familyID, userID int64, name string) (*models.Person, error)
}

type HashtagRepository interface {
	CreateHashtag(tag *models.Hashtag) error
	ListHashtags(familyID int64) ([]models.Hashtag, error)
	FindOrCreateHashtag(familyID int64, name string, userID int64) (*models.Hashtag, error)
	ListTagsForPosts(postIDs []int64) (map[int64][]models.Hashtag, error)
	ListAllHashtags(familyID int64) ([]models.Hashtag, error)
	UpdateHashtag(tag *models.Hashtag, familyID int64, ownerFilter *int64) error
	DeleteHashtag(id, familyID int64, ownerFilter *int64) error
}

type PostRepository interface {
	DeletePost(id, familyID int64, ownerFilter *int64) error
	GetPost(id, familyID int64) (*models.Post, error)
	ListPostsPaginated(familyID int64, dateFilter DateFilter, hashtags, persons []string, search string, limit, offset int) ([]models.Post, int, error)
	ListPosts(familyID int64, dateFilter DateFilter, hashtags, persons []string, search string, limit, offset int) ([]models.Post, error)
	ListPersonsForPosts(postIDs []int64) (map[int64][]models.Person, error)
	ListCommentsForPosts(postIDs []int64) (map[int64][]models.Comment, error)
	ListAttachmentsForPosts(postIDs []int64) (map[int64][]models.Attachment, error)
	SavePostWithRelations(familyID, ownerID int64, ownerFilter *int64, post *models.Post, tagNames, personNames []string) error
}

type CommentRepository interface {
	CreateComment(comment *models.Comment) error
	UpdateComment(comment *models.Comment, familyID int64, ownerFilter *int64) error
	DeleteComment(id, familyID int64, ownerFilter *int64) error
}

type AttachmentRepository interface {
	CreateAttachment(att *models.Attachment) error
	GetAttachmentByID(id, familyID int64) (*models.Attachment, error)
	DeleteAttachmentByID(id, familyID int64, ownerFilter *int64) error
}

type Service struct {
	Users       UserRepository
	Families    FamilyRepository
	Persons     PersonRepository
	Hashtags    HashtagRepository
	Posts       PostRepository
	Comments    CommentRepository
	Attachments AttachmentRepository
	Email       email.Sender
}

func ensureSlice[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

func New(users UserRepository, families FamilyRepository, persons PersonRepository, hashtags HashtagRepository, posts PostRepository, comments CommentRepository, attachments AttachmentRepository, emailSender email.Sender) *Service {
	return &Service{
		Users:       users,
		Families:    families,
		Persons:     persons,
		Hashtags:    hashtags,
		Posts:       posts,
		Comments:    comments,
		Attachments: attachments,
		Email:       emailSender,
	}
}
