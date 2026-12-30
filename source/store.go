package main

import (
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

var (
	errNoUser     = errors.New("no such account")
	errNotAllowed = errors.New("this person can't do that to this item")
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
