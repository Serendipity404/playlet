package store

import (
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

type User struct {
	Adult    bool     `json:"-"` // Granted only to this login session.
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	Admin    bool     `json:"admin"`
	Download bool     `json:"download"`
	Sources  []string `json:"sources"`
	Disabled bool     `json:"disabled"`
}

func (u User) Can(source string) bool {
	if u.Disabled || !validSource.MatchString(source) {
		return false
	}
	for _, allowed := range u.Sources {
		if allowed == "*" || allowed == source {
			return true
		}
	}
	return false
}

const userFields = `SELECT id,name,admin,download,sources,disabled FROM users`

var errSession = errors.New("请重新登录")
var errInput = errors.New("参数无效")

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var u User
	var sources string
	if err := row.Scan(&u.ID, &u.Name, &u.Admin, &u.Download, &sources, &u.Disabled); err != nil {
		return User{}, err
	}
	if err := json.Unmarshal([]byte(sources), &u.Sources); err != nil {
		return User{}, err
	}
	return u, nil
}

func (s *Store) activeUser(db interface{ QueryRow(string, ...any) *sql.Row }, session string) (User, error) {
	id, ok := s.sessions[session]
	if !ok {
		return User{}, errSession
	}
	u, err := scanUser(db.QueryRow(userFields+` WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) || u.Disabled {
		return User{}, errSession
	}
	u.Adult = u.Admin && s.adult[session]
	return u, err
}

// SetAdultAccess updates a single session and reports whether the engine is still needed.
func (s *Store) SetAdultAccess(session string, unlocked bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if unlocked {
		if _, ok := s.sessions[session]; ok {
			s.adult[session] = true
		}
	} else {
		delete(s.adult, session)
	}
	return len(s.adult) != 0
}

func (s *Store) User(session string) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeUser(s.db, session)
}

func (s *Store) Handle(action string, p map[string]any) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if action == "register" || action == "login" {
		u, err := authenticate(tx, p, action == "register")
		if err != nil {
			return nil, err
		}
		var token [32]byte
		rand.Read(token[:])
		session := base64.RawURLEncoding.EncodeToString(token[:])
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		s.sessions[session] = u.ID
		return map[string]any{"session": session, "user": u}, nil
	}
	session, _ := p["session"].(string)
	u, err := s.activeUser(tx, session)
	if err != nil {
		return nil, err
	}
	switch action {
	case "me":
		return u, nil
	case "logout":
		delete(s.sessions, session)
		delete(s.adult, session)
	case "users", "updateUser":
		if !u.Admin {
			return nil, errors.New("需要管理员权限")
		}
		if action == "users" {
			return listUsers(tx)
		}
		id, err := updateUser(tx, p)
		if err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		if p["disabled"] == true {
			for token, uid := range s.sessions {
				if uid == id {
					delete(s.sessions, token)
					delete(s.adult, token)
				}
			}
		}
		return true, nil
	case "library":
		records, err := s.readRecords(tx, u, false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"items": records}, nil
	case "save", "forget":
		if err := s.save(tx, u, p, action == "forget"); err != nil {
			return nil, err
		}
	default:
		return nil, errInput
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return true, nil
}

func passwordHash(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 2, 32*1024, 1, 32)
}

func authenticate(tx *sql.Tx, p map[string]any, register bool) (User, error) {
	name, _ := p["name"].(string)
	password, _ := p["password"].(string)
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || strings.IndexFunc(name, unicode.IsControl) >= 0 || utf8.RuneCountInString(name) > 32 || !utf8.ValidString(password) || utf8.RuneCountInString(password) < 8 || utf8.RuneCountInString(password) > 128 {
		return User{}, errors.New("用户名需 1–32 个字符，口令需 8–128 个字符")
	}
	salt := make([]byte, 16)
	if register {
		rand.Read(salt)
		res, err := tx.Exec(`INSERT INTO users(name,salt,password_hash,admin,download)
			SELECT ?,?,?,first_user,first_user FROM (SELECT NOT EXISTS(SELECT 1 FROM users) AS first_user)
			WHERE true ON CONFLICT(name) DO NOTHING`, name, salt, passwordHash(password, salt))
		if err != nil {
			return User{}, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return User{}, errors.New("用户名已存在")
		}
	} else {
		var hash []byte
		err := tx.QueryRow(`SELECT salt,password_hash FROM users WHERE name=? AND disabled=0`, name).Scan(&salt, &hash)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return User{}, err
		}
		if subtle.ConstantTimeCompare(passwordHash(password, salt), hash) != 1 {
			return User{}, errors.New("用户名或口令错误")
		}
	}
	return scanUser(tx.QueryRow(userFields+` WHERE name=? AND disabled=0`, name))
}

func listUsers(tx *sql.Tx) (any, error) {
	rows, err := tx.Query(userFields + ` ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return map[string]any{"items": users}, rows.Err()
}

func updateUser(tx *sql.Tx, p map[string]any) (int64, error) {
	id, ok := integer(p["id"])
	admin, a := p["admin"].(bool)
	download, d := p["download"].(bool)
	disabled, b := p["disabled"].(bool)
	sources, c := stringList(p["sources"])
	if !ok || id <= 0 || !a || !b || !c || !d {
		return 0, errInput
	}
	for _, source := range sources {
		if source != "*" && !validSource.MatchString(source) {
			return 0, errInput
		}
	}
	encoded, _ := json.Marshal(sources)
	res, err := tx.Exec(`UPDATE users SET admin=?,download=?,disabled=?,sources=? WHERE id=?`, admin, download, disabled, string(encoded), id)
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, errInput
	}
	var exists bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM users WHERE admin=1 AND disabled=0)`).Scan(&exists); err != nil {
		return 0, err
	}
	if !exists {
		return 0, errors.New("至少保留一位可用管理员")
	}
	return id, nil
}
