package tests

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"familyjournal/backend/internal/email"
	"familyjournal/backend/internal/handlers"
	"familyjournal/backend/internal/middleware"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/session"
)

type fakeRepo struct {
	users           map[string]*models.User
	tagsCreated     []string
	personsCreated  []string
	postToReturn    *models.Post
	attachmentByID  *models.Attachment
	personsToList   []models.Person
	deletedPostID   int64
	deletedUserID   int64
	deletedFamilyID int64
	ownerFilterNil  bool
	totalPosts      int
	totalPersons    int
	listPostsArgs   struct {
		date     services.DateFilter
		hashtags []string
		persons  []string
		search   string
		limit    int
		offset   int
	}
	listPersonsArgs struct {
		search string
		limit  int
		offset int
	}
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{users: map[string]*models.User{}}
}

// ownerScope is the scope of user 1, owner of family 1.
func ownerScope() services.AccessScope {
	return services.AccessScope{UserID: 1, Role: models.RoleUser, FamilyID: 1, MemberRole: models.MemberOwner}
}

// caregiverScope is the scope of user 1, caregiver in family 1 (edits only own items).
func caregiverScope() services.AccessScope {
	return services.AccessScope{UserID: 1, Role: models.RoleUser, FamilyID: 1, MemberRole: models.MemberCaregiver}
}

// withScope stores scope for handlers mounted without RequireAuth.
func withScope(scope services.AccessScope) fiber.Handler {
	return func(c *fiber.Ctx) error {
		middleware.SetScope(c, scope)
		return c.Next()
	}
}

func (f *fakeRepo) CreateUser(user *models.User) error {
	user.ID = int64(len(f.users) + 1)
	f.users[user.Email] = user
	return nil
}

func (f *fakeRepo) GetUserByEmail(email string) (*models.User, error) {
	user, ok := f.users[email]
	if !ok {
		return nil, sql.ErrNoRows
	}
	return user, nil
}

func (f *fakeRepo) GetUserByID(id int64) (*models.User, error) {
	for _, user := range f.users {
		if user.ID == id {
			return user, nil
		}
	}
	return nil, fiber.ErrNotFound
}

func (f *fakeRepo) UpdateUserProfile(id int64, email string) error         { return nil }
func (f *fakeRepo) UpdateUserPassword(id int64, passwordHash string) error { return nil }
func (f *fakeRepo) UpdateUserPreferences(id int64, displayName *string, locale string) error {
	return nil
}
func (f *fakeRepo) ListUsers() ([]models.User, error)            { return nil, nil }
func (f *fakeRepo) GetAdminEmails() ([]string, error)            { return nil, nil }
func (f *fakeRepo) UpdateUserRole(id int64, role string) error   { return nil }
func (f *fakeRepo) DeleteUser(id int64) error                    { return nil }
func (f *fakeRepo) UpdateUserActive(id int64, active bool) error { return nil }

// FamilyRepository: every user belongs to family 1 as owner.
func (f *fakeRepo) CreateFamilyWithOwner(name string, ownerID int64) (*models.Family, error) {
	return &models.Family{ID: 1, Name: name}, nil
}
func (f *fakeRepo) GetFamily(id int64) (*models.Family, error) {
	return &models.Family{ID: id, Name: "Test", Timezone: "Europe/Berlin"}, nil
}
func (f *fakeRepo) UpdateFamily(family *models.Family) error { return nil }
func (f *fakeRepo) GetMembershipByUser(userID int64) (*models.FamilyMember, error) {
	return &models.FamilyMember{ID: userID, FamilyID: 1, UserID: userID, Role: models.MemberOwner}, nil
}
func (f *fakeRepo) GetMember(familyID, memberID int64) (*models.FamilyMember, error) {
	return nil, sql.ErrNoRows
}
func (f *fakeRepo) ListMembers(familyID int64) ([]models.FamilyMember, error) { return nil, nil }
func (f *fakeRepo) AddMember(familyID, userID int64, role string, relationship *string) error {
	return nil
}
func (f *fakeRepo) UpdateMember(familyID, memberID int64, role string, relationship *string) error {
	return nil
}
func (f *fakeRepo) RemoveMember(familyID, memberID int64) error                  { return nil }
func (f *fakeRepo) CountOtherActiveOwners(familyID, memberID int64) (int, error) { return 0, nil }
func (f *fakeRepo) CreateInvite(inv *models.FamilyInvite) error                  { return nil }
func (f *fakeRepo) ListOpenInvites(familyID int64) ([]models.FamilyInvite, error) {
	return nil, nil
}
func (f *fakeRepo) GetInviteByTokenHash(hash string) (*models.FamilyInvite, error) {
	return nil, sql.ErrNoRows
}
func (f *fakeRepo) DeleteInvite(familyID, inviteID int64) error { return nil }
func (f *fakeRepo) AcceptInvite(inviteID, familyID, userID int64, role string, relationship *string, activate bool) error {
	return nil
}

// PersonRepository
func (f *fakeRepo) CreatePerson(person *models.Person) error { return nil }
func (f *fakeRepo) GetPerson(id, familyID int64) (*models.Person, error) {
	return &models.Person{ID: id}, nil
}
func (f *fakeRepo) UpdatePerson(person *models.Person, familyID int64, ownerFilter *int64) error {
	return nil
}
func (f *fakeRepo) DeletePerson(id, familyID int64, ownerFilter *int64, allowChild bool) error {
	return nil
}
func (f *fakeRepo) ListPersonsPaginated(familyID int64, search string, childrenOnly bool, limit, offset int) ([]models.Person, int, error) {
	f.listPersonsArgs.search = search
	f.listPersonsArgs.limit = limit
	f.listPersonsArgs.offset = offset
	return f.personsToList, f.totalPersons, nil
}
func (f *fakeRepo) ListChildren(familyID int64) ([]models.Person, error) { return nil, nil }
func (f *fakeRepo) FindOrCreatePerson(familyID, userID int64, name string) (*models.Person, error) {
	f.personsCreated = append(f.personsCreated, name)
	return &models.Person{ID: int64(len(f.personsCreated)), Name: name}, nil
}

// HashtagRepository
func (f *fakeRepo) CreateHashtag(tag *models.Hashtag) error                  { return nil }
func (f *fakeRepo) ListHashtags(familyID int64) ([]models.Hashtag, error)    { return nil, nil }
func (f *fakeRepo) ListAllHashtags(familyID int64) ([]models.Hashtag, error) { return nil, nil }
func (f *fakeRepo) FindOrCreateHashtag(familyID int64, name string, userID int64) (*models.Hashtag, error) {
	f.tagsCreated = append(f.tagsCreated, name)
	return &models.Hashtag{ID: int64(len(f.tagsCreated)), Name: name}, nil
}
func (f *fakeRepo) UpdateHashtag(tag *models.Hashtag, familyID int64, ownerFilter *int64) error {
	return nil
}
func (f *fakeRepo) DeleteHashtag(id, familyID int64, ownerFilter *int64) error { return nil }
func (f *fakeRepo) ListTagsForPosts(postIDs []int64) (map[int64][]models.Hashtag, error) {
	return map[int64][]models.Hashtag{}, nil
}

// PostRepository
func (f *fakeRepo) DeletePost(id, familyID int64, ownerFilter *int64) error {
	f.deletedPostID = id
	f.deletedFamilyID = familyID
	f.ownerFilterNil = ownerFilter == nil
	if ownerFilter != nil {
		f.deletedUserID = *ownerFilter
	}
	return nil
}
func (f *fakeRepo) GetPost(id, familyID int64) (*models.Post, error) {
	if f.postToReturn != nil {
		return f.postToReturn, nil
	}
	return &models.Post{ID: id, FamilyID: familyID}, nil
}
func (f *fakeRepo) ListPosts(familyID int64, dateFilter services.DateFilter, hashtags, persons []string, search string, limit, offset int) ([]models.Post, error) {
	f.listPostsArgs.date = dateFilter
	f.listPostsArgs.hashtags = hashtags
	f.listPostsArgs.persons = persons
	f.listPostsArgs.search = search
	f.listPostsArgs.limit = limit
	f.listPostsArgs.offset = offset
	return nil, nil
}
func (f *fakeRepo) ListPostsPaginated(familyID int64, dateFilter services.DateFilter, hashtags, persons []string, search string, limit, offset int) ([]models.Post, int, error) {
	posts, err := f.ListPosts(familyID, dateFilter, hashtags, persons, search, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	return posts, f.totalPosts, nil
}
func (f *fakeRepo) ListPersonsForPosts(postIDs []int64) (map[int64][]models.Person, error) {
	return map[int64][]models.Person{}, nil
}
func (f *fakeRepo) ListCommentsForPosts(postIDs []int64) (map[int64][]models.Comment, error) {
	return map[int64][]models.Comment{}, nil
}
func (f *fakeRepo) ListAttachmentsForPosts(postIDs []int64) (map[int64][]models.Attachment, error) {
	result := map[int64][]models.Attachment{}
	if f.postToReturn == nil {
		return result, nil
	}
	for _, postID := range postIDs {
		if postID == f.postToReturn.ID {
			result[postID] = f.postToReturn.Attachments
		}
	}
	return result, nil
}
func (f *fakeRepo) SavePostWithRelations(familyID, ownerID int64, ownerFilter *int64, post *models.Post, tagNames, personNames []string) error {
	f.tagsCreated = append(f.tagsCreated, tagNames...)
	f.personsCreated = append(f.personsCreated, personNames...)
	if post.ID == 0 {
		post.ID = 1
	}
	return nil
}

// CommentRepository
func (f *fakeRepo) CreateComment(comment *models.Comment) error { return nil }
func (f *fakeRepo) UpdateComment(comment *models.Comment, familyID int64, ownerFilter *int64) error {
	return nil
}
func (f *fakeRepo) DeleteComment(id, familyID int64, ownerFilter *int64) error { return nil }

// AttachmentRepository
func (f *fakeRepo) CreateAttachment(att *models.Attachment) error { return nil }
func (f *fakeRepo) GetAttachmentByID(id, familyID int64) (*models.Attachment, error) {
	if f.attachmentByID != nil {
		return f.attachmentByID, nil
	}
	return nil, sql.ErrNoRows
}

func (f *fakeRepo) DeleteAttachmentByID(id, familyID int64, ownerFilter *int64) error { return nil }

func TestJSONErrorHandlerReturnsErrorObject(t *testing.T) {
	app := fiber.New(fiber.Config{ErrorHandler: handlers.JSONErrorHandler})
	app.Get("/bad", func(c *fiber.Ctx) error {
		return fiber.NewError(fiber.StatusBadRequest, "cannot parse json")
	})

	req := httptest.NewRequest(http.MethodGet, "/bad", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}

	var got map[string]string
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("expected json error response, got %q: %v", string(body), err)
	}
	if got["error"] != "cannot parse json" {
		t.Fatalf("expected error message, got %#v", got)
	}
}

func TestJSONErrorHandlerMasksInternalErrors(t *testing.T) {
	app := fiber.New(fiber.Config{ErrorHandler: handlers.JSONErrorHandler})
	app.Get("/explode", func(c *fiber.Ctx) error {
		return errors.New("db connection failed: password=super-secret")
	})

	req := httptest.NewRequest(http.MethodGet, "/explode", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected status 500, got %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}

	var got map[string]string
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("expected json error response, got %q: %v", string(body), err)
	}
	if got["error"] != "internal server error" {
		t.Fatalf("expected masked error message, got %#v", got)
	}
}

func TestJSONErrorHandlerMasksFiberServerErrors(t *testing.T) {
	app := fiber.New(fiber.Config{ErrorHandler: handlers.JSONErrorHandler})
	app.Get("/panic", func(c *fiber.Ctx) error {
		return fiber.NewError(fiber.StatusInternalServerError, "sql query failed: select * from users")
	})

	req := httptest.NewRequest(http.MethodGet, "/panic", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected status 500, got %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}

	var got map[string]string
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("expected json error response, got %q: %v", string(body), err)
	}
	if got["error"] != "internal server error" {
		t.Fatalf("expected masked fiber server error message, got %#v", got)
	}
}

func TestJSONErrorHandlerUsesStatusTextForClientErrorsWithoutMessage(t *testing.T) {
	app := fiber.New(fiber.Config{ErrorHandler: handlers.JSONErrorHandler})
	app.Get("/missing", func(c *fiber.Ctx) error {
		return &fiber.Error{Code: fiber.StatusNotFound}
	})

	req := httptest.NewRequest(http.MethodGet, "/missing", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected status 404, got %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}

	var got map[string]string
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("expected json error response, got %q: %v", string(body), err)
	}
	if got["error"] != "Not Found" {
		t.Fatalf("expected status text error message, got %#v", got)
	}
}

func newAuthTestApp() (*fiber.App, *fakeRepo) {
	repo := newFakeRepo()
	service := services.New(repo, repo, repo, repo, repo, repo, repo, email.New(email.Config{}))
	store := session.New()
	app := fiber.New(fiber.Config{ErrorHandler: handlers.JSONErrorHandler})
	h := &handlers.AuthHandler{Service: service, Store: store}
	app.Post("/register", h.Register)
	app.Post("/login", h.Login)
	app.Get("/profile", middleware.RequireAuth(store, service), h.Profile)
	return app, repo
}

func TestRegisterLoginSession(t *testing.T) {
	app, repo := newAuthTestApp()

	payload, err := json.Marshal(map[string]string{"email": "test@example.com", "password": "secret"})
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/register", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("register failed: %v", err)
	}
	registerCookie := resp.Header.Get("Set-Cookie")
	if registerCookie != "" {
		t.Fatalf("did not expect session cookie on register")
	}

	profileReq := httptest.NewRequest(http.MethodGet, "/profile", nil)
	profileResp, err := app.Test(profileReq)
	if err != nil || profileResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected unauthorized profile right after register: %v", err)
	}

	// Newly registered users are inactive; login must fail until activated.
	req = httptest.NewRequest(http.MethodPost, "/login", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	resp, err = app.Test(req)
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected login to fail for inactive user, got status %d err %v", resp.StatusCode, err)
	}

	// Simulate admin activation by flipping IsActive in the fake repo.
	user := repo.users["test@example.com"]
	user.IsActive = true

	req = httptest.NewRequest(http.MethodPost, "/login", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	resp, err = app.Test(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("login failed after activation: %v", err)
	}
	cookie := resp.Header.Get("Set-Cookie")
	if cookie == "" {
		t.Fatalf("expected session cookie")
	}

	profileReq = httptest.NewRequest(http.MethodGet, "/profile", nil)
	profileReq.Header.Set("Cookie", cookie)
	profileResp, err = app.Test(profileReq)
	if err != nil || profileResp.StatusCode != http.StatusOK {
		t.Fatalf("profile failed right after login: %v", err)
	}
}

func TestRegisterRejectsInvalidEmail(t *testing.T) {
	app, _ := newAuthTestApp()

	payload, err := json.Marshal(map[string]string{"email": "not-an-email", "password": "secret"})
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/register", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("register request failed: %v", err)
	}
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}

	var got map[string]string
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("expected json error response, got %q: %v", string(body), err)
	}
	if got["error"] != services.ErrInvalidEmail.Error() {
		t.Fatalf("expected %q, got %#v", services.ErrInvalidEmail.Error(), got)
	}
}

func TestCreatePostParsesTagsAndPersons(t *testing.T) {
	repo := newFakeRepo()
	service := services.New(repo, repo, repo, repo, repo, repo, repo, email.New(email.Config{}))
	post := &models.Post{UserID: 1, Date: time.Now(), Text: "Today #Care with @Lena"}
	if err := service.CreateOrUpdatePost(ownerScope(), post); err != nil {
		t.Fatalf("create post: %v", err)
	}
	if len(repo.tagsCreated) != 1 || repo.tagsCreated[0] != "Care" {
		t.Fatalf("expected hashtag creation")
	}
	if len(repo.personsCreated) != 1 || repo.personsCreated[0] != "Lena" {
		t.Fatalf("expected person creation")
	}
}

func TestListPostsFilters(t *testing.T) {
	repo := newFakeRepo()
	repo.totalPosts = 42
	service := services.New(repo, repo, repo, repo, repo, repo, repo, email.New(email.Config{}))
	store := session.New()
	app := fiber.New()
	postsHandler := &handlers.PostsHandler{Service: service, Store: store}
	app.Use(withScope(ownerScope()))
	app.Get("/posts", postsHandler.List)

	date := time.Now().Format("2006-01-02")
	req := httptest.NewRequest(http.MethodGet, "/posts?date="+date+"&hashtags=care,food&persons=Lena&search=note&page=2&pageSize=10", nil)
	resp, err := app.Test(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("list posts failed: %v", err)
	}
	body, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		t.Fatalf("read list posts response: %v", readErr)
	}
	var got struct {
		Items      []models.Post           `json:"items"`
		Pagination services.PaginationMeta `json:"pagination"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode paginated response: %v", err)
	}
	if len(got.Items) != 0 {
		t.Fatalf("expected no posts, got %#v", got.Items)
	}
	if got.Pagination.Page != 2 || got.Pagination.PageSize != 10 || got.Pagination.TotalItems != 42 || got.Pagination.TotalPages != 5 {
		t.Fatalf("unexpected pagination: %#v", got.Pagination)
	}
	if repo.listPostsArgs.search != "note" {
		t.Fatalf("expected search param")
	}
	if len(repo.listPostsArgs.hashtags) != 2 {
		t.Fatalf("expected hashtags")
	}
	if len(repo.listPostsArgs.persons) != 1 {
		t.Fatalf("expected persons")
	}
	if repo.listPostsArgs.limit != 10 || repo.listPostsArgs.offset != 10 {
		t.Fatalf("expected limit/offset 10/10, got %d/%d", repo.listPostsArgs.limit, repo.listPostsArgs.offset)
	}
}

func TestListPersonsFilters(t *testing.T) {
	repo := newFakeRepo()
	repo.totalPersons = 3
	repo.personsToList = []models.Person{{ID: 1, Name: "Lena"}}
	service := services.New(repo, repo, repo, repo, repo, repo, repo, email.New(email.Config{}))
	store := session.New()
	app := fiber.New()
	personsHandler := &handlers.PersonsHandler{Service: service, Store: store}
	app.Use(withScope(ownerScope()))
	app.Get("/persons", personsHandler.List)

	req := httptest.NewRequest(http.MethodGet, "/persons?search=len&page=2&pageSize=1", nil)
	resp, err := app.Test(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("list persons failed: %v", err)
	}
	body, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		t.Fatalf("read list persons response: %v", readErr)
	}
	var got struct {
		Items      []models.Person         `json:"items"`
		Pagination services.PaginationMeta `json:"pagination"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode paginated response: %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].Name != "Lena" {
		t.Fatalf("unexpected persons: %#v", got.Items)
	}
	if got.Pagination.Page != 2 || got.Pagination.PageSize != 1 || got.Pagination.TotalItems != 3 || got.Pagination.TotalPages != 3 {
		t.Fatalf("unexpected pagination: %#v", got.Pagination)
	}
	if repo.listPersonsArgs.search != "len" {
		t.Fatalf("expected search param")
	}
	if repo.listPersonsArgs.limit != 1 || repo.listPersonsArgs.offset != 1 {
		t.Fatalf("expected limit/offset 1/1, got %d/%d", repo.listPersonsArgs.limit, repo.listPersonsArgs.offset)
	}
}

func TestDeletePostOwnerFilterByMemberRole(t *testing.T) {
	for _, role := range []string{models.MemberOwner, models.MemberParent} {
		repo := newFakeRepo()
		service := services.New(repo, repo, repo, repo, repo, repo, repo, email.New(email.Config{}))
		scope := services.AccessScope{UserID: 99, Role: models.RoleUser, FamilyID: 7, MemberRole: role}
		if err := service.DeletePost(scope, 42); err != nil {
			t.Fatalf("%s delete post: %v", role, err)
		}
		if !repo.ownerFilterNil {
			t.Fatalf("expected %s delete to skip owner filter", role)
		}
		if repo.deletedPostID != 42 || repo.deletedFamilyID != 7 {
			t.Fatalf("expected %s delete of post 42 in family 7, got post %d family %d", role, repo.deletedPostID, repo.deletedFamilyID)
		}
	}

	repo := newFakeRepo()
	service := services.New(repo, repo, repo, repo, repo, repo, repo, email.New(email.Config{}))
	scope := services.AccessScope{UserID: 99, Role: models.RoleUser, FamilyID: 7, MemberRole: models.MemberCaregiver}
	if err := service.DeletePost(scope, 42); err != nil {
		t.Fatalf("caregiver delete post: %v", err)
	}
	if repo.ownerFilterNil || repo.deletedUserID != 99 {
		t.Fatalf("expected caregiver delete to be limited to own user id, got nil=%v user=%d", repo.ownerFilterNil, repo.deletedUserID)
	}
}

func TestAdminWithoutFamilyRoleCannotDeletePost(t *testing.T) {
	repo := newFakeRepo()
	service := services.New(repo, repo, repo, repo, repo, repo, repo, email.New(email.Config{}))
	err := service.DeletePost(services.NewAccessScope(99, models.RoleAdmin), 42)
	if !errors.Is(err, services.ErrPermission) {
		t.Fatalf("expected ErrPermission for admin without member role, got %v", err)
	}
	if repo.deletedPostID != 0 {
		t.Fatalf("did not expect repository delete call")
	}
}

func TestViewerCannotCreatePost(t *testing.T) {
	repo := newFakeRepo()
	service := services.New(repo, repo, repo, repo, repo, repo, repo, email.New(email.Config{}))
	scope := services.AccessScope{UserID: 2, Role: models.RoleUser, FamilyID: 1, MemberRole: models.MemberViewer}
	post := &models.Post{UserID: 2, Date: time.Now(), Text: "Viewer note #Care"}
	err := service.CreateOrUpdatePost(scope, post)
	if !errors.Is(err, services.ErrPermission) {
		t.Fatalf("expected ErrPermission, got %v", err)
	}
	if len(repo.tagsCreated) != 0 || post.ID != 0 {
		t.Fatalf("did not expect post to be saved")
	}
}

func TestDeletePostRemovesAttachmentFiles(t *testing.T) {
	repo := newFakeRepo()
	repo.postToReturn = &models.Post{
		ID:     1,
		UserID: 1,
		Attachments: []models.Attachment{
			{FileName: "test-file.jpg"},
		},
	}

	service := services.New(repo, repo, repo, repo, repo, repo, repo, email.New(email.Config{}))
	store := session.New()
	uploadDir := t.TempDir()
	filePath := filepath.Join(uploadDir, "test-file.jpg")
	if err := os.WriteFile(filePath, []byte("content"), 0o600); err != nil {
		t.Fatalf("write attachment file: %v", err)
	}

	app := fiber.New()
	postsHandler := &handlers.PostsHandler{Service: service, Store: store, UploadDir: uploadDir}
	app.Use(withScope(caregiverScope()))
	app.Delete("/posts/:id", postsHandler.Delete)

	req := httptest.NewRequest(http.MethodDelete, "/posts/1", nil)
	resp, err := app.Test(req)
	if err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete post failed: %v", err)
	}

	if _, err := os.Stat(filePath); !os.IsNotExist(err) {
		t.Fatalf("expected attachment file to be removed")
	}
	if repo.deletedPostID != 1 || repo.deletedFamilyID != 1 || repo.deletedUserID != 1 {
		t.Fatalf("expected delete to be called with post, family and user ids")
	}
}

func TestDeletePostForbiddenForCaregiverOnOthersPost(t *testing.T) {
	repo := newFakeRepo()
	repo.postToReturn = &models.Post{
		ID:          1,
		UserID:      2,
		Attachments: []models.Attachment{{FileName: "keep.jpg"}},
	}

	service := services.New(repo, repo, repo, repo, repo, repo, repo, email.New(email.Config{}))
	uploadDir := t.TempDir()
	filePath := filepath.Join(uploadDir, "keep.jpg")
	if err := os.WriteFile(filePath, []byte("content"), 0o600); err != nil {
		t.Fatalf("write attachment file: %v", err)
	}

	app := fiber.New(fiber.Config{ErrorHandler: handlers.JSONErrorHandler})
	postsHandler := &handlers.PostsHandler{Service: service, Store: session.New(), UploadDir: uploadDir}
	app.Use(withScope(caregiverScope()))
	app.Delete("/posts/:id", postsHandler.Delete)

	req := httptest.NewRequest(http.MethodDelete, "/posts/1", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("delete post request failed: %v", err)
	}
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected status 403, got %d", resp.StatusCode)
	}
	if _, err := os.Stat(filePath); err != nil {
		t.Fatalf("expected attachment file to remain: %v", err)
	}
	if repo.deletedPostID != 0 {
		t.Fatalf("did not expect repository delete call")
	}
}

func TestDeletePostAttemptsAllAttachmentDeletesOnError(t *testing.T) {
	repo := newFakeRepo()
	repo.postToReturn = &models.Post{
		ID: 1,
		Attachments: []models.Attachment{
			{FileName: "blocked"},
			{FileName: "still-delete.jpg"},
		},
	}

	service := services.New(repo, repo, repo, repo, repo, repo, repo, email.New(email.Config{}))
	store := session.New()
	uploadDir := t.TempDir()

	blockedDir := filepath.Join(uploadDir, "blocked")
	if err := os.Mkdir(blockedDir, 0o700); err != nil {
		t.Fatalf("create blocked dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(blockedDir, "child.txt"), []byte("x"), 0o600); err != nil {
		t.Fatalf("create nested file: %v", err)
	}

	goodFile := filepath.Join(uploadDir, "still-delete.jpg")
	if err := os.WriteFile(goodFile, []byte("content"), 0o600); err != nil {
		t.Fatalf("write attachment file: %v", err)
	}

	app := fiber.New()
	postsHandler := &handlers.PostsHandler{Service: service, Store: store, UploadDir: uploadDir}
	app.Use(withScope(ownerScope()))
	app.Delete("/posts/:id", postsHandler.Delete)

	req := httptest.NewRequest(http.MethodDelete, "/posts/1", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("delete post request failed: %v", err)
	}
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected internal server error, got %d", resp.StatusCode)
	}

	if _, err := os.Stat(goodFile); !os.IsNotExist(err) {
		t.Fatalf("expected later attachment file to still be deleted")
	}
	if repo.deletedPostID != 0 || repo.deletedUserID != 0 {
		t.Fatalf("did not expect post delete repository call when attachment cleanup fails")
	}
}

func TestDeletePostUsesBaseFileNameForAttachmentCleanup(t *testing.T) {
	repo := newFakeRepo()
	repo.postToReturn = &models.Post{
		ID: 1,
		Attachments: []models.Attachment{
			{FileName: "../outside.jpg"},
		},
	}

	service := services.New(repo, repo, repo, repo, repo, repo, repo, email.New(email.Config{}))
	store := session.New()
	uploadDir := t.TempDir()
	parentDir := filepath.Dir(uploadDir)

	outsideFile := filepath.Join(parentDir, "outside.jpg")
	if err := os.WriteFile(outsideFile, []byte("outside"), 0o600); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	insideFile := filepath.Join(uploadDir, "outside.jpg")
	if err := os.WriteFile(insideFile, []byte("inside"), 0o600); err != nil {
		t.Fatalf("write inside file: %v", err)
	}

	app := fiber.New()
	postsHandler := &handlers.PostsHandler{Service: service, Store: store, UploadDir: uploadDir}
	app.Use(withScope(ownerScope()))
	app.Delete("/posts/:id", postsHandler.Delete)

	req := httptest.NewRequest(http.MethodDelete, "/posts/1", nil)
	resp, err := app.Test(req)
	if err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete post failed: %v", err)
	}

	if _, err := os.Stat(insideFile); !os.IsNotExist(err) {
		t.Fatalf("expected in-upload attachment file to be deleted")
	}
	if _, err := os.Stat(outsideFile); err != nil {
		t.Fatalf("expected file outside upload dir to remain untouched: %v", err)
	}
}

func TestDownloadAttachmentByIDSetsSafeDownloadHeaders(t *testing.T) {
	repo := newFakeRepo()
	repo.attachmentByID = &models.Attachment{FileName: "sample.png", FileType: "image/png"}

	service := services.New(repo, repo, repo, repo, repo, repo, repo, email.New(email.Config{}))
	store := session.New()
	uploadDir := t.TempDir()
	filePath := filepath.Join(uploadDir, "sample.png")
	if err := os.WriteFile(filePath, []byte("png-content"), 0o600); err != nil {
		t.Fatalf("write attachment file: %v", err)
	}

	app := fiber.New()
	postsHandler := &handlers.PostsHandler{Service: service, Store: store, UploadDir: uploadDir}
	app.Use(withScope(ownerScope()))
	app.Get("/attachments/:id/download", postsHandler.DownloadAttachmentByID)

	req := httptest.NewRequest(http.MethodGet, "/attachments/1/download", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("download request failed: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}

	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("expected nosniff header, got %q", got)
	}
	if got := resp.Header.Get("Content-Disposition"); got != `attachment; filename="sample.png"` {
		t.Fatalf("expected attachment content disposition, got %q", got)
	}
}

func TestServiceNormalizesNilSlices(t *testing.T) {
	repo := newFakeRepo()
	service := services.New(repo, repo, repo, repo, repo, repo, repo, email.New(email.Config{}))

	users, err := service.ListUsers()
	if err != nil {
		t.Fatalf("list users: %v", err)
	}
	if users == nil {
		t.Fatalf("expected users slice to be non-nil")
	}

	personsPage, err := service.ListPersons(ownerScope(), "", false, services.NewPagination(1, 20))
	if err != nil {
		t.Fatalf("list persons: %v", err)
	}
	if personsPage.Items == nil {
		t.Fatalf("expected persons slice to be non-nil")
	}

	tags, err := service.ListHashtags(ownerScope())
	if err != nil {
		t.Fatalf("list hashtags: %v", err)
	}
	if tags == nil {
		t.Fatalf("expected hashtags slice to be non-nil")
	}

	postsPage, err := service.ListPosts(ownerScope(), services.DateFilter{}, nil, nil, "", services.NewPagination(1, 20))
	if err != nil {
		t.Fatalf("list posts: %v", err)
	}
	if postsPage.Items == nil {
		t.Fatalf("expected posts slice to be non-nil")
	}

	post, err := service.GetPost(ownerScope(), 1)
	if err != nil {
		t.Fatalf("get post: %v", err)
	}
	if post.Hashtags == nil || post.Persons == nil || post.Comments == nil || post.Attachments == nil {
		t.Fatalf("expected hydrated post collections to be non-nil")
	}
}
