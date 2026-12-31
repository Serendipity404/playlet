package store

import (
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	_ "github.com/mattn/go-sqlite3"
)

type Store struct {
	db       *sql.DB
	mu       sync.Mutex // Serialize session checks with revocation and bound concurrent Argon2 memory.
	sessions map[string]loginSession
	adult    map[string]bool
	allowed  func(User, string) bool
}

func Open(path string) (*Store, error) {
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return nil, errors.New("数据库需要绝对路径")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	name := filepath.ToSlash(path)
	if !strings.HasPrefix(name, "/") {
		name = "/" + name
	}
	u := url.URL{Scheme: "file", Path: name, RawQuery: "_foreign_keys=on&_busy_timeout=5000&_txlock=immediate"}
	db, err := sql.Open("sqlite3", u.String())
	if err != nil {
		return nil, err
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db, sessions: make(map[string]loginSession), adult: make(map[string]bool)}, nil
}

func (s *Store) DB() *sql.DB { return s.db }
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.sessions)
	clear(s.adult)
	return s.db.Close()
}

func migrate(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	switch version {
	case 0:
		_, err := tx.Exec(`CREATE TABLE users (
			id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE,
			salt BLOB NOT NULL, password_hash BLOB NOT NULL,
			admin INTEGER NOT NULL, download INTEGER NOT NULL,
			sources TEXT NOT NULL DEFAULT '["*"]', disabled INTEGER NOT NULL DEFAULT 0
		);
		CREATE TABLE library (
			user_id INTEGER NOT NULL REFERENCES users(id), kind TEXT NOT NULL,
			key TEXT NOT NULL, value TEXT NOT NULL, updated INTEGER NOT NULL,
			deleted INTEGER NOT NULL, PRIMARY KEY(user_id, kind, key)
		);
		CREATE INDEX library_recent ON library(user_id, updated DESC);
		PRAGMA user_version=1;`)
		if err != nil {
			return err
		}
		fallthrough
	case 1:
		_, err := tx.Exec(`CREATE TABLE login_recovery (
			id INTEGER PRIMARY KEY CHECK (id=1),
			user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			digest BLOB NOT NULL CHECK (length(digest)=32)
		);
		PRAGMA user_version=2;`)
		if err != nil {
			return err
		}
		fallthrough
	case 2:
		_, err := tx.Exec(`CREATE TABLE adult_access (
			user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE
		);
		PRAGMA user_version=3;`)
		if err != nil {
			return err
		}
	case 3:
	default:
		return errors.New("不支持的数据库版本")
	}
	return tx.Commit()
}

func (s *Store) HasUsers() (bool, error) {
	var exists bool
	err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM users)`).Scan(&exists)
	return exists, err
}
