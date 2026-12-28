package main

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

const sessionLength = 90 * 24 * time.Hour

// The database remembers its version, and migrate runs the steps it hasn't had.
// A new database gets both steps. Never edit a step that is already in use: add
// another one instead.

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

var errNoUser = errors.New("no such account")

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
}

// item is one to-do.
type item struct {
	ID      string `json:"id"`
	List    string `json:"list"` // the id of the list it is on
	Text    string `json:"text"`
	Done    bool   `json:"done"`
	Deleted bool   `json:"deleted"`
	Created int64  `json:"created"`
}

// news is what sync returns: everything a browser hasn't seen yet.
type news struct {
	rev   int64
	lists []list
	items []item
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
	if version > 2 {
		return fmt.Errorf("the database is from a newer version of this program (%d)", version)
	}
	if version == 2 {
		return nil
	}
	if version == 1 {
		// An older program can't open the new layout, so keep a copy to go back to.
		name := "before-lists-" + time.Now().Format("20060102-150405") + ".sqlite3"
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
	if version < 1 {
		if _, err := tx.Exec(createVersion1); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(upgradeToVersion2); err != nil {
		return err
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

	var rev int64
	if err := tx.QueryRow(`SELECT max(
		(SELECT coalesce(max(rev), 0) FROM lists),
		(SELECT coalesce(max(rev), 0) FROM items))`).Scan(&rev); err != nil {
		return none, err
	}
	if since > rev { // the database was replaced by an older copy
		since = 0
	}

	// Lists go first, because an item can be on a list that is new as well.
	for _, change := range lists {
		rev++
		if err := saveList(tx, userID, change, rev); err != nil {
			return none, err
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
		if err := saveList(tx, userID, starter, rev); err != nil {
			return none, err
		}
	}
	for _, change := range items {
		rev++
		if err := saveItem(tx, userID, first, change, rev); err != nil {
			return none, err
		}
	}

	reply := news{rev: rev}
	if reply.lists, err = newerLists(tx, userID, since); err != nil {
		return none, err
	}
	if reply.items, err = newerItems(tx, userID, since); err != nil {
		return none, err
	}
	return reply, tx.Commit()
}

// saveList adds a list or changes one. A deleted list stays deleted, and other
// people's lists are left alone.
func saveList(tx *sql.Tx, userID int64, change list, rev int64) error {
	if change.Deleted {
		change.Name = "" // deleted means gone from the server too
	}
	var deleted, member bool
	err := tx.QueryRow(`SELECT deleted, EXISTS (SELECT 1 FROM members WHERE user_id = ? AND list_id = lists.id)
		FROM lists WHERE id = ?`, userID, change.ID).Scan(&deleted, &member)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := tx.Exec("INSERT INTO lists (id, name, remove_done, deleted, created, rev) VALUES (?, ?, ?, ?, ?, ?)",
			change.ID, change.Name, change.RemoveDone, change.Deleted, change.Created, rev); err != nil {
			return err
		}
		_, err = tx.Exec("INSERT INTO members (user_id, list_id) VALUES (?, ?)", userID, change.ID)
		return err
	}
	if err != nil {
		return err
	}
	if deleted || !member {
		return nil
	}
	if _, err := tx.Exec("UPDATE lists SET name = ?, remove_done = ?, deleted = ?, rev = ? WHERE id = ?",
		change.Name, change.RemoveDone, change.Deleted, rev, change.ID); err != nil {
		return err
	}
	if change.Deleted {
		_, err = tx.Exec("DELETE FROM items WHERE list_id = ?", change.ID)
	}
	return err
}

// firstList returns the id of a person's oldest list, or "" if there is none.
func firstList(tx *sql.Tx, userID int64) (string, error) {
	var id string
	err := tx.QueryRow(`SELECT id FROM lists JOIN members ON list_id = id
		WHERE user_id = ? AND NOT deleted ORDER BY created, id LIMIT 1`, userID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// saveItem adds an item or changes one. An item for a list that was deleted
// meanwhile, or that belongs to someone else, is dropped.
func saveItem(tx *sql.Tx, userID int64, first string, change item, rev int64) error {
	if change.Deleted {
		change.Text = "" // deleted means gone from the server too
	}
	if change.List == "" {
		// The browser doesn't know about lists yet: its copy of the app is older,
		// or it hasn't had its first reply. Keep the item where it is, if we have it.
		err := tx.QueryRow(`SELECT items.list_id FROM items JOIN members ON members.list_id = items.list_id
			WHERE user_id = ? AND id = ?`, userID, change.ID).Scan(&change.List)
		if errors.Is(err, sql.ErrNoRows) {
			change.List = first
		} else if err != nil {
			return err
		}
	}
	// The SELECT finds one row if this person has the list, and none if not.
	_, err := tx.Exec(`INSERT OR REPLACE INTO items (list_id, id, text, done, deleted, created, rev)
		SELECT lists.id, ?, ?, ?, ?, ?, ? FROM lists JOIN members ON list_id = lists.id
		WHERE lists.id = ? AND user_id = ? AND NOT lists.deleted`,
		change.ID, change.Text, change.Done, change.Deleted, change.Created, rev, change.List, userID)
	return err
}

func newerLists(tx *sql.Tx, userID, since int64) ([]list, error) {
	rows, err := tx.Query(`SELECT id, name, remove_done, deleted, created FROM lists JOIN members ON list_id = id
		WHERE user_id = ? AND rev > ? ORDER BY rev`, userID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	newer := []list{}
	for rows.Next() {
		var l list
		if err := rows.Scan(&l.ID, &l.Name, &l.RemoveDone, &l.Deleted, &l.Created); err != nil {
			return nil, err
		}
		newer = append(newer, l)
	}
	return newer, rows.Err()
}

func newerItems(tx *sql.Tx, userID, since int64) ([]item, error) {
	rows, err := tx.Query(`SELECT id, items.list_id, text, done, deleted, created
		FROM items JOIN members ON members.list_id = items.list_id
		WHERE user_id = ? AND rev > ? ORDER BY rev`, userID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	newer := []item{}
	for rows.Next() {
		var i item
		if err := rows.Scan(&i.ID, &i.List, &i.Text, &i.Done, &i.Deleted, &i.Created); err != nil {
			return nil, err
		}
		newer = append(newer, i)
	}
	return newer, rows.Err()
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
