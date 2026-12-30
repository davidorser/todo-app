package main

import (
	"crypto/rand"
	"database/sql"
	"strings"
)

// Each row in the table `shares` gives one person one item, with everything
// inside it. Its role is:
//
//	'owner'    on a person's own Home only
//	'invited'  may find the item, but hasn't added it yet
//	'member'   added it, and uses it

// sharedWith is one person that an item is shared with.
type sharedWith struct {
	Name    string `json:"name"`
	AddedBy string `json:"addedBy"` // who shared it with them
}

// foundList is one search result.
type foundList struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Code  string `json:"code"`
	Owner string `json:"owner"`
	Added bool   `json:"added"` // this person already has it
}

// share lets another person find an item. Anyone who has the item can do that. It
// gets its code the first time, and keeps it.
func (s *store) share(userID int64, itemID string, otherID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	path, err := pathUp(tx, userID, itemID)
	if err != nil {
		return err
	}
	if !canSee(path) || path[0].deleted || len(path) == 1 { // a path of 1 is a Home
		return errNotAllowed
	}
	theirs, err := pathUp(tx, otherID, itemID)
	if err != nil {
		return err
	}
	if canSee(theirs) || theirs[0].role == "invited" {
		return nil // they have it already, maybe as a part of something else
	}

	var code string
	if err := tx.QueryRow("SELECT coalesce(code, '') FROM items WHERE id = ?", itemID).Scan(&code); err != nil {
		return err
	}
	if code == "" {
		if code, err = newCode(tx); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT INTO shares (user_id, item_id, role, added_by, position)
		VALUES (?, ?, 'invited', ?, 0)`, otherID, itemID, userID); err != nil {
		return err
	}
	number, err := recordPerson(tx, userID, itemID, otherID, true)
	if err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE items SET code = ?, changed = ? WHERE id = ?", code, number, itemID); err != nil {
		return err
	}
	return tx.Commit()
}

// recordPerson writes in the history that someone was added to an item or taken
// off it, and returns the number of that change.
func recordPerson(tx *sql.Tx, userID int64, itemID string, otherID int64, added bool) (int64, error) {
	var name string
	if err := tx.QueryRow("SELECT name FROM users WHERE id = ?", otherID).Scan(&name); err != nil {
		return 0, err
	}
	none, person := map[string]string{}, map[string]string{"person": name}
	if added {
		return record(tx, userID, itemID, none, person)
	}
	return record(tx, userID, itemID, person, none)
}

// newCode makes a code that no item has or had, such as KQ4M-X7RP. Two equal
// ones are very unlikely, but it looks anyway, and tries again if needed.
func newCode(tx *sql.Tx) (string, error) {
	for {
		text := rand.Text()
		code := text[:4] + "-" + text[4:8]
		var taken bool
		err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM items WHERE code = ?)", code).Scan(&taken)
		if err != nil {
			return "", err
		}
		if !taken {
			return code, nil
		}
	}
}

// unshare takes a person off an item. Its owner can take off anyone. Others can
// take off themselves, and the people they added.
func (s *store) unshare(userID int64, itemID string, otherID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	path, err := pathUp(tx, userID, itemID)
	if err != nil {
		return err
	}
	if len(path) < 2 || path[0].deleted {
		return errNotAllowed
	}
	var addedBy int64
	if err := tx.QueryRow("SELECT coalesce(max(added_by), 0) FROM shares WHERE user_id = ? AND item_id = ?",
		otherID, itemID).Scan(&addedBy); err != nil {
		return err
	}
	if addedBy == 0 {
		if canSee(path) {
			return nil // that person is off it already
		}
		return errNotAllowed
	}
	theirs := addedBy == userID && canSee(path)
	if userID != otherID && !theirs && !(canSee(path) && ownsPartOf(path, userID)) {
		return errNotAllowed
	}
	if _, err := tx.Exec("DELETE FROM shares WHERE user_id = ? AND item_id = ?", otherID, itemID); err != nil {
		return err
	}
	number, err := recordPerson(tx, userID, itemID, otherID, false)
	if err != nil {
		return err
	}
	// The new number tells everyone else who is left on the list.
	if _, err := tx.Exec("UPDATE items SET changed = ? WHERE id = ?", number, itemID); err != nil {
		return err
	}
	if err := startOver(tx, []int64{otherID}); err != nil {
		return err
	}
	return tx.Commit()
}

// add puts an item that was shared with this person at the top of their Home.
func (s *store) add(userID int64, itemID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	path, err := pathUp(tx, userID, itemID)
	if err != nil {
		return err
	}
	if canSee(path) {
		return nil // they have it already
	}
	if len(path) == 0 || path[0].role != "invited" {
		return errNotAllowed
	}
	if anyDeleted(path) {
		return errNotAllowed
	}
	home, err := homeOf(tx, userID)
	if err != nil {
		return err
	}
	var first float64 // the lowest position in their Home
	if err := tx.QueryRow(`SELECT min(
		(SELECT coalesce(min(position), 0) FROM items WHERE parent = ? AND NOT deleted),
		(SELECT coalesce(min(position), 0) FROM shares WHERE parent = ? AND user_id = ?))`,
		home, home, userID).Scan(&first); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE shares SET role = 'member', parent = ?, position = ? WHERE user_id = ? AND item_id = ?",
		home, first-1, userID, itemID); err != nil {
		return err
	}
	rev, err := newestRev(tx)
	if err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE items SET changed = ? WHERE id = ?", rev+1, itemID); err != nil {
		return err
	}
	if err := startOver(tx, []int64{userID}); err != nil {
		return err
	}
	return tx.Commit()
}

// peopleOn returns the people an item is shared with, by name.
func peopleOn(tx *sql.Tx, itemID string) ([]sharedWith, error) {
	// `users` and `adders` are two copies of the same table, side by side.
	rows, err := tx.Query(`SELECT users.name, adders.name FROM shares
		JOIN users ON users.id = user_id
		JOIN users AS adders ON adders.id = added_by
		WHERE item_id = ? ORDER BY users.name`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	people := []sharedWith{}
	for rows.Next() {
		var p sharedWith
		if err := rows.Scan(&p.Name, &p.AddedBy); err != nil {
			return nil, err
		}
		people = append(people, p)
	}
	return people, rows.Err()
}

// sharedLists returns everything that is shared with this person by itself, and
// everything of their own that they share.
func sharedLists(tx *sql.Tx, userID int64) ([]foundList, error) {
	rows, err := tx.Query(`SELECT items.id, title, code, users.name, coalesce(mine.role, '') != 'invited'
		FROM items JOIN users ON users.id = items.owner
		LEFT JOIN shares AS mine ON mine.item_id = items.id AND mine.user_id = ?
		WHERE code IS NOT NULL AND NOT deleted AND (mine.role IS NOT NULL OR items.owner = ?)
		AND EXISTS (SELECT 1 FROM shares WHERE item_id = items.id)
		ORDER BY title, users.name, code`, userID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	all := []foundList{}
	for rows.Next() {
		var l foundList
		if err := rows.Scan(&l.ID, &l.Name, &l.Code, &l.Owner, &l.Added); err != nil {
			return nil, err
		}
		all = append(all, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Leave out what is inside something deleted.
	shared := []foundList{}
	for _, l := range all {
		path, err := pathUp(tx, userID, l.ID)
		if err != nil {
			return nil, err
		}
		sees := canSee(path)
		if sees || !l.Added && !anyDeleted(path) {
			l.Added = sees // maybe as a part of something else
			shared = append(shared, l)
		}
	}
	return shared, nil
}

func anyDeleted(path []step) bool {
	for _, s := range path {
		if s.deleted {
			return true
		}
	}
	return false
}

// find searches the shared lists of this person. The text can be part of a name,
// which may match several lists, or a whole code. No text matches all.
func (s *store) find(userID int64, text string) ([]foundList, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	shared, err := sharedLists(tx, userID)
	if err != nil {
		return nil, err
	}
	text = strings.TrimSpace(text)
	found := []foundList{}
	for _, l := range shared {
		nameMatches := strings.Contains(strings.ToLower(l.Name), strings.ToLower(text))
		if nameMatches || plainCode(text) == plainCode(l.Code) {
			found = append(found, l)
		}
	}
	return found, nil
}

// plainCode lets people type a code in small letters and without the dash. Codes
// have no digits 0 and 1, so those must be a misread O and I.
func plainCode(code string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "", "0", "O", "1", "I").Replace(code))
}
