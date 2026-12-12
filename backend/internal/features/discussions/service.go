package discussions

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/notify"
	"familyjournal/backend/internal/services"

	"github.com/jmoiron/sqlx"
)

const (
	maxTitleLen   = 200
	maxMessageLen = 5000
	maxNoteLen    = 2000
	summaryItems  = 5
)

// Service holds the discussion logic. Every query is limited to the family of the scope;
// members without CapDiscussionsAll only see discussions they take part in.
type Service struct {
	DB     *sqlx.DB
	Notify *notify.Service
}

// visibility returns the SQL condition (on alias d) that limits discussions to those the
// member may read.
func visibility(scope services.AccessScope) (string, []any, error) {
	if scope.Can(services.CapDiscussionsAll) {
		return "", nil, nil
	}
	if scope.Can(services.CapDiscussionsJoin) {
		return ` AND EXISTS (SELECT 1 FROM discussion_participants vp WHERE vp.discussion_id = d.id AND vp.user_id = ?)`, []any{scope.UserID}, nil
	}
	return "", nil, services.ErrPermission
}

const listColumns = `SELECT d.id, d.family_id, d.title, d.topic, d.status, d.result_note, d.person_id, p.name AS person_name,
	d.related_type, d.related_id, d.created_by, d.closed_by, d.closed_at, d.last_message_at, d.created_at, d.updated_at,
	(SELECT COUNT(*) FROM discussion_messages m WHERE m.discussion_id = d.id AND m.kind = 'message') AS message_count,
	(SELECT COUNT(*) FROM discussion_messages m WHERE m.discussion_id = d.id AND (m.user_id IS NULL OR m.user_id <> ?)
		AND m.id > COALESCE((SELECT r.last_read_message_id FROM discussion_reads r WHERE r.user_id = ? AND r.discussion_id = d.id), 0)) AS unread
	FROM discussions d
	LEFT JOIN persons p ON p.id = d.person_id AND p.family_id = d.family_id
	WHERE d.family_id = ?`

func (s *Service) query(scope services.AccessScope, extra string, extraArgs ...any) ([]Discussion, error) {
	vis, visArgs, err := visibility(scope)
	if err != nil {
		return nil, err
	}
	args := []any{scope.UserID, scope.UserID, scope.FamilyID}
	args = append(args, extraArgs...)
	args = append(args, visArgs...)
	out := []Discussion{}
	q := listColumns + extra + vis + ` ORDER BY COALESCE(d.last_message_at, d.created_at) DESC, d.id DESC`
	if err := s.DB.Select(&out, q, args...); err != nil {
		return nil, err
	}
	if err := s.attachParticipants(out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) attachParticipants(list []Discussion) error {
	if len(list) == 0 {
		return nil
	}
	ids := make([]int64, len(list))
	for i, d := range list {
		ids[i] = d.ID
		list[i].Participants = []Participant{}
	}
	q, args, err := sqlx.In(`SELECT dp.discussion_id, dp.user_id, u.email, u.display_name
		FROM discussion_participants dp JOIN users u ON u.id = dp.user_id
		WHERE dp.discussion_id IN (?) ORDER BY dp.created_at, dp.user_id`, ids)
	if err != nil {
		return err
	}
	var parts []Participant
	if err := s.DB.Select(&parts, q, args...); err != nil {
		return err
	}
	byID := map[int64]int{}
	for i, d := range list {
		byID[d.ID] = i
	}
	for _, p := range parts {
		if i, ok := byID[p.DiscussionID]; ok {
			list[i].Participants = append(list[i].Participants, p)
		}
	}
	return nil
}

// List returns the visible discussions, optionally filtered by status.
func (s *Service) List(scope services.AccessScope, status string) ([]Discussion, error) {
	switch status {
	case "":
		return s.query(scope, "")
	case StatusOpen, StatusClosed:
		return s.query(scope, ` AND d.status = ?`, status)
	}
	return nil, httpx.Invalid("invalid status")
}

// Summary returns the open discussions with unread counts for the dashboard.
func (s *Service) Summary(scope services.AccessScope) (Summary, error) {
	out := Summary{Items: []SummaryItem{}}
	if !scope.Can(services.CapDiscussionsJoin) && !scope.Can(services.CapDiscussionsAll) {
		return out, nil
	}
	list, err := s.query(scope, ` AND d.status = 'open'`)
	if err != nil {
		return out, err
	}
	out.Open = len(list)
	// Unread first, then by last activity (the list is already sorted by activity).
	slices.SortStableFunc(list, func(a, b Discussion) int {
		return boolRank(b.Unread > 0) - boolRank(a.Unread > 0)
	})
	for i, d := range list {
		out.UnreadTotal += d.Unread
		if i < summaryItems {
			out.Items = append(out.Items, SummaryItem{ID: d.ID, Title: d.Title, Topic: d.Topic, LastMessageAt: d.LastMessageAt, Unread: d.Unread})
		}
	}
	return out, nil
}

func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}

// get loads one visible discussion.
func (s *Service) get(scope services.AccessScope, id int64) (*Discussion, error) {
	list, err := s.query(scope, ` AND d.id = ?`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, sql.ErrNoRows
	}
	return &list[0], nil
}

func isParticipant(d *Discussion, userID int64) bool {
	for _, p := range d.Participants {
		if p.UserID == userID {
			return true
		}
	}
	return false
}

// canPost: write messages, close and reopen. Members who see every discussion may join
// any thread; others only threads they take part in.
func canPost(scope services.AccessScope, d *Discussion) bool {
	if scope.Can(services.CapDiscussionsAll) {
		return true
	}
	return scope.Can(services.CapDiscussionsJoin) && isParticipant(d, scope.UserID)
}

// canManage: change participants (creator or members who see every discussion).
func canManage(scope services.AccessScope, d *Discussion) bool {
	if scope.Can(services.CapDiscussionsAll) {
		return true
	}
	return scope.Can(services.CapDiscussionsJoin) && d.CreatedBy != nil && *d.CreatedBy == scope.UserID
}

// Get returns a discussion with all messages and marks it as read for the member.
func (s *Service) Get(scope services.AccessScope, id int64) (*Detail, error) {
	return s.detail(scope, id, true)
}

// Thread returns a discussion with all messages without changing the read state (export).
func (s *Service) Thread(scope services.AccessScope, id int64) (*Detail, error) {
	return s.detail(scope, id, false)
}

func (s *Service) detail(scope services.AccessScope, id int64, read bool) (*Detail, error) {
	d, err := s.get(scope, id)
	if err != nil {
		return nil, err
	}
	msgs, err := s.messages(scope.FamilyID, id)
	if err != nil {
		return nil, err
	}
	if n := len(msgs); read && n > 0 {
		if err := markRead(s.DB, scope.UserID, id, msgs[n-1].ID); err != nil {
			return nil, err
		}
	}
	if read {
		d.Unread = 0
	}
	return &Detail{Discussion: *d, Messages: msgs, CanManage: canManage(scope, d), CanPost: canPost(scope, d)}, nil
}

func (s *Service) messages(familyID, id int64) ([]Message, error) {
	out := []Message{}
	err := s.DB.Select(&out, `SELECT m.id, m.discussion_id, m.user_id, m.kind, m.text, m.created_at, u.email AS author_email, u.display_name AS author_display_name
		FROM discussion_messages m
		JOIN discussions d ON d.id = m.discussion_id AND d.family_id = ?
		LEFT JOIN users u ON u.id = m.user_id
		WHERE m.discussion_id = ? ORDER BY m.id`, familyID, id)
	for i := range out {
		out[i].hydrate()
	}
	return out, err
}

func markRead(db sqlx.Execer, userID, discussionID, messageID int64) error {
	_, err := db.Exec(`INSERT INTO discussion_reads (user_id, discussion_id, last_read_message_id, updated_at)
		VALUES (?, ?, ?, UTC_TIMESTAMP())
		ON DUPLICATE KEY UPDATE last_read_message_id = GREATEST(last_read_message_id, VALUES(last_read_message_id)), updated_at = VALUES(updated_at)`,
		userID, discussionID, messageID)
	return err
}

func validTopic(t string) bool { return slices.Contains(Topics, t) }

func uniqueIDs(ids []int64) []int64 {
	out := []int64{}
	for _, id := range ids {
		if id > 0 && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// checkParticipants verifies that every user is an active member of the family who may
// join discussions (no viewers).
func checkParticipants(q sqlx.Queryer, familyID int64, ids []int64) error {
	if len(ids) == 0 {
		return httpx.Invalid("at least one participant is required")
	}
	query, args, err := sqlx.In(`SELECT COUNT(*) FROM family_members fm JOIN users u ON u.id = fm.user_id
		WHERE fm.family_id = ? AND u.active = TRUE AND fm.role <> 'viewer' AND fm.user_id IN (?)`, familyID, ids)
	if err != nil {
		return err
	}
	var n int
	if err := sqlx.Get(q, &n, query, args...); err != nil {
		return err
	}
	if n != len(ids) {
		return httpx.Invalid("participants must be family members who may take part in discussions")
	}
	return nil
}

// defaultParticipants returns the owners and parents of the family.
func defaultParticipants(q sqlx.Queryer, familyID int64) ([]int64, error) {
	var ids []int64
	err := sqlx.Select(q, &ids, `SELECT fm.user_id FROM family_members fm JOIN users u ON u.id = fm.user_id
		WHERE fm.family_id = ? AND u.active = TRUE AND fm.role IN ('owner','parent') ORDER BY fm.user_id`, familyID)
	return ids, err
}

func cleanText(s string, max int, field string) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > max {
		return "", httpx.Invalid(fmt.Sprintf("%s is too long (max %d characters)", field, max))
	}
	return s, nil
}

// Create starts a discussion. The creator is always a participant; without an explicit
// list, all owners and parents take part.
func (s *Service) Create(scope services.AccessScope, in CreateInput) (*Detail, error) {
	if !scope.Can(services.CapDiscussionsJoin) && !scope.Can(services.CapDiscussionsAll) {
		return nil, services.ErrPermission
	}
	title, err := cleanText(in.Title, maxTitleLen, "title")
	if err != nil {
		return nil, err
	}
	if title == "" {
		return nil, httpx.Invalid("title is required")
	}
	if in.Topic == "" {
		in.Topic = "other"
	}
	if !validTopic(in.Topic) {
		return nil, httpx.Invalid("invalid topic")
	}
	text, err := cleanText(in.Message, maxMessageLen, "message")
	if err != nil {
		return nil, err
	}
	var relatedType *string
	var relatedID *int64
	if in.RelatedType != nil && strings.TrimSpace(*in.RelatedType) != "" {
		rt := strings.TrimSpace(*in.RelatedType)
		if len(rt) > 40 || in.RelatedID == nil || *in.RelatedID <= 0 {
			return nil, httpx.Invalid("invalid related item")
		}
		relatedType, relatedID = &rt, in.RelatedID
	}

	tx, err := s.DB.Beginx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if in.PersonID != nil {
		var n int
		if err := tx.Get(&n, `SELECT COUNT(*) FROM persons WHERE id = ? AND family_id = ?`, *in.PersonID, scope.FamilyID); err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, httpx.Invalid("unknown child")
		}
	}
	ids := uniqueIDs(in.ParticipantIDs)
	if len(in.ParticipantIDs) == 0 {
		if ids, err = defaultParticipants(tx, scope.FamilyID); err != nil {
			return nil, err
		}
	}
	if !slices.Contains(ids, scope.UserID) {
		ids = append(ids, scope.UserID)
	}
	if err := checkParticipants(tx, scope.FamilyID, ids); err != nil {
		return nil, err
	}

	res, err := tx.Exec(`INSERT INTO discussions (family_id, title, topic, status, person_id, related_type, related_id, created_by, created_at, updated_at)
		VALUES (?, ?, ?, 'open', ?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`,
		scope.FamilyID, title, in.Topic, in.PersonID, relatedType, relatedID, scope.UserID)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	for _, uid := range ids {
		if _, err := tx.Exec(`INSERT INTO discussion_participants (discussion_id, user_id, created_at) VALUES (?, ?, UTC_TIMESTAMP())`, id, uid); err != nil {
			return nil, err
		}
	}
	var msgID int64
	if text != "" {
		if msgID, err = insertMessage(tx, id, scope.UserID, KindMessage, text); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	d, err := s.Get(scope, id)
	if err != nil {
		return nil, err
	}
	if msgID > 0 {
		s.notifyMessage(scope, &d.Discussion, msgID, text)
	}
	return d, nil
}

func insertMessage(tx *sqlx.Tx, discussionID, userID int64, kind, text string) (int64, error) {
	res, err := tx.Exec(`INSERT INTO discussion_messages (discussion_id, user_id, kind, text, created_at) VALUES (?, ?, ?, ?, UTC_TIMESTAMP())`,
		discussionID, userID, kind, text)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`UPDATE discussions SET last_message_at = UTC_TIMESTAMP(), updated_at = UTC_TIMESTAMP() WHERE id = ?`, discussionID); err != nil {
		return 0, err
	}
	if err := markRead(tx, userID, discussionID, id); err != nil {
		return 0, err
	}
	return id, nil
}

// ensureParticipant adds a member who sees every discussion to the participants when
// they write in a thread, so that they get notified about answers.
func ensureParticipant(tx *sqlx.Tx, discussionID, userID int64) error {
	_, err := tx.Exec(`INSERT IGNORE INTO discussion_participants (discussion_id, user_id, created_at) VALUES (?, ?, UTC_TIMESTAMP())`, discussionID, userID)
	return err
}

// requireParticipant checks under lock that the member may write: members with
// discussions.all join as participant, everyone else must still be a participant (a
// concurrent removal wins).
func requireParticipant(tx *sqlx.Tx, scope services.AccessScope, discussionID int64) error {
	if scope.Can(services.CapDiscussionsAll) {
		return ensureParticipant(tx, discussionID, scope.UserID)
	}
	var participant int64
	err := tx.Get(&participant, `SELECT user_id FROM discussion_participants WHERE discussion_id = ? AND user_id = ? FOR UPDATE`, discussionID, scope.UserID)
	if errors.Is(err, sql.ErrNoRows) {
		return services.ErrPermission
	}
	return err
}

// AddMessage appends a message to an open discussion. Messages cannot be changed later.
func (s *Service) AddMessage(scope services.AccessScope, id int64, text string) (*Message, error) {
	d, err := s.get(scope, id)
	if err != nil {
		return nil, err
	}
	if !canPost(scope, d) {
		return nil, services.ErrPermission
	}
	if d.Status != StatusOpen {
		return nil, httpx.Invalid("the discussion is closed; reopen it to write")
	}
	text, err = cleanText(text, maxMessageLen, "message")
	if err != nil {
		return nil, err
	}
	if text == "" {
		return nil, httpx.Invalid("message is required")
	}
	tx, err := s.DB.Beginx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	// Re-check status and participation under lock: a concurrent close or removal wins.
	var status string
	if err := tx.Get(&status, `SELECT status FROM discussions WHERE id = ? AND family_id = ? FOR UPDATE`, id, scope.FamilyID); err != nil {
		return nil, err
	}
	if status != StatusOpen {
		return nil, httpx.Invalid("the discussion is closed; reopen it to write")
	}
	if err := requireParticipant(tx, scope, id); err != nil {
		return nil, err
	}
	msgID, err := insertMessage(tx, id, scope.UserID, KindMessage, text)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	msg, err := s.message(scope.FamilyID, msgID)
	if err != nil {
		return nil, err
	}
	s.notifyMessage(scope, d, msgID, text)
	return msg, nil
}

func (s *Service) message(familyID, id int64) (*Message, error) {
	var m Message
	err := s.DB.Get(&m, `SELECT m.id, m.discussion_id, m.user_id, m.kind, m.text, m.created_at, u.email AS author_email, u.display_name AS author_display_name
		FROM discussion_messages m
		JOIN discussions d ON d.id = m.discussion_id AND d.family_id = ?
		LEFT JOIN users u ON u.id = m.user_id
		WHERE m.id = ?`, familyID, id)
	if err != nil {
		return nil, err
	}
	m.hydrate()
	return &m, nil
}

// Close ends a discussion with a result note.
func (s *Service) Close(scope services.AccessScope, id int64, note string) (*Detail, error) {
	d, err := s.get(scope, id)
	if err != nil {
		return nil, err
	}
	if !canPost(scope, d) {
		return nil, services.ErrPermission
	}
	note, err = cleanText(note, maxNoteLen, "result note")
	if err != nil {
		return nil, err
	}
	if note == "" {
		return nil, httpx.Invalid("a result note is required to close the discussion")
	}
	if d.Status == StatusClosed {
		return nil, httpx.Invalid("the discussion is already closed")
	}
	eventID, err := s.changeStatus(scope, id, func(tx *sqlx.Tx) error {
		res, err := tx.Exec(`UPDATE discussions SET status = 'closed', result_note = ?, closed_by = ?, closed_at = UTC_TIMESTAMP(), updated_at = UTC_TIMESTAMP()
			WHERE id = ? AND family_id = ? AND status = 'open'`, note, scope.UserID, id, scope.FamilyID)
		if err != nil {
			return err
		}
		// Another member changed the status first: record nothing, notify nobody.
		if n, _ := res.RowsAffected(); n == 0 {
			return httpx.Invalid("the discussion is already closed")
		}
		return nil
	}, KindClosed, note)
	if err != nil {
		return nil, err
	}
	s.notifyStatus(scope, d, eventID, KindClosed, note)
	return s.Get(scope, id)
}

// Reopen opens a closed discussion again. The earlier result stays in the thread.
func (s *Service) Reopen(scope services.AccessScope, id int64) (*Detail, error) {
	d, err := s.get(scope, id)
	if err != nil {
		return nil, err
	}
	if !canPost(scope, d) {
		return nil, services.ErrPermission
	}
	if d.Status == StatusOpen {
		return nil, httpx.Invalid("the discussion is already open")
	}
	eventID, err := s.changeStatus(scope, id, func(tx *sqlx.Tx) error {
		res, err := tx.Exec(`UPDATE discussions SET status = 'open', result_note = NULL, closed_by = NULL, closed_at = NULL, updated_at = UTC_TIMESTAMP()
			WHERE id = ? AND family_id = ? AND status = 'closed'`, id, scope.FamilyID)
		if err != nil {
			return err
		}
		// Another member changed the status first: record nothing, notify nobody.
		if n, _ := res.RowsAffected(); n == 0 {
			return httpx.Invalid("the discussion is already open")
		}
		return nil
	}, KindReopened, "")
	if err != nil {
		return nil, err
	}
	s.notifyStatus(scope, d, eventID, KindReopened, "")
	return s.Get(scope, id)
}

func (s *Service) changeStatus(scope services.AccessScope, id int64, update func(*sqlx.Tx) error, kind, text string) (int64, error) {
	tx, err := s.DB.Beginx()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := update(tx); err != nil {
		return 0, err
	}
	if err := requireParticipant(tx, scope, id); err != nil {
		return 0, err
	}
	eventID, err := insertMessage(tx, id, scope.UserID, kind, text)
	if err != nil {
		return 0, err
	}
	return eventID, tx.Commit()
}

// SetParticipants replaces the participant list. The creator always stays a participant.
func (s *Service) SetParticipants(scope services.AccessScope, id int64, userIDs []int64) (*Detail, error) {
	d, err := s.get(scope, id)
	if err != nil {
		return nil, err
	}
	if !canManage(scope, d) {
		return nil, services.ErrPermission
	}
	ids := uniqueIDs(userIDs)
	if d.CreatedBy != nil && !slices.Contains(ids, *d.CreatedBy) {
		var active int
		if err := s.DB.Get(&active, `SELECT COUNT(*) FROM family_members fm JOIN users u ON u.id = fm.user_id WHERE fm.family_id = ? AND fm.user_id = ? AND fm.role <> 'viewer' AND u.active = TRUE`, scope.FamilyID, *d.CreatedBy); err != nil {
			return nil, err
		}
		if active > 0 {
			ids = append(ids, *d.CreatedBy)
		}
	}
	tx, err := s.DB.Beginx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := checkParticipants(tx, scope.FamilyID, ids); err != nil {
		return nil, err
	}
	q, args, err := sqlx.In(`DELETE FROM discussion_participants WHERE discussion_id = ? AND user_id NOT IN (?)`, id, ids)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(q, args...); err != nil {
		return nil, err
	}
	for _, uid := range ids {
		if err := ensureParticipant(tx, id, uid); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	detail, err := s.Get(scope, id)
	if errors.Is(err, sql.ErrNoRows) {
		// The member removed themselves and no longer sees the discussion.
		return nil, nil
	}
	return detail, err
}

// recipients returns the other participants grouped by UI language.
func (s *Service) recipients(d *Discussion, authorID int64) map[string][]int64 {
	out := map[string][]int64{}
	// Read participants from the database instead of the possibly stale
	// in-memory list: removed participants must not receive message texts.
	// Only current, active members whose role still allows discussions get notified.
	var rows []struct {
		ID     int64  `db:"id"`
		Locale string `db:"locale"`
	}
	if err := s.DB.Select(&rows, `SELECT u.id, u.locale FROM discussion_participants dp
		JOIN users u ON u.id = dp.user_id
		JOIN family_members fm ON fm.user_id = u.id
		WHERE dp.discussion_id = ? AND fm.family_id = ? AND u.id <> ?
			AND u.active = TRUE AND fm.role IN ('owner','parent','caregiver')`, d.ID, d.FamilyID, authorID); err != nil {
		return out
	}
	for _, r := range rows {
		loc := "de"
		if r.Locale == "en" {
			loc = "en"
		}
		out[loc] = append(out[loc], r.ID)
	}
	return out
}

func (s *Service) authorName(userID int64) string {
	var row struct {
		Email       string  `db:"email"`
		DisplayName *string `db:"display_name"`
	}
	if err := s.DB.Get(&row, `SELECT email, display_name FROM users WHERE id = ?`, userID); err != nil {
		return ""
	}
	if row.DisplayName != nil && *row.DisplayName != "" {
		return *row.DisplayName
	}
	return row.Email
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}

var notifyTexts = map[string]map[string]string{
	"de": {"message": "Neue Nachricht: %s", "closed": "Besprechung abgeschlossen: %s", "reopened": "Besprechung wieder geöffnet: %s", "result": "Ergebnis: %s", "reopened_by": "%s hat die Besprechung wieder geöffnet."},
	"en": {"message": "New message: %s", "closed": "Discussion closed: %s", "reopened": "Discussion reopened: %s", "result": "Result: %s", "reopened_by": "%s reopened the discussion."},
}

func (s *Service) notifyMessage(scope services.AccessScope, d *Discussion, msgID int64, text string) {
	if s.Notify == nil {
		return
	}
	// Reload participants: the author may have been added just now.
	if fresh, err := s.get(scope, d.ID); err == nil {
		d = fresh
	}
	author := s.authorName(scope.UserID)
	for loc, ids := range s.recipients(d, scope.UserID) {
		_ = s.Notify.Send(notify.Message{
			FamilyID:  scope.FamilyID,
			UserIDs:   ids,
			Kind:      "discussion.message",
			Title:     fmt.Sprintf(notifyTexts[loc]["message"], d.Title),
			Body:      author + ": " + truncateRunes(text, 300),
			Link:      fmt.Sprintf("/discussions/%d", d.ID),
			DedupeKey: fmt.Sprintf("discussion.message:%d", msgID),
		})
	}
}

func (s *Service) notifyStatus(scope services.AccessScope, d *Discussion, eventID int64, kind, note string) {
	if s.Notify == nil {
		return
	}
	if fresh, err := s.get(scope, d.ID); err == nil {
		d = fresh
	}
	author := s.authorName(scope.UserID)
	for loc, ids := range s.recipients(d, scope.UserID) {
		body := fmt.Sprintf(notifyTexts[loc]["reopened_by"], author)
		if kind == KindClosed {
			body = fmt.Sprintf(notifyTexts[loc]["result"], truncateRunes(note, 300))
		}
		_ = s.Notify.Send(notify.Message{
			FamilyID:  scope.FamilyID,
			UserIDs:   ids,
			Kind:      "discussion.message",
			Title:     fmt.Sprintf(notifyTexts[loc][kind], d.Title),
			Body:      body,
			Link:      fmt.Sprintf("/discussions/%d", d.ID),
			DedupeKey: fmt.Sprintf("discussion.status:%d", eventID),
		})
	}
}
