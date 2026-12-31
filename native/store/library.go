package store

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

// Record contains only portable library data. Session ownership is always local.
type Record struct {
	Kind    string         `json:"kind"`
	Key     string         `json:"key"`
	Value   map[string]any `json:"value,omitempty"`
	Updated int64          `json:"updated"`
	Deleted bool           `json:"deleted,omitempty"`
}

func (s *Store) Snapshot(session string) ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	u, err := s.activeUser(tx, session)
	if err != nil {
		return nil, err
	}
	return s.readRecords(tx, u, true)
}

func (s *Store) Merge(session string, records []Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	u, err := s.activeUser(tx, session)
	if err != nil {
		return err
	}
	for _, r := range records {
		if r.Updated <= 0 || r.Updated > maxSafeInteger {
			return errInput
		}
		if !s.recordAllowed(u, r) {
			if _, err := cleanValue(r); err != nil {
				return err
			}
			continue
		}
		if err := writeRecord(tx, u.ID, r); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SetSourcePolicy also applies to background LAN snapshots and peer imports.
func (s *Store) SetSourcePolicy(allowed func(User, string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.allowed = allowed
}

func (s *Store) recordAllowed(u User, r Record) bool {
	id, _, _ := strings.Cut(r.Key, ":")
	if r.Kind == "preference" {
		if r.Key != "source" || r.Deleted {
			return true
		}
		id, _ = r.Value["value"].(string)
	}
	return u.Can(id) && (s.allowed == nil || s.allowed(u, id))
}

func (s *Store) readRecords(tx *sql.Tx, u User, includeDeleted bool) ([]Record, error) {
	rows, err := tx.Query(`SELECT kind,key,value,updated,deleted FROM library
		WHERE user_id=? AND (deleted=0 OR ?) ORDER BY updated DESC,kind,key`, u.ID, includeDeleted)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := []Record{}
	for rows.Next() {
		var r Record
		var raw []byte
		if err := rows.Scan(&r.Kind, &r.Key, &raw, &r.Updated, &r.Deleted); err != nil {
			return nil, err
		}
		if !r.Deleted {
			if err := json.Unmarshal(raw, &r.Value); err != nil {
				return nil, err
			}
		}
		if s.recordAllowed(u, r) {
			records = append(records, r)
		}
	}
	return records, rows.Err()
}

func (s *Store) save(tx *sql.Tx, u User, p map[string]any, deleted bool) error {
	var r Record
	r.Kind, _ = p["kind"].(string)
	r.Key, _ = p["key"].(string)
	r.Value, _ = p["value"].(map[string]any)
	r.Deleted = deleted
	if !s.recordAllowed(u, r) {
		return errInput
	}
	// Keep local changes ordered even within one millisecond or after clock skew.
	var latest int64
	if err := tx.QueryRow(`SELECT COALESCE(MAX(updated),0) FROM library WHERE user_id=?`, u.ID).Scan(&latest); err != nil {
		return err
	}
	r.Updated = max(time.Now().UnixMilli(), latest+1)
	if r.Kind == "preference" && r.Key == DefaultVolumePreference {
		// Keep the old shared value when this account first changes its regular volume.
		if _, err := tx.Exec(`INSERT OR IGNORE INTO library(user_id,kind,key,value,updated,deleted)
			VALUES(?, 'preference', ?, COALESCE((SELECT value FROM library
				WHERE user_id=? AND kind='preference' AND key=? AND deleted=0), '{"value":100}'), ?, 0)`,
			u.ID, RestrictedVolumePreference, u.ID, DefaultVolumePreference, r.Updated); err != nil {
			return err
		}
	}
	return writeRecord(tx, u.ID, r)
}

func writeRecord(tx *sql.Tx, userID int64, r Record) error {
	value, err := cleanValue(r)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	// On equal timestamps deletion wins, then canonical JSON breaks ties so both
	// peers converge independently of delivery order and repeated transfers.
	_, err = tx.Exec(`INSERT INTO library(user_id,kind,key,value,updated,deleted) VALUES(?,?,?,?,?,?)
		ON CONFLICT(user_id,kind,key) DO UPDATE SET
		value=excluded.value, updated=excluded.updated, deleted=excluded.deleted
		WHERE (excluded.updated,excluded.deleted,excluded.value) > (library.updated,library.deleted,library.value)`,
		userID, r.Kind, r.Key, string(encoded), r.Updated, r.Deleted)
	return err
}
