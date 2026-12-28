package main

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const sessionLength = 90 * 24 * time.Hour

// The database remembers its version, and migrate runs the steps it hasn't had.
// A new database gets all of them. Never edit a step that is already in use: add
// another one instead.
var upgrades = []string{createVersion1, upgradeToVersion2, upgradeToVersion3}

// Version 1: one list for each person.
const createVersion1 = `
CREATE TABLE users (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL UNIQUE COLLATE NOCASE,
	password TEXT NOT NULL,
	code_hash TEXT NOT NULL -- the last setup code used, empty if none was
);
CREATE TABLE sessions (
	token_hash TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id),
	expires INTEGER NOT NULL
);
CREATE TABLE items (
	user_id INTEGER NOT NULL REFERENCES users(id),
	id TEXT NOT NULL,
	text TEXT NOT NULL,
	done INTEGER NOT NULL,
	deleted INTEGER NOT NULL,
	created INTEGER NOT NULL,
	rev INTEGER NOT NULL,
	PRIMARY KEY (user_id, id)
) WITHOUT ROWID;
CREATE INDEX items_rev ON items (user_id, rev);
PRAGMA user_version = 1;
`

// Version 2: many lists. An item belongs to a list, and `members` says who can
// see which list. Everyone's old items move into a first list called "To-Do".
//
// Revisions are now counted for the whole database and not for each person, so
// that a list can have several members later. Everything gets a revision above
// all the old ones, which makes every browser fetch it again.
const upgradeToVersion2 = `
CREATE TABLE lists (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	remove_done INTEGER NOT NULL, -- 1 if checking an item off removes it
	deleted INTEGER NOT NULL,
	created INTEGER NOT NULL,
	rev INTEGER NOT NULL
) WITHOUT ROWID;
CREATE TABLE members (
	user_id INTEGER NOT NULL REFERENCES users(id),
	list_id TEXT NOT NULL REFERENCES lists(id),
	PRIMARY KEY (user_id, list_id)
) WITHOUT ROWID;
CREATE TABLE new_items (
	list_id TEXT NOT NULL REFERENCES lists(id),
	id TEXT NOT NULL,
	text TEXT NOT NULL,
	done INTEGER NOT NULL,
	deleted INTEGER NOT NULL,
	created INTEGER NOT NULL,
	rev INTEGER NOT NULL,
	PRIMARY KEY (list_id, id)
) WITHOUT ROWID;

INSERT INTO lists (id, name, remove_done, deleted, created, rev)
	SELECT 'first-' || id, 'To-Do', 0, 0, 0, (SELECT coalesce(max(rev), 0) + 1 FROM items) FROM users;
INSERT INTO members (user_id, list_id)
	SELECT id, 'first-' || id FROM users;
INSERT INTO new_items (list_id, id, text, done, deleted, created, rev)
	SELECT 'first-' || user_id, id, text, done, deleted, created, (SELECT max(rev) + 1 FROM items) FROM items;

DROP TABLE items;
ALTER TABLE new_items RENAME TO items;
CREATE INDEX items_rev ON items (rev);
CREATE INDEX lists_rev ON lists (rev);
PRAGMA user_version = 2;
`

// Version 3: lists can be shared. Every list had one member, who becomes its owner.
//
//	role 'owner'    made the list, and decides who else is on it
//	role 'member'   uses the list
//	role 'invited'  may find the list, but hasn't added it yet
//
// A list gets its code when it is first shared, and until then code is NULL. The
// unique index makes the database refuse a second list with the same code.
//
// `extra` is a JSON object with everything about an item that has no column of
// its own, so a new kind of detail needs no change to the database.
//
// The lists get a new revision, which makes every browser fetch them again.
const upgradeToVersion3 = `
CREATE TABLE new_members (
	user_id INTEGER NOT NULL REFERENCES users(id),
	list_id TEXT NOT NULL REFERENCES lists(id),
	role TEXT NOT NULL,
	rev INTEGER NOT NULL, -- when this person added the list
	PRIMARY KEY (user_id, list_id)
) WITHOUT ROWID;
INSERT INTO new_members (user_id, list_id, role, rev)
	SELECT user_id, list_id, 'owner', 0 FROM members;
DROP TABLE members;
ALTER TABLE new_members RENAME TO members;
CREATE INDEX members_list ON members (list_id);

ALTER TABLE lists ADD COLUMN code TEXT;
CREATE UNIQUE INDEX lists_code ON lists (code);
UPDATE lists SET rev = 1 + max(
	(SELECT coalesce(max(rev), 0) FROM lists),
	(SELECT coalesce(max(rev), 0) FROM items));

ALTER TABLE items ADD COLUMN extra TEXT NOT NULL DEFAULT '{}';
PRAGMA user_version = 3;
`

var (
	errNoUser     = errors.New("no such account")
	errNotAllowed = errors.New("this person can't do that to this list")
)

// store is the database, with a method for each thing the app does with it.
type store struct {
	db *sql.DB
}

type user struct {
	id       int64
	name     string
	password string
	codeHash string
}

// list is one named list. The text in backquotes is its name in JSON.
type list struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	RemoveDone bool   `json:"removeDone"` // checking an item off removes it
	Deleted    bool   `json:"deleted"`
	Created    int64  `json:"created"` // milliseconds since 1970, set by the browser

	// The server fills these in, and ignores them in what a browser sends.
	Owner  string   `json:"owner"`
	Code   string   `json:"code"`   // empty until the list is first shared
	People []string `json:"people"` // who it is shared with, without the owner
}

// item is one to-do.
//
// Extra is a JSON object for details that have no field here, such as a longer
// note: {"note": "..."}. RawMessage means that Go keeps the JSON text as it is.
// So the server stores and returns details that it knows nothing about.
type item struct {
	ID      string `json:"id"`
	List    string `json:"list"` // the id of the list it is on
	Text    string `json:"text"`
	Done    bool   `json:"done"`
	Deleted bool   `json:"deleted"`
	Created int64  `json:"created"`

	Extra json.RawMessage `json:"extra,omitempty"`
}

// news is what sync returns: everything a browser hasn't seen yet.
type news struct {
	rev     int64
	lists   []list
	items   []item
	mine    []string // the ids of all this person's lists, seen or not
	waiting int      // how many shared lists they haven't added yet
}

// foundList is one search result.
type foundList struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Code  string `json:"code"`
	Owner string `json:"owner"`
	Added bool   `json:"added"` // this person already has it
}

func databasePath(dataDir string) string {
	return filepath.Join(dataDir, "todo.sqlite3")
}

func openStore(dataDir string) (*store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	path, err := filepath.Abs(databasePath(dataDir))
	if err != nil {
		return nil, err
	}
	// Create the file first, so that only its owner can ever read it.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	file.Close()

	// The default rollback journal is kept on purpose: unlike WAL mode it is
	// safe on the network home folders that shared servers often use.
	address := url.URL{Scheme: "file", Path: path, RawQuery: "_txlock=immediate" +
		"&_pragma=busy_timeout(10000)&_pragma=foreign_keys(1)"}
	db, err := sql.Open("sqlite", address.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &store{db: db}
	if err := s.migrate(dataDir); err != nil {
		db.Close()
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	return s, nil
}

func (s *store) close() error {
	return s.db.Close()
}

// migrate brings the database up to the newest version. All steps are one
// transaction, so a failure halfway leaves the database as it was.
func (s *store) migrate(dataDir string) error {
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	newest := len(upgrades)
	if version > newest {
		return fmt.Errorf("the database is from a newer version of this program (%d)", version)
	}
	if version == newest {
		return nil
	}
	if version > 0 {
		// An older program can't open the new layout, so keep a copy to go back to.
		name := fmt.Sprintf("before-version-%d-%s.sqlite3", newest, time.Now().Format("20060102-150405"))
		if err := s.backup(filepath.Join(dataDir, name)); err != nil {
			return err
		}
		log.Printf("Upgrading the database. The old one is kept as %s", name)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, step := range upgrades[version:] { // leaves out the first `version` steps
		if _, err := tx.Exec(step); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *store) userByName(name string) (user, error) {
	var u user
	err := s.db.QueryRow("SELECT id, name, password, code_hash FROM users WHERE name = ?", name).Scan(&u.id, &u.name, &u.password, &u.codeHash)
	if errors.Is(err, sql.ErrNoRows) {
		return u, errNoUser
	}
	return u, err
}

// claim makes an account, or gives an existing one a new password if codeHash is
// a setup code it hasn't used before. It reports false when neither applies,
// for example because someone else got there first. The lists always stay.
func (s *store) claim(name, passwordHash, codeHash string) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	result, err := tx.Exec(`INSERT INTO users (name, password, code_hash) VALUES (?, ?, ?)
		ON CONFLICT (name) DO UPDATE SET password = excluded.password, code_hash = excluded.code_hash
		WHERE excluded.code_hash != '' AND excluded.code_hash != users.code_hash`, name, passwordHash, codeHash)
	if err != nil {
		return false, err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return false, err
	}
	// A new password signs the account out everywhere.
	if _, err := tx.Exec("DELETE FROM sessions WHERE user_id = (SELECT id FROM users WHERE name = ?)", name); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// Only a hash of each session token or setup code is stored, so a copy of the database
// can't be used to sign in.
func hashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func (s *store) addSession(token string, userID int64, now time.Time) error {
	if _, err := s.db.Exec("DELETE FROM sessions WHERE expires <= ?", now.Unix()); err != nil {
		return err
	}
	_, err := s.db.Exec("INSERT INTO sessions VALUES (?, ?, ?)", hashSecret(token), userID, now.Add(sessionLength).Unix())
	return err
}

func (s *store) userBySession(token string, now time.Time) (user, error) {
	var u user
	err := s.db.QueryRow(`SELECT users.id, users.name, users.code_hash FROM sessions JOIN users ON users.id = user_id
		WHERE token_hash = ? AND expires > ?`, hashSecret(token), now.Unix()).Scan(&u.id, &u.name, &u.codeHash)
	if errors.Is(err, sql.ErrNoRows) {
		return u, errNoUser
	}
	return u, err
}

func (s *store) removeSession(token string) error {
	_, err := s.db.Exec("DELETE FROM sessions WHERE token_hash = ?", hashSecret(token))
	return err
}

// sync stores the changes, then returns everything newer than since. Each
// stored change gets the next revision number, so the last one to arrive wins.
func (s *store) sync(userID, since int64, lists []list, items []item) (news, error) {
	var none news
	tx, err := s.db.Begin()
	if err != nil {
		return none, err
	}
	defer tx.Rollback()

	rev, err := newestRev(tx)
	if err != nil {
		return none, err
	}
	if since > rev { // the database was replaced by an older copy
		since = 0
	}

	// Lists go first, because an item can be on a list that is new as well.
	for _, change := range lists {
		rev++
		saved, err := saveList(tx, userID, change, rev)
		if err != nil {
			return none, err
		}
		if !saved {
			since = 0 // their page shows something untrue, so send it everything
		}
	}
	first, err := firstList(tx, userID)
	if err != nil {
		return none, err
	}
	if first == "" { // a new account
		first = rand.Text()
		rev++
		starter := list{ID: first, Name: "To-Do", Created: time.Now().UnixMilli()}
		if _, err := saveList(tx, userID, starter, rev); err != nil {
			return none, err
		}
	}
	for _, change := range items {
		rev++
		if err := saveItem(tx, userID, first, change, rev); err != nil {
			return none, err
		}
	}

	// Read it again, because a change that was refused didn't use its number.
	var reply news
	if reply.rev, err = newestRev(tx); err != nil {
		return none, err
	}
	if reply.lists, err = newerLists(tx, userID, since); err != nil {
		return none, err
	}
	if reply.items, err = newerItems(tx, userID, since); err != nil {
		return none, err
	}
	if reply.mine, err = listIDs(tx, userID); err != nil {
		return none, err
	}
	if err := tx.QueryRow(`SELECT count(*) FROM members JOIN lists ON lists.id = list_id
		WHERE user_id = ? AND role = 'invited' AND NOT deleted`, userID).Scan(&reply.waiting); err != nil {
		return none, err
	}
	return reply, tx.Commit()
}

// newestRev returns the highest revision number in use.
func newestRev(tx *sql.Tx) (int64, error) {
	var rev int64
	err := tx.QueryRow(`SELECT max(
		(SELECT coalesce(max(rev), 0) FROM lists),
		(SELECT coalesce(max(rev), 0) FROM items),
		(SELECT coalesce(max(rev), 0) FROM members))`).Scan(&rev)
	return rev, err
}

// roleOn returns a person's role on a list, or "" if they have none or the list
// is deleted.
func roleOn(tx *sql.Tx, userID int64, listID string) (string, error) {
	var role string
	err := tx.QueryRow(`SELECT role FROM members JOIN lists ON lists.id = list_id
		WHERE user_id = ? AND list_id = ? AND NOT deleted`, userID, listID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return role, err
}

// saveList adds a list or changes one, and reports whether it did. A deleted list
// stays deleted, and only the owner can change a list.
func saveList(tx *sql.Tx, userID int64, change list, rev int64) (bool, error) {
	if change.Deleted {
		change.Name = "" // deleted means gone from the server too
	}
	var exists bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM lists WHERE id = ?)", change.ID).Scan(&exists); err != nil {
		return false, err
	}
	if !exists {
		if _, err := tx.Exec("INSERT INTO lists (id, name, remove_done, deleted, created, rev) VALUES (?, ?, ?, ?, ?, ?)",
			change.ID, change.Name, change.RemoveDone, change.Deleted, change.Created, rev); err != nil {
			return false, err
		}
		_, err := tx.Exec("INSERT INTO members (user_id, list_id, role, rev) VALUES (?, ?, 'owner', ?)", userID, change.ID, rev)
		return true, err
	}
	role, err := roleOn(tx, userID, change.ID)
	if err != nil || role != "owner" {
		return false, err
	}
	if _, err := tx.Exec("UPDATE lists SET name = ?, remove_done = ?, deleted = ?, rev = ? WHERE id = ?",
		change.Name, change.RemoveDone, change.Deleted, rev, change.ID); err != nil {
		return false, err
	}
	if change.Deleted {
		_, err = tx.Exec("DELETE FROM items WHERE list_id = ?", change.ID)
	}
	return true, err
}

// firstList returns the id of the oldest list a person owns, or "" if there is
// none. Lists that others share with them don't count.
func firstList(tx *sql.Tx, userID int64) (string, error) {
	var id string
	err := tx.QueryRow(`SELECT id FROM lists JOIN members ON list_id = id
		WHERE user_id = ? AND role = 'owner' AND NOT deleted ORDER BY created, id LIMIT 1`, userID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// saveItem adds an item or changes one. An item for a list that was deleted
// meanwhile, or that isn't shared with this person, is dropped.
func saveItem(tx *sql.Tx, userID int64, first string, change item, rev int64) error {
	if change.Deleted {
		change.Text = "" // deleted means gone from the server too
		change.Extra = json.RawMessage("{}")
	}
	if change.List == "" {
		// The browser doesn't know about lists yet: its copy of the app is older,
		// or it hasn't had its first reply. Keep the item where it is, if we have it.
		err := tx.QueryRow(`SELECT items.list_id FROM items JOIN members ON members.list_id = items.list_id
			WHERE user_id = ? AND role != 'invited' AND id = ?`, userID, change.ID).Scan(&change.List)
		if errors.Is(err, sql.ErrNoRows) {
			change.List = first
		} else if err != nil {
			return err
		}
	}
	role, err := roleOn(tx, userID, change.List)
	if err != nil {
		return err
	}
	if role != "owner" && role != "member" {
		return nil
	}
	if len(change.Extra) == 0 {
		// The browser didn't send any, so keep what we have.
		var extra string
		err := tx.QueryRow("SELECT extra FROM items WHERE list_id = ? AND id = ?", change.List, change.ID).Scan(&extra)
		if errors.Is(err, sql.ErrNoRows) {
			extra = "{}"
		} else if err != nil {
			return err
		}
		change.Extra = json.RawMessage(extra)
	}
	_, err = tx.Exec(`INSERT OR REPLACE INTO items (list_id, id, text, done, deleted, created, rev, extra)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		change.List, change.ID, change.Text, change.Done, change.Deleted, change.Created, rev, string(change.Extra))
	return err
}

// In newerLists and newerItems, a list this person added after `since` is all
// new to them, however old it is.

func newerLists(tx *sql.Tx, userID, since int64) ([]list, error) {
	rows, err := tx.Query(`SELECT id, name, remove_done, deleted, created, coalesce(code, '')
		FROM lists JOIN members ON list_id = id
		WHERE user_id = ? AND role != 'invited' AND (lists.rev > ? OR members.rev > ?)
		ORDER BY lists.rev`, userID, since, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	newer := []list{}
	for rows.Next() {
		var l list
		if err := rows.Scan(&l.ID, &l.Name, &l.RemoveDone, &l.Deleted, &l.Created, &l.Code); err != nil {
			return nil, err
		}
		newer = append(newer, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range newer {
		if err := addPeople(tx, &newer[i]); err != nil {
			return nil, err
		}
	}
	return newer, nil
}

// addPeople fills in the list's Owner and People.
func addPeople(tx *sql.Tx, l *list) error {
	rows, err := tx.Query(`SELECT name, role FROM members JOIN users ON users.id = user_id
		WHERE list_id = ? ORDER BY name`, l.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	l.People = []string{}
	for rows.Next() {
		var name, role string
		if err := rows.Scan(&name, &role); err != nil {
			return err
		}
		if role == "owner" {
			l.Owner = name
		} else {
			l.People = append(l.People, name)
		}
	}
	return rows.Err()
}

func listIDs(tx *sql.Tx, userID int64) ([]string, error) {
	rows, err := tx.Query(`SELECT id FROM lists JOIN members ON list_id = id
		WHERE user_id = ? AND role != 'invited' AND NOT deleted`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func newerItems(tx *sql.Tx, userID, since int64) ([]item, error) {
	rows, err := tx.Query(`SELECT id, items.list_id, text, done, deleted, created, extra
		FROM items JOIN members ON members.list_id = items.list_id
		WHERE user_id = ? AND role != 'invited' AND (items.rev > ? OR members.rev > ?)
		ORDER BY items.rev`, userID, since, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	newer := []item{}
	for rows.Next() {
		var i item
		var extra string
		if err := rows.Scan(&i.ID, &i.List, &i.Text, &i.Done, &i.Deleted, &i.Created, &extra); err != nil {
			return nil, err
		}
		i.Extra = json.RawMessage(extra)
		newer = append(newer, i)
	}
	return newer, rows.Err()
}

// Sharing

// share lets another person find a list. Only its owner can do that. The list
// gets its code the first time, and keeps it.
func (s *store) share(userID int64, listID string, otherID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	role, err := roleOn(tx, userID, listID)
	if err != nil {
		return err
	}
	if role != "owner" {
		return errNotAllowed
	}

	var code string
	if err := tx.QueryRow("SELECT coalesce(code, '') FROM lists WHERE id = ?", listID).Scan(&code); err != nil {
		return err
	}
	if code == "" {
		if code, err = newCode(tx); err != nil {
			return err
		}
	}
	rev, err := newestRev(tx)
	if err != nil {
		return err
	}
	rev++
	if _, err := tx.Exec("UPDATE lists SET code = ?, rev = ? WHERE id = ?", code, rev, listID); err != nil {
		return err
	}
	// Sharing twice with the same person changes nothing.
	if _, err := tx.Exec(`INSERT INTO members (user_id, list_id, role, rev) VALUES (?, ?, 'invited', ?)
		ON CONFLICT DO NOTHING`, otherID, listID, rev); err != nil {
		return err
	}
	return tx.Commit()
}

// newCode makes a list code that no list has or had, such as KQ4M-X7RP. Two equal
// ones are very unlikely, but it looks anyway, and tries again if needed.
func newCode(tx *sql.Tx) (string, error) {
	for {
		text := rand.Text()
		code := text[:4] + "-" + text[4:8]
		var taken bool
		err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM lists WHERE code = ?)", code).Scan(&taken)
		if err != nil {
			return "", err
		}
		if !taken {
			return code, nil
		}
	}
}

// unshare takes a person off a list. The owner can take off anyone else, and
// other people can take off themselves.
func (s *store) unshare(userID int64, listID string, otherID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	role, err := roleOn(tx, userID, listID)
	if err != nil {
		return err
	}
	self := userID == otherID
	if role == "" || (role == "owner") == self {
		return errNotAllowed
	}
	rev, err := newestRev(tx)
	if err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM members WHERE user_id = ? AND list_id = ?", otherID, listID); err != nil {
		return err
	}
	// The new revision tells everyone else who is left on the list.
	if _, err := tx.Exec("UPDATE lists SET rev = ? WHERE id = ?", rev+1, listID); err != nil {
		return err
	}
	return tx.Commit()
}

// add puts a list that was shared with this person among their own lists.
func (s *store) add(userID int64, listID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	role, err := roleOn(tx, userID, listID)
	if err != nil {
		return err
	}
	if role == "" {
		return errNotAllowed
	}
	if role != "invited" {
		return nil // they have it already
	}
	rev, err := newestRev(tx)
	if err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE members SET role = 'member', rev = ? WHERE user_id = ? AND list_id = ?",
		rev+1, userID, listID); err != nil {
		return err
	}
	return tx.Commit()
}

// find searches the shared lists that this person is on. The text can be part of
// a name, which may match several lists, or a whole code. No text matches all.
func (s *store) find(userID int64, text string) ([]foundList, error) {
	// `mine` and `owners` are two copies of the same table, side by side.
	rows, err := s.db.Query(`SELECT lists.id, lists.name, lists.code, users.name, mine.role != 'invited'
		FROM members AS mine
		JOIN lists ON lists.id = mine.list_id
		JOIN members AS owners ON owners.list_id = lists.id AND owners.role = 'owner'
		JOIN users ON users.id = owners.user_id
		WHERE mine.user_id = ? AND NOT lists.deleted
		AND EXISTS (SELECT 1 FROM members WHERE list_id = lists.id AND role != 'owner')
		ORDER BY lists.name, users.name, lists.code`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	text = strings.TrimSpace(text)
	found := []foundList{}
	for rows.Next() {
		var l foundList
		if err := rows.Scan(&l.ID, &l.Name, &l.Code, &l.Owner, &l.Added); err != nil {
			return nil, err
		}
		nameMatches := strings.Contains(strings.ToLower(l.Name), strings.ToLower(text))
		if nameMatches || plainCode(text) == plainCode(l.Code) {
			found = append(found, l)
		}
	}
	return found, rows.Err()
}

// plainCode lets people type a code in small letters and without the dash. Codes
// have no digits 0 and 1, so those must be a misread O and I.
func plainCode(code string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "", "0", "O", "1", "I").Replace(code))
}

// backup writes a complete copy, and is safe while the server is running.
func (s *store) backup(path string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	file.Close()
	_, err = s.db.Exec("VACUUM INTO ?", path)
	return err
}
