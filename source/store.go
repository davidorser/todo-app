package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

const sessionLength = 90 * 24 * time.Hour

const schema = `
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

// item is one to-do. The text in backquotes is its name in JSON.
type item struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Done    bool   `json:"done"`
	Deleted bool   `json:"deleted"`
	Created int64  `json:"created"` // milliseconds since 1970, set by the browser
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
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	return s, nil
}

func (s *store) close() error {
	return s.db.Close()
}

func (s *store) migrate() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch version {
	case 0:
		if _, err := tx.Exec(schema); err != nil {
			return err
		}
	case 1:
	default:
		return fmt.Errorf("the database is from a newer version of this program (%d)", version)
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
func (s *store) sync(userID, since int64, changes []item) (int64, []item, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, nil, err
	}
	defer tx.Rollback()

	var rev int64
	if err := tx.QueryRow("SELECT coalesce(max(rev), 0) FROM items WHERE user_id = ?", userID).Scan(&rev); err != nil {
		return 0, nil, err
	}
	if since > rev { // the database was replaced by an older copy
		since = 0
	}
	for _, change := range changes {
		rev++
		if change.Deleted {
			change.Text = "" // deleted means gone from the server too
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO items (user_id, id, text, done, deleted, created, rev)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			userID, change.ID, change.Text, change.Done, change.Deleted, change.Created, rev); err != nil {
			return 0, nil, err
		}
	}

	rows, err := tx.Query(`SELECT id, text, done, deleted, created FROM items
		WHERE user_id = ? AND rev > ? ORDER BY rev`, userID, since)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	newer := []item{}
	for rows.Next() {
		var i item
		if err := rows.Scan(&i.ID, &i.Text, &i.Done, &i.Deleted, &i.Created); err != nil {
			return 0, nil, err
		}
		newer = append(newer, i)
	}
	if err := rows.Err(); err != nil {
		return 0, nil, err
	}
	return rev, newer, tx.Commit()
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
