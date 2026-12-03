package tests

import (
	"errors"
	"testing"
	"time"

	"familyjournal/backend/internal/email"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/repositories"
	"familyjournal/backend/internal/services"
	"familyjournal/backend/internal/testdb"
)

func newMySQLService(t *testing.T) (*services.Service, *repositories.Repository) {
	t.Helper()
	// UpdateFamily pins the zone of timed series (events.rrule_tz, migration 021); the
	// empty-family check reads expense categories (052).
	conn := testdb.NewFor(t, "020_calendar.sql", "021_calendar_tz.sql", "052_finances.sql")
	repo := repositories.New(conn)
	return services.New(repo, repo, repo, repo, repo, repo, repo, email.New(email.Config{})), repo
}

func activeUser(t *testing.T, svc *services.Service, repo *repositories.Repository, addr string) *models.User {
	t.Helper()
	u, err := svc.Register(addr, "secret1", "")
	if err != nil {
		t.Fatalf("register %s: %v", addr, err)
	}
	if err := repo.UpdateUserActive(u.ID, true); err != nil {
		t.Fatal(err)
	}
	u.IsActive = true
	return u
}

func TestFamilyInviteFlowAndIsolation(t *testing.T) {
	svc, repo := newMySQLService(t)
	owner := activeUser(t, svc, repo, "owner@example.com")
	ownerScope, err := svc.ResolveScope(owner)
	if err != nil {
		t.Fatal(err)
	}
	if ownerScope.MemberRole != models.MemberOwner || ownerScope.FamilyID == 0 {
		t.Fatalf("unexpected owner scope %+v", ownerScope)
	}
	tags, err := svc.ListAllHashtags(ownerScope)
	if err != nil || len(tags) != len(models.DefaultHashtags) {
		t.Fatalf("default tags = %d, err %v", len(tags), err)
	}

	// Invite a caregiver who registers with the token: active at once and in the family.
	_, link, err := svc.CreateInvite(ownerScope, "grandma@example.com", models.MemberCaregiver, nil, "http://app")
	if err != nil {
		t.Fatal(err)
	}
	token := link[len("http://app/invite/"):]
	// The token only works for the invited address, at registration and when accepting.
	if _, err := svc.Register("mallory@example.com", "secret1", token); !errors.Is(err, services.ErrInviteEmail) {
		t.Fatalf("register with other e-mail err = %v", err)
	}
	mallory := activeUser(t, svc, repo, "mallory@example.com")
	if err := svc.AcceptInvite(mallory.ID, token); !errors.Is(err, services.ErrInviteEmail) {
		t.Fatalf("accept with other e-mail err = %v", err)
	}
	grandma, err := svc.Register("Grandma@Example.com", "secret1", token)
	if err != nil {
		t.Fatal(err)
	}
	if !grandma.IsActive {
		t.Fatal("invited user should be active")
	}
	if stored, err := repo.GetUserByID(grandma.ID); err != nil || !stored.IsActive {
		t.Fatalf("stored invited user not active: %+v %v", stored, err)
	}
	gScope, err := svc.ResolveScope(grandma)
	if err != nil {
		t.Fatal(err)
	}
	if gScope.FamilyID != ownerScope.FamilyID || gScope.MemberRole != models.MemberCaregiver {
		t.Fatalf("unexpected caregiver scope %+v", gScope)
	}
	// Token is single-use.
	if _, err := svc.Register("other@example.com", "secret1", token); !errors.Is(err, services.ErrInviteInvalid) {
		t.Fatalf("reuse err = %v", err)
	}

	// Owner post; caregiver may read but not edit or delete it.
	post := &models.Post{Date: time.Now(), Text: "Arzttermin #Arzt mit @Lena"}
	if err := svc.CreateOrUpdatePost(ownerScope, post); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetPost(gScope, post.ID); err != nil {
		t.Fatalf("caregiver read: %v", err)
	}
	edit := &models.Post{ID: post.ID, Date: time.Now(), Text: "changed"}
	if err := svc.CreateOrUpdatePost(gScope, edit); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("caregiver edit err = %v", err)
	}
	if err := svc.DeletePost(gScope, post.ID); err == nil {
		t.Fatal("caregiver delete should fail")
	}

	// A user in another family sees nothing.
	stranger := activeUser(t, svc, repo, "stranger@example.com")
	sScope, err := svc.ResolveScope(stranger)
	if err != nil {
		t.Fatal(err)
	}
	if sScope.FamilyID == ownerScope.FamilyID {
		t.Fatal("stranger must get an own family")
	}
	if _, err := svc.GetPost(sScope, post.ID); err == nil {
		t.Fatal("stranger must not read the post")
	}
	list, err := svc.ListPosts(sScope, services.DateFilter{}, nil, nil, "", services.NewPagination(1, 20))
	if err != nil || list.Pagination.TotalItems != 0 {
		t.Fatalf("stranger posts = %d, err %v", list.Pagination.TotalItems, err)
	}
	// Same person name in both families is allowed.
	if _, err := svc.CreatePerson(sScope, "Lena", nil, true); err != nil {
		t.Fatalf("person in other family: %v", err)
	}

	// The last owner cannot be demoted.
	members, _ := svc.ListMembers(ownerScope)
	var ownerMember models.FamilyMember
	for _, m := range members {
		if m.UserID == owner.ID {
			ownerMember = m
		}
	}
	if err := svc.UpdateMember(ownerScope, ownerMember.ID, models.MemberParent, nil); !errors.Is(err, services.ErrLastOwner) {
		t.Fatalf("demote last owner err = %v", err)
	}
	// A deactivated second owner does not count: the last active owner still cannot leave.
	if _, err := repo.DB.Exec(`UPDATE family_members SET role = 'owner' WHERE user_id = ?`, grandma.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DB.Exec(`UPDATE users SET active = FALSE WHERE id = ?`, grandma.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.UpdateMember(ownerScope, ownerMember.ID, models.MemberParent, nil); !errors.Is(err, services.ErrLastOwner) {
		t.Fatalf("demote last active owner err = %v", err)
	}
	if err := svc.RemoveMember(ownerScope, ownerMember.ID); !errors.Is(err, services.ErrLastOwner) {
		t.Fatalf("last active owner left: %v", err)
	}
	if _, err := repo.DB.Exec(`UPDATE users SET active = TRUE WHERE id = ?`, grandma.ID); err != nil {
		t.Fatal(err)
	}
	// Caregivers cannot manage members.
	if err := svc.UpdateMember(gScope, ownerMember.ID, models.MemberViewer, nil); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("caregiver manage err = %v", err)
	}
}

func TestAcceptInviteMovesEmptyFamilyOnly(t *testing.T) {
	svc, repo := newMySQLService(t)
	owner := activeUser(t, svc, repo, "a@example.com")
	ownerScope, _ := svc.ResolveScope(owner)
	joiner := activeUser(t, svc, repo, "b@example.com")
	joinerScope, _ := svc.ResolveScope(joiner) // gets an empty own family

	_, link, err := svc.CreateInvite(ownerScope, "b@example.com", models.MemberParent, nil, "http://x")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.AcceptInvite(joiner.ID, link[len("http://x/invite/"):]); err != nil {
		t.Fatalf("accept: %v", err)
	}
	after, _ := svc.ResolveScope(joiner)
	if after.FamilyID != ownerScope.FamilyID || after.FamilyID == joinerScope.FamilyID {
		t.Fatalf("joiner not moved: %+v", after)
	}

	// A family with only a calendar event is not empty either.
	fourth := activeUser(t, svc, repo, "d@example.com")
	fourthScope, _ := svc.ResolveScope(fourth)
	if _, err := repo.DB.Exec(`INSERT INTO events (family_id, title, starts_at, ends_at, created_at, updated_at) VALUES (?, 'x', UTC_TIMESTAMP(), UTC_TIMESTAMP(), UTC_TIMESTAMP(), UTC_TIMESTAMP())`, fourthScope.FamilyID); err != nil {
		t.Fatal(err)
	}
	_, link3, _ := svc.CreateInvite(ownerScope, "d@example.com", models.MemberParent, nil, "http://x")
	if err := svc.AcceptInvite(fourth.ID, link3[len("http://x/invite/"):]); !errors.Is(err, services.ErrAlreadyMember) {
		t.Fatalf("accept with event err = %v", err)
	}

	// A user whose family has content cannot switch.
	third := activeUser(t, svc, repo, "c@example.com")
	thirdScope, _ := svc.ResolveScope(third)
	if err := svc.CreateOrUpdatePost(thirdScope, &models.Post{Date: time.Now(), Text: "mine"}); err != nil {
		t.Fatal(err)
	}
	_, link2, _ := svc.CreateInvite(ownerScope, "c@example.com", models.MemberParent, nil, "http://x")
	if err := svc.AcceptInvite(third.ID, link2[len("http://x/invite/"):]); !errors.Is(err, services.ErrAlreadyMember) {
		t.Fatalf("accept with content err = %v", err)
	}
}

func TestTimezoneChangeKeepsAllDayDates(t *testing.T) {
	svc, repo := newMySQLService(t)
	owner := activeUser(t, svc, repo, "tz@example.com")
	scope, _ := svc.ResolveScope(owner)
	// 2026-12-01 all-day in Europe/Berlin = 2026-11-30T23:00Z .. 2026-12-01T23:00Z.
	if _, err := repo.DB.Exec(`INSERT INTO events (family_id, title, starts_at, ends_at, all_day, created_at, updated_at)
		VALUES (?, 'Ganztag', '2026-11-30 23:00:00', '2026-12-01 23:00:00', TRUE, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, scope.FamilyID); err != nil {
		t.Fatal(err)
	}
	// A daily series ending 10.12. 23:59:59 Berlin time.
	if _, err := repo.DB.Exec(`INSERT INTO events (family_id, title, starts_at, ends_at, all_day, rrule, created_at, updated_at)
		VALUES (?, 'Serie', '2026-11-30 23:00:00', '2026-12-01 23:00:00', TRUE, 'FREQ=DAILY;UNTIL=20261210T225959Z', UTC_TIMESTAMP(), UTC_TIMESTAMP())`, scope.FamilyID); err != nil {
		t.Fatal(err)
	}
	// A timed weekly series in the family zone, and one with its own zone.
	if _, err := repo.DB.Exec(`INSERT INTO events (family_id, title, starts_at, ends_at, all_day, rrule, rrule_tz, created_at, updated_at)
		VALUES (?, 'Kurs', '2026-12-01 16:00:00', '2026-12-01 17:00:00', FALSE, 'FREQ=WEEKLY', NULL, UTC_TIMESTAMP(), UTC_TIMESTAMP()),
		       (?, 'Import', '2026-12-01 16:00:00', '2026-12-01 17:00:00', FALSE, 'FREQ=WEEKLY', 'Europe/London', UTC_TIMESTAMP(), UTC_TIMESTAMP())`, scope.FamilyID, scope.FamilyID); err != nil {
		t.Fatal(err)
	}
	tz := "America/New_York"
	if _, err := svc.UpdateFamily(scope, services.FamilyUpdate{Timezone: &tz}); err != nil {
		t.Fatal(err)
	}
	var rule string
	if err := repo.DB.Get(&rule, `SELECT rrule FROM events WHERE family_id = ? AND title = 'Serie'`, scope.FamilyID); err != nil {
		t.Fatal(err)
	}
	if rule != "FREQ=DAILY;UNTIL=20261211T045959Z" {
		t.Fatalf("rebased rule = %s", rule)
	}
	// Timed series keep repeating in the zone they were planned in.
	for title, want := range map[string]string{"Kurs": "Europe/Berlin", "Import": "Europe/London"} {
		var zone string
		if err := repo.DB.Get(&zone, `SELECT rrule_tz FROM events WHERE family_id = ? AND title = ?`, scope.FamilyID, title); err != nil {
			t.Fatal(err)
		}
		if zone != want {
			t.Fatalf("%s: rrule_tz = %s, want %s", title, zone, want)
		}
	}
	var starts time.Time
	if err := repo.DB.Get(&starts, `SELECT starts_at FROM events WHERE family_id = ? AND title = 'Ganztag'`, scope.FamilyID); err != nil {
		t.Fatal(err)
	}
	ny, _ := time.LoadLocation(tz)
	if got := starts.In(ny).Format("2006-01-02 15:04"); got != "2026-12-01 00:00" {
		t.Fatalf("all-day start in new zone = %s, want 2026-12-01 00:00", got)
	}
}

// Rebasing exceptions on adjacent days must not collide with the unique key: from
// Pacific/Honolulu (-10) to Pacific/Kiritimati (+14) each new value equals the old
// value of the previous day.
func TestTimezoneChangeRebasesAdjacentExceptions(t *testing.T) {
	svc, repo := newMySQLService(t)
	owner := activeUser(t, svc, repo, "tz2@example.com")
	scope, _ := svc.ResolveScope(owner)
	from := "Pacific/Honolulu"
	if _, err := svc.UpdateFamily(scope, services.FamilyUpdate{Timezone: &from}); err != nil {
		t.Fatal(err)
	}
	scope, _ = svc.ResolveScope(owner)
	// Daily all-day series from 2026-12-01 (Honolulu midnight = 10:00 UTC).
	res, err := repo.DB.Exec(`INSERT INTO events (family_id, title, starts_at, ends_at, all_day, rrule, created_at, updated_at)
		VALUES (?, 'Serie', '2026-12-01 10:00:00', '2026-12-02 10:00:00', TRUE, 'FREQ=DAILY;COUNT=5', UTC_TIMESTAMP(), UTC_TIMESTAMP())`, scope.FamilyID)
	if err != nil {
		t.Fatal(err)
	}
	eventID, _ := res.LastInsertId()
	for _, day := range []string{"2026-12-02 10:00:00", "2026-12-03 10:00:00"} {
		if _, err := repo.DB.Exec(`INSERT INTO event_exceptions (event_id, original_start, cancelled) VALUES (?, ?, TRUE)`, eventID, day); err != nil {
			t.Fatal(err)
		}
	}
	to := "Pacific/Kiritimati"
	if _, err := svc.UpdateFamily(scope, services.FamilyUpdate{Timezone: &to}); err != nil {
		t.Fatalf("timezone change: %v", err)
	}
	var origs []time.Time
	if err := repo.DB.Select(&origs, `SELECT original_start FROM event_exceptions WHERE event_id = ? ORDER BY original_start`, eventID); err != nil {
		t.Fatal(err)
	}
	kiri, _ := time.LoadLocation(to)
	if len(origs) != 2 || origs[0].In(kiri).Format("2006-01-02 15:04") != "2026-12-02 00:00" || origs[1].In(kiri).Format("2006-01-02 15:04") != "2026-12-03 00:00" {
		t.Fatalf("rebased exceptions = %v", origs)
	}
}

// Untouched default expense categories do not make a family content; a recolored one
// does.
func TestAcceptInviteDefaultCategories(t *testing.T) {
	svc, repo := newMySQLService(t)
	owner := activeUser(t, svc, repo, "cat-a@example.com")
	ownerScope, _ := svc.ResolveScope(owner)
	addDefaults := func(familyID int64) {
		if _, err := repo.DB.Exec(`INSERT INTO expense_categories (family_id, default_key, name, color, sort_order, created_at, updated_at)
			VALUES (?, 'school', 'Schule', '#3b82f6', 1, '2026-01-01 00:00:00', '2026-01-01 00:00:00')`, familyID); err != nil {
			t.Fatal(err)
		}
	}
	plain := activeUser(t, svc, repo, "cat-b@example.com")
	plainScope, _ := svc.ResolveScope(plain)
	addDefaults(plainScope.FamilyID)
	_, link, _ := svc.CreateInvite(ownerScope, "cat-b@example.com", models.MemberParent, nil, "http://x")
	if err := svc.AcceptInvite(plain.ID, link[len("http://x/invite/"):]); err != nil {
		t.Fatalf("untouched defaults blocked the move: %v", err)
	}

	edited := activeUser(t, svc, repo, "cat-c@example.com")
	editedScope, _ := svc.ResolveScope(edited)
	addDefaults(editedScope.FamilyID)
	if _, err := repo.DB.Exec(`UPDATE expense_categories SET color = '#000000', updated_at = '2026-02-01 00:00:00' WHERE family_id = ?`, editedScope.FamilyID); err != nil {
		t.Fatal(err)
	}
	_, link2, _ := svc.CreateInvite(ownerScope, "cat-c@example.com", models.MemberParent, nil, "http://x")
	if err := svc.AcceptInvite(edited.ID, link2[len("http://x/invite/"):]); !errors.Is(err, services.ErrAlreadyMember) {
		t.Fatalf("edited default category was discarded: %v", err)
	}
}

// Removing a member also deletes open invitations to their address.
func TestRemoveMemberDeletesOpenInvites(t *testing.T) {
	svc, repo := newMySQLService(t)
	owner := activeUser(t, svc, repo, "rm-a@example.com")
	ownerScope, _ := svc.ResolveScope(owner)
	member := activeUser(t, svc, repo, "rm-b@example.com")
	_, link, err := svc.CreateInvite(ownerScope, "rm-b@example.com", models.MemberParent, nil, "http://x")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.AcceptInvite(member.ID, link[len("http://x/invite/"):]); err != nil {
		t.Fatal(err)
	}
	_, link2, err := svc.CreateInvite(ownerScope, "RM-B@example.com", models.MemberParent, nil, "http://x")
	if err != nil {
		t.Fatal(err)
	}
	var memberID int64
	if err := repo.DB.Get(&memberID, `SELECT id FROM family_members WHERE user_id = ?`, member.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.RemoveMember(ownerScope, memberID); err != nil {
		t.Fatal(err)
	}
	if err := svc.AcceptInvite(member.ID, link2[len("http://x/invite/"):]); err == nil {
		t.Fatal("removed member rejoined through an open invitation")
	}
}

// A renamed default hashtag counts as content and keeps the family when a user accepts an invite.
func TestAcceptInviteKeepsRenamedDefaultHashtags(t *testing.T) {
	svc, repo := newMySQLService(t)
	owner := activeUser(t, svc, repo, "tag-a@example.com")
	ownerScope, _ := svc.ResolveScope(owner)
	renamed := activeUser(t, svc, repo, "tag-b@example.com")
	renamedScope, _ := svc.ResolveScope(renamed)
	if _, err := repo.DB.Exec(`UPDATE hashtags SET name = 'Eigenes' WHERE family_id = ? AND name = ?`, renamedScope.FamilyID, models.DefaultHashtags[0]); err != nil {
		t.Fatal(err)
	}
	_, link, _ := svc.CreateInvite(ownerScope, "tag-b@example.com", models.MemberParent, nil, "http://x")
	if err := svc.AcceptInvite(renamed.ID, link[len("http://x/invite/"):]); !errors.Is(err, services.ErrAlreadyMember) {
		t.Fatalf("renamed default hashtag was discarded: %v", err)
	}
}
