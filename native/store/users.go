package store

import (
	"crypto/rand"
	"crypto/sha256"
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

// ErrSession identifies missing, revoked, or invalid login credentials.
var ErrSession = errors.New("请重新登录")
var errInput = errors.New("参数无效")

type loginSession struct {
	userID         int64
	recoveryDigest []byte
}

func loginToken() string {
	var token [32]byte
	rand.Read(token[:])
	return base64.RawURLEncoding.EncodeToString(token[:])
}

func recoveryDigest(token string) []byte {
	if len(token) != base64.RawURLEncoding.EncodedLen(32) {
		return nil
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil {
		return nil
	}
	digest := sha256.Sum256(decoded)
	return digest[:]
}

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
	login, ok := s.sessions[session]
	if !ok {
		return User{}, ErrSession
	}
	u, err := scanUser(db.QueryRow(userFields+` WHERE id=?`, login.userID))
	if errors.Is(err, sql.ErrNoRows) || u.Disabled {
		return User{}, ErrSession
	}
	u.Adult = u.Admin && s.adult[session]
	return u, err
}

// SetAdultAccess updates a single session, persists the account's choice on this
// device, and reports whether any session still needs adult sources unlocked.
func (s *Store) SetAdultAccess(session string, unlocked bool) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	login, ok := s.sessions[session]
	if unlocked {
		if ok {
			if _, err := s.db.Exec(`INSERT INTO adult_access(user_id) VALUES(?) ON CONFLICT(user_id) DO NOTHING`, login.userID); err != nil {
				return len(s.adult) != 0, err
			}
			s.adult[session] = true
		}
	} else {
		delete(s.adult, session)
		if ok {
			if _, err := s.db.Exec(`DELETE FROM adult_access WHERE user_id=?`, login.userID); err != nil {
				return len(s.adult) != 0, err
			}
		}
	}
	return len(s.adult) != 0, nil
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
	switch action {
	case "register", "login", "restoreSession":
		return s.signIn(tx, action, p)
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
		return s.logout(tx, session, p["remember"] == true)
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
		disabled := p["disabled"] == true
		if disabled {
			if _, err := tx.Exec(`DELETE FROM login_recovery WHERE user_id=?`, id); err != nil {
				return nil, err
			}
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		if disabled {
			for token, login := range s.sessions {
				if login.userID == id {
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

func (s *Store) logout(tx *sql.Tx, session string, reportRecovery bool) (any, error) {
	digest := s.sessions[session].recoveryDigest
	res, err := tx.Exec(`DELETE FROM login_recovery WHERE id=1 AND digest=?`, digest)
	if err != nil {
		return nil, err
	}
	revoked, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM adult_access WHERE user_id=?`, s.sessions[session].userID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	delete(s.sessions, session)
	delete(s.adult, session)
	if reportRecovery {
		return map[string]any{"credentialRevoked": revoked > 0}, nil
	}
	return true, nil
}

func (s *Store) signIn(tx *sql.Tx, action string, p map[string]any) (any, error) {
	var user User
	var digest []byte
	var credential string
	var err error
	if action == "restoreSession" {
		token, _ := p["credential"].(string)
		digest = recoveryDigest(token)
		if digest == nil {
			return nil, ErrSession
		}
		user, err = scanUser(tx.QueryRow(userFields+` WHERE disabled=0 AND id=(
			SELECT user_id FROM login_recovery WHERE id=1 AND digest=?)`, digest))
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrSession
		}
	} else {
		user, err = authenticate(tx, p, action == "register")
	}
	if err != nil {
		return nil, err
	}
	if p["remember"] == true && action != "restoreSession" {
		credential = loginToken()
		digest = recoveryDigest(credential)
		_, err := tx.Exec(`INSERT INTO login_recovery(id,user_id,digest) VALUES(1,?,?)
			ON CONFLICT(id) DO UPDATE SET user_id=excluded.user_id,digest=excluded.digest`, user.ID, digest)
		if err != nil {
			return nil, err
		}
	}
	rememberedAdult := false
	if user.Admin {
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM adult_access WHERE user_id=?)`, user.ID).Scan(&rememberedAdult); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	session := loginToken()
	s.sessions[session] = loginSession{userID: user.ID, recoveryDigest: digest}
	if rememberedAdult {
		s.adult[session] = true
		user.Adult = true
	}
	result := map[string]any{"session": session, "user": user}
	if credential != "" {
		result["credential"] = credential
	}
	return result, nil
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
	if !admin || disabled {
		if _, err := tx.Exec(`DELETE FROM adult_access WHERE user_id=?`, id); err != nil {
			return 0, err
		}
	}
	return id, nil
}
