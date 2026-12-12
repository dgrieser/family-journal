package lists

import (
	"database/sql"
	"encoding/json"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/sharelinks"
)

// shareResolver exposes lists through public share links (target type "list").
type shareResolver struct{ s *Service }

// Owns accepts lists of the family that are not private. Parent lists can be shared
// because only owners and parents may create share links.
func (r shareResolver) Owns(familyID, targetID int64) bool {
	var n int
	err := r.s.DB.Get(&n, `SELECT COUNT(*) FROM lists WHERE id = ? AND family_id = ? AND visibility <> 'private'`, targetID, familyID)
	return err == nil && n > 0
}

// View returns title, kind and items without any user data.
func (r shareResolver) View(link sharelinks.Link) (any, error) {
	var v PublicView
	if err := r.s.DB.Get(&v, `SELECT title, kind FROM lists WHERE id = ? AND family_id = ? AND visibility <> 'private'`, link.TargetID, link.FamilyID); err != nil {
		return nil, err
	}
	v.Items = []PublicItem{}
	if err := r.s.DB.Select(&v.Items, `SELECT id, text, quantity, done FROM list_items WHERE list_id = ? ORDER BY sort_order, id`, link.TargetID); err != nil {
		return nil, err
	}
	return v, nil
}

// Action ticks or unticks one item: body {"item_id": N, "done": bool}.
func (r shareResolver) Action(link sharelinks.Link, body []byte) (any, error) {
	var req struct {
		ItemID int64 `json:"item_id"`
		Done   bool  `json:"done"`
	}
	if err := json.Unmarshal(body, &req); err != nil || req.ItemID <= 0 {
		return nil, httpx.Invalid("invalid payload")
	}
	res, err := r.s.DB.Exec(`UPDATE list_items i JOIN lists l ON l.id = i.list_id
		SET i.done = ?, i.done_by_user_id = NULL, i.done_at = IF(?, UTC_TIMESTAMP(), NULL), i.updated_at = UTC_TIMESTAMP()
		WHERE i.id = ? AND i.list_id = ? AND l.family_id = ? AND l.visibility <> 'private'`,
		req.Done, req.Done, req.ItemID, link.TargetID, link.FamilyID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var exists int
		if err := r.s.DB.Get(&exists, `SELECT COUNT(*) FROM list_items WHERE id = ? AND list_id = ?`, req.ItemID, link.TargetID); err != nil {
			return nil, err
		}
		if exists == 0 {
			return nil, sql.ErrNoRows
		}
	}
	r.s.touch(link.TargetID)
	return r.View(link)
}
