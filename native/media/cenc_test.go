package media

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"testing"
)

func TestXorCENC(t *testing.T) {
	key := []byte("0123456789abcdef")
	iv := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	plain := make([]byte, 100)
	for i := range plain {
		plain[i] = byte(i * 7)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	for _, pos := range []int64{0, 1, 15, 16, 17, 33} {
		data := append([]byte(nil), plain...)
		xorCENC(block, iv, pos, data)
		counter := iv
		addCounter(&counter, uint64(pos/16))
		stream := cipher.NewCTR(block, counter[:])
		skip := make([]byte, pos%16)
		stream.XORKeyStream(skip, skip)
		want := make([]byte, len(plain))
		stream.XORKeyStream(want, plain)
		if !bytes.Equal(data, want) {
			t.Fatalf("position %d ciphertext mismatch", pos)
		}
	}
}

func TestDecryptCENCSampleLayout(t *testing.T) {
	key := []byte("0123456789abcdef")
	data := make([]byte, 64)
	for i := range data {
		data[i] = byte(i)
	}
	iv := [16]byte{9, 8, 7, 6, 5, 4, 3, 2, 1}
	sample := cencTrackSample{
		offset: 8, size: 40, iv: iv,
		subsamples: []cencSubsample{{clear: 4, protected: 12}, {clear: 2, protected: 6}},
	}
	original := append([]byte(nil), data...)
	block, _ := aes.NewCipher(key)
	// Encrypt the protected ranges in place using the same CENC rules.
	pos, protectedPos := int64(8), int64(0)
	for _, sub := range sample.subsamples {
		pos += int64(sub.clear)
		xorCENC(block, iv, protectedPos, data[pos:pos+int64(sub.protected)])
		protectedPos += int64(sub.protected)
		pos += int64(sub.protected)
	}
	if err := decryptCENC(data, []cencTrackSample{sample}, key); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, original) {
		t.Fatal("decrypted data differs from original")
	}
	if binary.BigEndian.Uint32(original[:4]) == 0 {
		t.Fatal("unexpected sample header")
	}
}

func TestParseCENCRangeAndContentRangeTotal(t *testing.T) {
	cases := []struct {
		header     string
		total      int64
		start, end int64
		ok         bool
	}{
		{"bytes=0-", 100, 0, 99, true},
		{"bytes=10-19", 100, 10, 19, true},
		{"bytes=0-999", 100, 0, 99, true},
		{"bytes=-10", 100, 90, 99, true},
		{"bytes=100-", 100, 0, 0, false},
		{"bytes=5-2", 100, 0, 0, false},
		{"bytes=0-1,4-5", 100, 0, 0, false},
		{"items=0-1", 100, 0, 0, false},
	}
	for _, tc := range cases {
		start, end, ok := parseCENCRange(tc.header, tc.total)
		if start != tc.start || end != tc.end || ok != tc.ok {
			t.Fatalf("parseCENCRange(%q, %d) = (%d,%d,%v), want (%d,%d,%v)", tc.header, tc.total, start, end, ok, tc.start, tc.end, tc.ok)
		}
	}
	for header, want := range map[string]int64{
		"bytes 0-15/987654": 987654,
		"bytes 0-15/*":      0,
		"invalid":           0,
	} {
		if got := contentRangeTotal(header); got != want {
			t.Fatalf("contentRangeTotal(%q) = %d, want %d", header, got, want)
		}
	}
}
