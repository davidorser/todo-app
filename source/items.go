package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	maxTitle = 500    // length of a title or a subtitle, see textLength
	maxNote  = 10_000 // length of a note
	maxIcon  = 20     // length of an icon. Some emoji are made of many characters
	maxExtra = 10_000 // bytes of extra details on one item
	maxDepth = 50     // how many items deep one item can be inside others
)

// item is a to-do, a list, or anything else that is a line with maybe more lines
// inside it. The text in backquotes is a field's name in JSON.
//
// A new kind of detail needs a field here, a column in the database, and a word in
// itemColumns, scanItem and writeItem. Everything else works by itself.
type item struct {
	ID       string  `json:"id"`
	Parent   string  `json:"parent"`   // the id of the item it is inside
	Position float64 `json:"position"` // its order in there, lowest first

	Title    string `json:"title"`
	Subtitle string `json:"subtitle"` // a smaller line below it, for facts looked up later
	Note     string `json:"note"`     // a longer text
	WhenDone string `json:"whenDone"` // what checking it off does: "delete", "done" or "none"
	DoneAt   int64  `json:"doneAt"`   // milliseconds since 1970, or 0 if it isn't done
	Due      string `json:"due"`      // "2027-01-15" or "2027-01-15T17:30", or "" for none
	Created  int64  `json:"created"`  // milliseconds since 1970, set by the browser
	Deleted  bool   `json:"deleted"`
	Color    string `json:"color"` // a word such as "red", or "" for none, see COLORS in app.js
	Icon     string `json:"icon"`  // an emoji, or "" for none

	// Settings for the items inside this one.
	NewItems      string `json:"newItems"`      // the WhenDone that new ones start with
	ShowSubtitles bool   `json:"showSubtitles"` // whether their subtitles are shown

	// A JSON object for details that have no field here. RawMessage means that Go
	// keeps the JSON text as it is, so it can hold things the server knows nothing
	// about.
	Extra json.RawMessage `json:"extra"`

	// The server fills these in, and ignores them in what a browser sends.
	Owner  string       `json:"owner"`  // who made it
	Code   string       `json:"code"`   // empty until the item is first shared
	People []sharedWith `json:"people"` // who it is shared with, without the owner

	ownerID int64 // a small first letter, so that JSON leaves it out
}

// emptyItem has the values that a new item starts with.
func emptyItem(id string) item {
	return item{ID: id, WhenDone: "done", NewItems: "done", Extra: json.RawMessage("{}")}
}

// news is what sync returns: everything a browser hasn't seen yet.
type news struct {
	rev     int64  // the number of the newest change
	home    string // the id of this person's top item
	full    bool   // items is everything they have, so the browser can forget the rest
	items   []item
	waiting int // how many shared lists they haven't added yet
}

// sync stores the changes, then returns everything newer than since, as it is now.
// Each change is a JSON object with an item's id and only the fields that changed.
func (s *store) sync(userID, since int64, changes []json.RawMessage) (news, error) {
	var none news
	tx, err := s.db.Begin()
	if err != nil {
		return none, err
	}
	defer tx.Rollback()

	var reply news
	if reply.home, err = homeOf(tx, userID); err != nil {
		return none, err
	}
	rev, err := newestRev(tx)
	if err != nil {
		return none, err
	}
	if since > rev { // the database was replaced by an older copy
		since = 0
	}
	for _, change := range changes {
		saved, err := saveItem(tx, userID, change)
		if err != nil {
			return none, err
		}
		if !saved {
			since = 0 // their page shows something untrue, so send it everything
		}
	}
	if err := addFirstList(tx, userID, reply.home); err != nil {
		return none, err
	}

	var startOver int64
	if err := tx.QueryRow("SELECT start_over FROM users WHERE id = ?", userID).Scan(&startOver); err != nil {
		return none, err
	}
	if since < startOver {
		since = 0
	}
	reply.full = since == 0
	if reply.rev, err = newestRev(tx); err != nil {
		return none, err
	}
	if reply.items, err = newerItems(tx, userID, since); err != nil {
		return none, err
	}
	shared, err := sharedLists(tx, userID)
	if err != nil {
		return none, err
	}
	for _, l := range shared {
		if !l.Added {
			reply.waiting++
		}
	}
	return reply, tx.Commit()
}

// newestRev returns the number of the newest change. The next change gets the
// number after it.
func newestRev(tx *sql.Tx) (int64, error) {
	var rev int64
	err := tx.QueryRow("SELECT coalesce(max(changed), 0) FROM items").Scan(&rev)
	return rev, err
}

// newestRev does the same for code that isn't in the middle of a transaction.
func (s *store) newestRev() (int64, error) {
	var rev int64
	err := s.db.QueryRow("SELECT coalesce(max(changed), 0) FROM items").Scan(&rev)
	return rev, err
}

// homeOf returns the id of a person's Home, and makes it the first time.
func homeOf(tx *sql.Tx, userID int64) (string, error) {
	var id string
	err := tx.QueryRow("SELECT item_id FROM shares WHERE user_id = ? AND role = 'owner'", userID).Scan(&id)
	if !errors.Is(err, sql.ErrNoRows) {
		return id, err // found it, or something went wrong
	}
	home := emptyItem(rand.Text())
	home.Title, home.WhenDone, home.NewItems, home.ownerID = "Home", "none", "none", userID
	rev, err := newestRev(tx)
	if err != nil {
		return "", err
	}
	if err := writeItem(tx, home, rev+1); err != nil {
		return "", err
	}
	_, err = tx.Exec(`INSERT INTO shares (user_id, item_id, role, added_by, position)
		VALUES (?, ?, 'owner', ?, 0)`, userID, home.ID, userID)
	return home.ID, err
}

// addFirstList makes a list if a person has none of their own, so that there is
// always one to put things on.
func addFirstList(tx *sql.Tx, userID int64, home string) error {
	if has, err := hasInside(tx, home); err != nil || has {
		return err
	}
	first := emptyItem(rand.Text())
	first.Parent, first.Title, first.WhenDone = home, "To-Do", "none"
	first.Created, first.ownerID = time.Now().UnixMilli(), userID
	return recordAndWrite(tx, userID, emptyItem(first.ID), first, true)
}

// Saving a change

// saveItem adds an item or changes one, and reports whether it did. It refuses a
// change that this person isn't allowed to make, or that makes no sense any more.
func saveItem(tx *sql.Tx, userID int64, change json.RawMessage) (bool, error) {
	var which struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(change, &which); err != nil {
		return false, err
	}
	path, err := pathUp(tx, userID, which.ID)
	if err != nil {
		return false, err
	}
	isNew := len(path) == 0
	before := emptyItem(which.ID)
	before.ownerID = userID
	if !isNew {
		if !canSee(path) || len(path) == 1 { // a path of 1 is somebody's Home
			return false, nil
		}
		if before, err = readItem(tx, which.ID); err != nil {
			return false, err
		}
	}

	after, err := withChange(before, change)
	if err != nil || !after.isValid() {
		return false, err
	}
	if !isNew {
		after.Created = before.Created
		if path[0].role == "member" {
			// Where a member keeps a shared item is their own business.
			var sent struct {
				Parent   *string  `json:"parent"`
				Position *float64 `json:"position"`
			}
			if err := json.Unmarshal(change, &sent); err != nil {
				return false, err
			}
			placed, err := placeShared(tx, userID, before.ID, sent.Parent, sent.Position)
			if err != nil || !placed {
				return false, err
			}
			after.Parent, after.Position = before.Parent, before.Position
		}
	}

	allowed, err := mayChange(tx, userID, path, before, after)
	if err != nil || !allowed {
		return false, err
	}
	// Who saw it has to be asked before the change, and again after it.
	sawIt, err := whoSees(tx, path)
	if err != nil {
		return false, err
	}
	if err := recordAndWrite(tx, userID, before, after, isNew); err != nil {
		return false, err
	}
	if !isNew {
		err = tellOthers(tx, userID, sawIt, before, after)
	}
	return true, err
}

// withChange returns a copy of an item with the fields that the change names.
// Unmarshal leaves fields that aren't in the JSON alone, so the rest stays. A change
// to a note can come as a noteEdit instead of the whole text.
func withChange(before item, change json.RawMessage) (item, error) {
	after := before // copies the struct, as in C
	// But a slice in it is only a pointer to the data, which both copies would
	// share. Unmarshal could write over the old text, so give it a new slice.
	after.Extra = nil
	after.People = nil
	if err := json.Unmarshal(change, &after); err != nil {
		return after, err
	}
	if after.Extra == nil {
		after.Extra = before.Extra
	}
	var sent struct {
		NoteEdit *noteEdit `json:"noteEdit"` // nil if there is none
	}
	if err := json.Unmarshal(change, &sent); err != nil {
		return after, err
	}
	if sent.NoteEdit != nil {
		if !sent.NoteEdit.isValid() {
			return after, errBadEdit
		}
		after.Note = sent.NoteEdit.applyTo(before.Note)
	}
	after.Owner, after.Code, after.People = before.Owner, before.Code, before.People
	return after, nil
}

// The page decides what each color looks like, so any short word will do here.
var validColor = regexp.MustCompile(`^[a-z]{0,20}$`)

var validDue = regexp.MustCompile(`^([0-9]{4}-[0-9]{2}-[0-9]{2}(T[0-9]{2}:[0-9]{2})?)?$`)

func (i item) isValid() bool {
	settings := []string{"delete", "done", "none"}
	return validID.MatchString(i.ID) && validID.MatchString(i.Parent) &&
		strings.TrimSpace(i.Title) != "" && textLength(i.Title) <= maxTitle &&
		textLength(i.Subtitle) <= maxTitle && textLength(i.Note) <= maxNote &&
		slices.Contains(settings, i.WhenDone) && slices.Contains(settings, i.NewItems) &&
		validColor.MatchString(i.Color) && textLength(i.Icon) <= maxIcon &&
		validDue.MatchString(i.Due) && i.Created >= 0 && i.DoneAt >= 0 &&
		// It is JSON already, or it couldn't have been read. It must be an object.
		len(i.Extra) <= maxExtra && strings.HasPrefix(string(i.Extra), "{")
}

// mayChange holds the rules for who may change what. `path` is the item's, or
// empty for a new item.
func mayChange(tx *sql.Tx, userID int64, path []step, before, after item) (bool, error) {
	isNew := len(path) == 0
	mine := isNew || ownsPartOf(path, userID)
	if !mine {
		list, err := isList(tx, before)
		if err != nil {
			return false, err
		}
		// Everyone may change what is in a list, but the list itself is its owner's.
		if list && (after.Title != before.Title || after.Parent != before.Parent ||
			after.Deleted != before.Deleted || after.WhenDone != before.WhenDone ||
			after.NewItems != before.NewItems || after.ShowSubtitles != before.ShowSubtitles ||
			after.Subtitle != before.Subtitle || after.Due != before.Due ||
			after.Color != before.Color || after.Icon != before.Icon) {
			return false, nil
		}
	}
	if after.Parent == before.Parent {
		return true, nil
	}

	target, err := pathUp(tx, userID, after.Parent)
	if err != nil {
		return false, err
	}
	if !canSee(target) || target[0].deleted || len(target) >= maxDepth {
		return false, nil
	}
	for _, s := range target {
		if s.id == after.ID {
			return false, nil // it would be inside itself
		}
	}
	// Only its owner may take an item out of the lists it is shared through.
	sameHome := isNew || target[len(target)-1].id == path[len(path)-1].id
	return sameHome || mine, nil
}

// isList tells whether an item is a list, which only its owner may delete: a
// heading with something inside, or anything that is shared by itself.
func isList(tx *sql.Tx, i item) (bool, error) {
	var shared bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM shares WHERE item_id = ?)", i.ID).Scan(&shared); err != nil {
		return false, err
	}
	if shared || i.WhenDone != "none" {
		return shared, nil
	}
	return hasInside(tx, i.ID)
}

func hasInside(tx *sql.Tx, id string) (bool, error) {
	var has bool
	err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM items WHERE parent = ? AND NOT deleted)", id).Scan(&has)
	return has, err
}

// placeShared changes where a member keeps a shared item. A pointer is nil when
// the browser didn't send that field.
func placeShared(tx *sql.Tx, userID int64, id string, parent *string, position *float64) (bool, error) {
	if parent != nil {
		target, err := pathUp(tx, userID, *parent)
		if err != nil {
			return false, err
		}
		// It has to be among their own items, and not inside something shared.
		if !canSee(target) || target[0].deleted || target[len(target)-1].role != "owner" {
			return false, nil
		}
	}
	if parent == nil && position == nil {
		return true, nil
	}
	rev, err := newestRev(tx)
	if err != nil {
		return false, err
	}
	// coalesce takes the first value that isn't NULL, and nil arrives as NULL.
	if _, err := tx.Exec(`UPDATE shares SET parent = coalesce(?, parent), position = coalesce(?, position)
		WHERE user_id = ? AND item_id = ?`, parent, position, userID, id); err != nil {
		return false, err
	}
	_, err = tx.Exec("UPDATE items SET changed = ? WHERE id = ?", rev+1, id) // for their other devices
	return true, err
}

// recordAndWrite adds a line to the history and writes the item. It does nothing
// if the item stays the same.
func recordAndWrite(tx *sql.Tx, userID int64, before, after item, isNew bool) error {
	old, now, err := differences(before, after)
	if err != nil {
		return err
	}
	if len(now) == 0 && !isNew {
		return nil
	}
	if isNew {
		old = map[string]json.RawMessage{} // there was nothing before
	} else if before.Note != after.Note {
		// Of a long note, keep only the lines that changed.
		edit := editBetween(before.Note, after.Note)
		if old["note"], err = json.Marshal(noteLines{edit.At, edit.Old}); err != nil {
			return err
		}
		if now["note"], err = json.Marshal(noteLines{edit.At, edit.New}); err != nil {
			return err
		}
	}
	number, err := record(tx, userID, after.ID, old, now)
	if err != nil {
		return err
	}
	return writeItem(tx, after, number)
}

// record adds a line to the history and returns its number. `before` and `after`
// are anything that can be written as JSON.
func record(tx *sql.Tx, userID int64, itemID string, before, after any) (int64, error) {
	old, err := json.Marshal(before)
	if err != nil {
		return 0, err
	}
	now, err := json.Marshal(after)
	if err != nil {
		return 0, err
	}
	rev, err := newestRev(tx)
	if err != nil {
		return 0, err
	}
	_, err = tx.Exec("INSERT INTO changes (number, item_id, user_id, at, before, after) VALUES (?, ?, ?, ?, ?, ?)",
		rev+1, itemID, userID, time.Now().UnixMilli(), string(old), string(now))
	return rev + 1, err
}

// differences returns the fields that differ, by their JSON names: first as they
// were, then as they are now.
func differences(before, after item) (old, now map[string]json.RawMessage, err error) {
	if old, err = fieldsOf(before); err != nil {
		return nil, nil, err
	}
	if now, err = fieldsOf(after); err != nil {
		return nil, nil, err
	}
	for name := range now { // removing from a map while visiting it is allowed in Go
		if string(old[name]) == string(now[name]) {
			delete(old, name)
			delete(now, name)
		}
	}
	return old, now, nil
}

// fieldsOf turns an item into a map from each field's JSON name to its value.
func fieldsOf(i item) (map[string]json.RawMessage, error) {
	text, err := json.Marshal(i)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	err = json.Unmarshal(text, &fields)
	return fields, err
}

// tellOthers looks after the people for whom more changes than this one item. They
// got a list or lost one, so their browsers must start over.
func tellOthers(tx *sql.Tx, userID int64, sawIt []int64, before, after item) error {
	var affected []int64
	if before.Parent != after.Parent {
		path, err := pathUp(tx, userID, after.ID)
		if err != nil {
			return err
		}
		seeIt, err := whoSees(tx, path)
		if err != nil {
			return err
		}
		for _, id := range slices.Concat(sawIt, seeIt) {
			if !slices.Contains(sawIt, id) || !slices.Contains(seeIt, id) {
				affected = append(affected, id)
			}
		}
	}
	if before.Deleted != after.Deleted {
		// Something inside may be shared with people who don't see this item.
		inside, err := sharedInside(tx, after.ID)
		if err != nil {
			return err
		}
		affected = append(affected, inside...)
		// Someone may keep a list from another person in there. It isn't deleted, and
		// goes to their Home, see newerItems.
		keepers, err := keepersInside(tx, after.ID)
		if err != nil {
			return err
		}
		affected = append(affected, keepers...)
		has, err := hasInside(tx, after.ID)
		if err != nil {
			return err
		}
		if before.Deleted && has { // their browsers have forgotten what is inside
			affected = append(affected, sawIt...)
		}
	}
	return startOver(tx, affected)
}

// startOver makes the browsers of these people fetch everything again.
func startOver(tx *sql.Tx, userIDs []int64) error {
	for _, id := range userIDs {
		if _, err := tx.Exec("UPDATE users SET start_over = (SELECT max(changed) FROM items) WHERE id = ?", id); err != nil {
			return err
		}
	}
	return nil
}

// Walking up and down the tree

// step is one item on the way from an item up to the Home it is in.
type step struct {
	id      string
	owner   int64
	deleted bool
	role    string // this person's role on it, or ""
}

// pathUp returns the item itself, the item it is inside, and so on up to a Home.
// It returns nothing if there is no such item. The loop always ends, because
// mayChange never lets an item into itself.
func pathUp(tx *sql.Tx, userID int64, id string) ([]step, error) {
	var path []step
	for id != "" {
		s := step{id: id}
		var parent string
		err := tx.QueryRow(`SELECT coalesce(items.parent, ''), owner, deleted, coalesce(role, '')
			FROM items LEFT JOIN shares ON item_id = id AND user_id = ? WHERE id = ?`, userID, id).
			Scan(&parent, &s.owner, &s.deleted, &s.role)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		path = append(path, s)
		id = parent
	}
	return path, nil
}

// canSee tells whether the item at the start of the path is shared with this
// person, by itself or with something it is inside. The item may be deleted, but
// nothing above it.
func canSee(path []step) bool {
	seen := false
	for i, s := range path {
		if s.deleted && i > 0 {
			return false
		}
		if s.role == "owner" || s.role == "member" {
			seen = true
		}
	}
	return seen
}

// ownsPartOf tells whether a person owns the item or anything it is inside.
func ownsPartOf(path []step, userID int64) bool {
	for _, s := range path {
		if s.owner == userID {
			return true
		}
	}
	return false
}

// whoSees returns the people who can see the item at the start of the path.
func whoSees(tx *sql.Tx, path []step) ([]int64, error) {
	var people []int64
	for _, s := range path {
		more, err := userIDs(tx, "SELECT user_id FROM shares WHERE item_id = ? AND role != 'invited'", s.id)
		if err != nil {
			return nil, err
		}
		people = append(people, more...)
	}
	return people, nil
}

// sharedInside returns the people with whom anything below this item is shared.
// RECURSIVE makes SQLite repeat the part after UNION with each new row it finds,
// so this visits the whole branch.
func sharedInside(tx *sql.Tx, id string) ([]int64, error) {
	return userIDs(tx, `WITH RECURSIVE inside(id) AS (
			SELECT id FROM items WHERE parent = ?
			UNION
			SELECT items.id FROM items JOIN inside ON items.parent = inside.id)
		SELECT user_id FROM shares JOIN inside ON inside.id = item_id WHERE role != 'invited'`, id)
}

// keepersInside returns the people who keep something that was shared with them in
// this item, or anywhere below it.
func keepersInside(tx *sql.Tx, id string) ([]int64, error) {
	return userIDs(tx, `WITH RECURSIVE inside(id) AS (
			SELECT ?
			UNION
			SELECT items.id FROM items JOIN inside ON items.parent = inside.id)
		SELECT user_id FROM shares JOIN inside ON inside.id = parent WHERE role = 'member'`, id)
}

// leadsHome tells whether a person gets from an item to their Home by going up. For
// something shared with them, "up" is the place where they keep it. It is false if
// anything on the way is deleted, or belongs to a list that they have lost.
func leadsHome(tx *sql.Tx, userID int64, home, id string) (bool, error) {
	// Two lists that were moved into each other would go around forever, so the
	// number of steps has a limit.
	for range 2 * maxDepth {
		if id == home {
			return true, nil
		}
		var deleted bool
		err := tx.QueryRow(`SELECT coalesce(mine.parent, items.parent, ''), deleted
			FROM items LEFT JOIN shares AS mine
				ON mine.item_id = items.id AND mine.user_id = ? AND mine.role = 'member'
			WHERE items.id = ?`, userID, id).Scan(&id, &deleted)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil || deleted {
			return false, err
		}
	}
	return false, nil
}

func userIDs(tx *sql.Tx, query, id string) ([]int64, error) {
	rows, err := tx.Query(query, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// Reading and writing one item

// itemColumns are the columns that scanItem reads, in its order.
const itemColumns = `items.id, coalesce(items.parent, ''), items.position, title, subtitle, note,
	when_done, done_at, due, created, deleted, color, icon, new_items, show_subtitles, extra,
	users.name, coalesce(code, ''), owner`

// scanItem reads one row. Both a single row and a list of rows have a Scan method,
// so this takes that method itself, like a function pointer in C. `more` is for
// columns after the ones in itemColumns.
func scanItem(scan func(...any) error, more ...any) (item, error) {
	var i item
	var extra string
	into := []any{&i.ID, &i.Parent, &i.Position, &i.Title, &i.Subtitle, &i.Note,
		&i.WhenDone, &i.DoneAt, &i.Due, &i.Created, &i.Deleted, &i.Color, &i.Icon, &i.NewItems, &i.ShowSubtitles, &extra,
		&i.Owner, &i.Code, &i.ownerID}
	err := scan(append(into, more...)...)
	i.Extra = json.RawMessage(extra)
	i.People = []sharedWith{}
	return i, err
}

func readItem(tx *sql.Tx, id string) (item, error) {
	row := tx.QueryRow("SELECT "+itemColumns+" FROM items JOIN users ON users.id = owner WHERE items.id = ?", id)
	return scanItem(row.Scan)
}

// writeItem adds the item, or replaces what is there. nullif turns "" into NULL,
// which is how the database says that a Home is inside nothing.
func writeItem(tx *sql.Tx, i item, number int64) error {
	_, err := tx.Exec(`INSERT INTO items (id, parent, position, title, subtitle, note,
			when_done, done_at, due, created, deleted, color, icon, new_items, show_subtitles, extra, owner, changed)
		VALUES (?, nullif(?, ''), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET parent = excluded.parent, position = excluded.position,
			title = excluded.title, subtitle = excluded.subtitle, note = excluded.note,
			when_done = excluded.when_done, done_at = excluded.done_at, due = excluded.due,
			deleted = excluded.deleted, color = excluded.color, icon = excluded.icon, new_items = excluded.new_items,
			show_subtitles = excluded.show_subtitles, extra = excluded.extra, changed = excluded.changed`,
		i.ID, i.Parent, i.Position, i.Title, i.Subtitle, i.Note,
		i.WhenDone, i.DoneAt, i.Due, i.Created, i.Deleted, i.Color, i.Icon, i.NewItems, i.ShowSubtitles, string(i.Extra),
		i.ownerID, number)
	return err
}

// newerItems returns the items this person can see that changed after `since`. A
// browser that starts from 0 has no use for the deleted ones.
//
// The query first goes up from each item shared with them, to leave out those
// inside something deleted. Then it goes down from the rest. A member sees a
// shared item in the place they gave it, or in their Home if that place is gone.
func newerItems(tx *sql.Tx, userID, since int64) ([]item, error) {
	rows, err := tx.Query(`WITH RECURSIVE
		above(start, id) AS (
			SELECT item_id, item_id FROM shares WHERE user_id = ? AND role != 'invited'
			UNION
			SELECT start, items.parent FROM above JOIN items ON items.id = above.id
			WHERE items.parent IS NOT NULL),
		visible(id) AS (
			SELECT start FROM above JOIN items ON items.id = above.id
			GROUP BY start HAVING NOT max(deleted AND items.id != start)
			UNION
			SELECT items.id FROM visible JOIN items ON items.parent = visible.id
			JOIN items AS parents ON parents.id = visible.id WHERE NOT parents.deleted)
		SELECT `+itemColumns+`, coalesce(mine.parent, ''), coalesce(mine.position, 0)
		FROM items JOIN visible ON visible.id = items.id
		JOIN users ON users.id = owner
		LEFT JOIN shares AS mine ON mine.item_id = items.id AND mine.user_id = ? AND role = 'member'
		WHERE changed > ? AND (NOT deleted OR ? > 0)
		ORDER BY changed, items.id`, userID, userID, since, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	newer := []item{}
	places := map[string]string{} // for each shared item, the id of where they keep it
	for rows.Next() {
		var parent string
		var position float64
		i, err := scanItem(rows.Scan, &parent, &position)
		if err != nil {
			return nil, err
		}
		if parent != "" {
			i.Parent, i.Position = parent, position
			places[i.ID] = parent
		}
		newer = append(newer, i)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	home, err := homeOf(tx, userID)
	if err != nil {
		return nil, err
	}
	for i := range newer {
		if place, isShared := places[newer[i].ID]; isShared {
			found, err := leadsHome(tx, userID, home, place)
			if err != nil {
				return nil, err
			}
			if !found {
				newer[i].Parent = home
			}
		}
		if newer[i].Code == "" {
			continue // never shared
		}
		if newer[i].People, err = peopleOn(tx, newer[i].ID); err != nil {
			return nil, err
		}
	}
	return newer, nil
}
