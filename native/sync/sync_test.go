package lansync

import (
	"bytes"
	"encoding/binary"
	"net"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"playlet/store"
)

type device struct {
	*Manager
	session string
}

func register(t *testing.T, db *store.Store, name string) string {
	t.Helper()
	v, err := db.Handle("register", map[string]any{"name": name, "password": "private-password"})
	if err != nil {
		t.Fatal(err)
	}
	return v.(map[string]any)["session"].(string)
}

func newDevice(t *testing.T) device {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	d := device{New(db), register(t, db, "owner")}
	d.loopback = true
	t.Cleanup(func() { d.Cancel(d.session) })
	return d
}

func (d device) call(t *testing.T, action, code string) map[string]any {
	t.Helper()
	v, err := d.Handle(action, d.session, code)
	if err != nil {
		t.Fatalf("%s: %v", action, err)
	}
	return v.(map[string]any)
}

func (d device) wait(t *testing.T, want string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		s := d.call(t, "syncStatus", "")
		if s["state"] == want {
			if want == "done" || want == "failed" {
				if s["check"] != nil || s["code"] != nil || s["expires"] != nil {
					t.Fatal("pairing material retained")
				}
				if want == "failed" && s["error"] == nil {
					t.Fatal("missing error")
				}
			}
			return s
		}
		if time.Now().After(deadline) || s["state"] == "failed" {
			t.Fatalf("want %s, got %s (%v)", want, s["state"], s["error"])
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (d device) snapshot(t *testing.T) []store.Record {
	t.Helper()
	r, err := d.db.Snapshot(d.session)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (d device) start(t *testing.T) invitation {
	t.Helper()
	s := d.call(t, "syncStart", "")
	if s["state"] != "waiting" {
		t.Fatalf("start: %s", s["state"])
	}
	i, err := parseCode(s["code"].(string), true)
	if err != nil || s["expires"] != i.Expires {
		t.Fatal("invalid invitation")
	}
	return i
}

func assertClosed(t *testing.T, i invitation) {
	t.Helper()
	addr := net.TCPAddr{IP: net.IP(i.IP[:]), Port: int(i.Port)}
	c, err := net.DialTimeout("tcp4", addr.String(), time.Second)
	if err == nil {
		c.Close()
		t.Fatal("listener still open")
	}
}

func pair(t *testing.T, a, b device) invitation {
	t.Helper()
	i := a.start(t)
	if s := b.call(t, "syncJoin", " "+i.encode()+"\n"); s["state"] != "connecting" || s["code"] != nil {
		t.Fatal("join status")
	}
	x, y := a.wait(t, "confirm"), b.wait(t, "confirm")
	if len(x["check"].(string)) != 6 || x["check"] != y["check"] || x["code"] != nil || y["code"] != nil {
		t.Fatal("invalid verification status")
	}
	assertClosed(t, i)
	return i
}

func TestExchangeKeepsDevicePreferencesLocal(t *testing.T) {
	a, b := newDevice(t), newDevice(t)
	for _, setting := range []struct {
		device     device
		volume     int
		restricted int
		privacy    bool
	}{{a, 0, 65, false}, {b, 100, 0, true}} {
		if err := setting.device.db.Merge(setting.device.session, []store.Record{
			{Kind: "preference", Key: store.DefaultVolumePreference, Value: map[string]any{"value": setting.volume}, Updated: int64(setting.volume + 1)},
			{Kind: "preference", Key: store.RestrictedVolumePreference, Value: map[string]any{"value": setting.restricted}, Updated: int64(setting.restricted + 1)},
			{Kind: "preference", Key: store.VisualPrivacyPreference, Value: map[string]any{"value": setting.privacy}, Updated: 300},
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.db.Merge(a.session, []store.Record{{
		Kind: "preference", Key: "speed", Value: map[string]any{"value": 1.5}, Updated: 200,
	}}); err != nil {
		t.Fatal(err)
	}
	pair(t, a, b)
	a.call(t, "syncConfirm", "")
	b.call(t, "syncConfirm", "")
	a.wait(t, "done")
	b.wait(t, "done")
	for _, result := range []struct {
		rows       []store.Record
		volume     float64
		restricted float64
		privacy    bool
	}{{a.snapshot(t), 0, 65, false}, {b.snapshot(t), 100, 0, true}} {
		values := map[string]any{}
		for _, row := range result.rows {
			values[row.Key] = row.Value["value"]
		}
		if len(result.rows) != 4 || values["speed"] != 1.5 || values[store.DefaultVolumePreference] != result.volume ||
			values[store.RestrictedVolumePreference] != result.restricted || values[store.VisualPrivacyPreference] != result.privacy {
			t.Fatalf("unexpected records after sync: %v", result.rows)
		}
	}
}

func TestExchangeConfirmationIsolationAndRetry(t *testing.T) {
	a, b := newDevice(t), newDevice(t)
	other := device{a.Manager, register(t, a.db, "other")}
	if err := other.db.Merge(other.session, []store.Record{{Kind: "preference", Key: "speed", Value: map[string]any{"value": 2}, Updated: 10}}); err != nil {
		t.Fatal(err)
	}
	drama := map[string]any{"id": "playlet:light", "source": "playlet", "title": "Light", "cover": "https://images.example.org/a?token=private", "deviceId": "private"}
	if err := a.db.Merge(a.session, []store.Record{
		{Kind: "favorite", Key: "playlet:light", Value: map[string]any{"drama": drama, "account": "private", "file": "private"}, Updated: 1},
		{Kind: "preference", Key: "theme", Value: map[string]any{"value": "light"}, Updated: 2},
		{Kind: "follow", Key: "playlet:light", Deleted: true, Updated: 3},
	}); err != nil {
		t.Fatal(err)
	}
	if err := b.db.Merge(b.session, []store.Record{
		{Kind: "follow", Key: "playlet:light", Value: map[string]any{"drama": drama}, Updated: 2},
		{Kind: "preference", Key: "theme", Value: map[string]any{"value": "dark"}, Updated: 4},
		{Kind: "progress", Key: "playlet:light:one", Value: map[string]any{"drama": drama, "chapterId": "playlet:light:one", "index": 1, "positionMs": 12, "durationMs": 100}, Updated: 5},
	}); err != nil {
		t.Fatal(err)
	}
	beforeA, beforeB := a.snapshot(t), b.snapshot(t)
	wire, err := encodeRecords(beforeA)
	if err != nil || bytes.Contains(wire, []byte("private")) || bytes.Contains(wire, []byte(a.session)) {
		t.Fatal("nonportable snapshot")
	}
	i := pair(t, a, b)
	if other.call(t, "syncConfirm", "")["state"] != "idle" {
		t.Fatal("other session has access")
	}
	other.call(t, "syncCancel", "")
	a.call(t, "syncConfirm", "")
	a.call(t, "syncConfirm", "")
	time.Sleep(40 * time.Millisecond)
	if !reflect.DeepEqual(a.snapshot(t), beforeA) || !reflect.DeepEqual(b.snapshot(t), beforeB) {
		t.Fatal("early exchange")
	}
	b.call(t, "syncConfirm", "")
	a.wait(t, "done")
	b.wait(t, "done")
	want := []store.Record{beforeB[0], beforeB[1], beforeA[0], beforeA[2]}
	if !reflect.DeepEqual(a.snapshot(t), want) || !reflect.DeepEqual(b.snapshot(t), want) || len(other.snapshot(t)) != 1 {
		t.Fatal("sessions did not converge in isolation")
	}
	assertClosed(t, i)
	b.call(t, "syncJoin", i.encode())
	b.wait(t, "failed")
	pair(t, b, a)
	b.call(t, "syncConfirm", "")
	a.call(t, "syncConfirm", "")
	a.wait(t, "done")
	b.wait(t, "done")
	if !reflect.DeepEqual(a.snapshot(t), want) || !reflect.DeepEqual(b.snapshot(t), want) {
		t.Fatal("retry changed records or resurrected a deletion")
	}
}

func TestWrongPairingAndExpiry(t *testing.T) {
	a, b := newDevice(t), newDevice(t)
	for _, change := range []func(*invitation){func(i *invitation) { i.Pin[0] ^= 1 }, func(i *invitation) { i.Secret[0] ^= 1 }} {
		i := a.start(t)
		change(&i)
		b.call(t, "syncJoin", i.encode())
		b.wait(t, "failed")
		a.wait(t, "failed")
		assertClosed(t, i)
	}
	a.ttl = 150 * time.Millisecond
	i := a.start(t)
	a.wait(t, "failed")
	assertClosed(t, i)
	for _, code := range []string{i.encode(), "private-invalid", strings.Repeat("a", 129)} {
		s := b.call(t, "syncJoin", code)
		if s["state"] != "failed" || s["code"] != nil || strings.Contains(s["error"].(string), code) {
			t.Fatal("invalid code handling")
		}
	}
}

func TestCancelAndLogout(t *testing.T) {
	a, b := newDevice(t), newDevice(t)
	if _, err := a.Handle("syncStart", "invalid", ""); err == nil {
		t.Fatal("accepted invalid session")
	}
	i := a.start(t)
	if a.call(t, "syncCancel", "")["state"] != "idle" {
		t.Fatal("cancel")
	}
	assertClosed(t, i)
	pair(t, a, b)
	b.call(t, "syncConfirm", "")
	a.call(t, "syncCancel", "")
	b.wait(t, "failed")
	a.wait(t, "idle")
	pair(t, a, b)
	a.call(t, "syncConfirm", "")
	a.Cancel(a.session)
	b.wait(t, "failed")
	i = a.start(t)
	if _, err := a.db.Handle("logout", map[string]any{"session": a.session}); err != nil {
		t.Fatal(err)
	}
	a.Cancel(a.session)
	assertClosed(t, i)
	if _, err := a.Handle("syncStatus", a.session, ""); err == nil {
		t.Fatal("revoked session")
	}
}

func TestAddressAndFrameLimits(t *testing.T) {
	i := invitation{Version: 1, Port: 1000, Expires: time.Now().Add(time.Minute).UnixMilli()}
	for _, ip := range [][4]byte{{127, 0, 0, 1}, {0, 0, 0, 0}, {8, 8, 8, 8}, {169, 254, 1, 1}, {224, 0, 0, 1}} {
		i.IP = ip
		if _, err := parseCode(i.encode(), false); err == nil {
			t.Fatal("accepted non-LAN address")
		}
	}
	i.IP = [4]byte{192, 168, 0, 2}
	if _, err := parseCode(i.encode(), false); err != nil {
		t.Fatal(err)
	}
	for _, header := range [][]uint32{{maxRecords + 1}, {1, maxRecordBytes + 1}, {1, 0}, {1, 32}} {
		var wire bytes.Buffer
		if err := binary.Write(&wire, binary.BigEndian, header); err != nil {
			t.Fatal(err)
		}
		if _, err := readRecords(&wire); err == nil {
			t.Fatal("accepted invalid frame")
		}
	}
}
