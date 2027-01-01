package lansync

import (
	"context"
	"crypto/subtle"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"time"

	"playlet/store"
)

const (
	maxRecords       = 10000
	maxRecordBytes   = 64 << 10
	maxSnapshotBytes = 8 << 20
	transferTimeout  = 30 * time.Second
)

func expect(r io.Reader, want []byte) error {
	got := make([]byte, len(want))
	if _, err := io.ReadFull(r, got); err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(got, want) != 1 {
		return errPair
	}
	return nil
}

func authenticate(c io.ReadWriter, secret []byte, host bool) error {
	if host {
		if err := expect(c, secret); err != nil {
			return err
		}
		_, err := c.Write([]byte{'A'})
		return err
	}
	if _, err := c.Write(secret); err != nil {
		return err
	}
	return expect(c, []byte{'A'})
}

// Read while waiting for the local user so a peer abandoning the dialog can
// interrupt the wait. Neither side may send its snapshot until both approve.
func (p *pairing) confirm(c io.ReadWriter) error {
	// A second acknowledgment keeps the reader live even when the peer
	// confirms first, so cancelling either dialog interrupts the other.
	peer := make(chan error, 2)
	go func() {
		err := expect(c, []byte{'C'})
		peer <- err
		if err == nil {
			peer <- expect(c, []byte{'R'})
		}
	}()
	local, remote := p.confirmed, false
	for local != nil || !remote {
		select {
		case <-p.ctx.Done():
			return p.ctx.Err()
		case err := <-peer:
			if err != nil || remote {
				return errPair
			}
			remote = true
		case <-local:
			if _, err := c.Write([]byte{'C'}); err != nil {
				return err
			}
			local = nil
		}
	}
	if _, err := c.Write([]byte{'R'}); err != nil {
		return err
	}
	return <-peer
}

func (m *Manager) exchange(session string, p *pairing, host *hostConfig, invite invitation) error {
	raw, err := invite.connect(p.ctx, host, m.loopback)
	if err != nil {
		return err
	}
	m.mu.Lock()
	if p.ctx.Err() != nil {
		m.mu.Unlock()
		raw.Close()
		return p.ctx.Err()
	}
	p.conn, p.code = raw, ""
	m.mu.Unlock()
	stop := context.AfterFunc(p.ctx, func() { raw.Close() })
	defer stop()
	c := invite.secure(raw, host)
	if err := c.SetDeadline(time.Now().Add(handshakeTimeout)); err != nil {
		return err
	}
	if err := c.HandshakeContext(p.ctx); err != nil {
		return err
	}
	if err := authenticate(c, invite.Secret[:], host != nil); err != nil {
		return err
	}
	state := c.ConnectionState()
	key, err := state.ExportKeyingMaterial("EXPORTER-Playlet-LAN-sync-v1", nil, 4)
	if err != nil {
		return err
	}
	if err := c.SetDeadline(invite.deadline()); err != nil {
		return err
	}
	m.mu.Lock()
	p.state, p.check = "confirm", fmt.Sprintf("%06d", binary.BigEndian.Uint32(key)%1000000)
	m.mu.Unlock()
	if err := p.confirm(c); err != nil {
		return err
	}
	if err := c.SetDeadline(time.Now().Add(transferTimeout)); err != nil {
		return err
	}
	m.mu.Lock()
	p.state, p.check = "transferring", ""
	m.mu.Unlock()
	if err := p.ctx.Err(); err != nil {
		return err
	}
	records, err := m.db.Snapshot(session)
	if err != nil {
		return err
	}
	out, err := encodeRecords(slices.DeleteFunc(records, devicePreference))
	if err != nil {
		return err
	}
	// The joiner sends first. The host's response acknowledges its commit,
	// and the final byte acknowledges the joiner's commit. Re-pair after any
	// interruption: Store.Merge resolves versions and tombstones idempotently.
	if host == nil {
		if _, err := c.Write(out); err != nil {
			return err
		}
	}
	in, err := readRecords(c)
	if err != nil {
		return err
	}
	if err := p.ctx.Err(); err != nil {
		return err
	}
	if err := m.db.Merge(session, slices.DeleteFunc(in, devicePreference)); err != nil {
		return err
	}
	if host != nil {
		if _, err := c.Write(out); err != nil {
			return err
		}
		return expect(c, []byte{'D'})
	}
	_, err = c.Write([]byte{'D'})
	return err
}

func devicePreference(record store.Record) bool {
	if record.Kind != "preference" {
		return false
	}
	switch record.Key {
	case store.DefaultVolumePreference, store.RestrictedVolumePreference, store.VisualPrivacyPreference:
		return true
	default:
		return false
	}
}

// Bound the count, individual JSON records and overall frame before allocating
// from any peer-supplied length. Only store.Record crosses the connection.
func encodeRecords(records []store.Record) ([]byte, error) {
	if len(records) > maxRecords {
		return nil, errPair
	}
	out := binary.BigEndian.AppendUint32(nil, uint32(len(records)))
	for _, record := range records {
		b, err := json.Marshal(record)
		if err != nil || len(b) > maxRecordBytes || len(out)+4+len(b) > maxSnapshotBytes {
			return nil, errPair
		}
		out = binary.BigEndian.AppendUint32(out, uint32(len(b)))
		out = append(out, b...)
	}
	return out, nil
}

func readRecords(r io.Reader) ([]store.Record, error) {
	var count uint32
	if err := binary.Read(r, binary.BigEndian, &count); err != nil || count > maxRecords {
		return nil, errPair
	}
	records := make([]store.Record, count)
	left := uint32(maxSnapshotBytes - 4)
	for n := range records {
		var size uint32
		if err := binary.Read(r, binary.BigEndian, &size); err != nil || size == 0 || size > maxRecordBytes || size+4 > left {
			return nil, errPair
		}
		left -= size + 4
		b := make([]byte, size)
		if _, err := io.ReadFull(r, b); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &records[n]); err != nil {
			return nil, errPair
		}
	}
	return records, nil
}
