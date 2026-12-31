package covers

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestCoverCacheRejectsUnknownPayload(t *testing.T) {
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		if requests.Add(1) == 1 {
			_, _ = w.Write([]byte("not a supported image"))
			return
		}
		_, _ = w.Write(picture.Bytes())
	}))
	defer server.Close()

	dir := t.TempDir()
	address := server.URL + "/cover.jpg"
	source := "image-fixture"
	cache := New(dir, nil)
	cache.writeDisk(Key(source, "", address), []byte("undecodable legacy cache entry"))
	if data, err := cache.Get(context.Background(), source, address, false); err == nil || len(data) != 0 {
		t.Fatalf("unknown cover was returned: bytes=%d err=%v", len(data), err)
	}
	if _, ok := cache.readDisk(Key(source, "", address)); ok {
		t.Fatal("invalid cover was available from disk cache")
	}
	for _, service := range []*Service{cache, New(dir, nil)} {
		data, err := service.Get(context.Background(), source, address, false)
		if err != nil || !bytes.Equal(data, picture.Bytes()) || ContentType(data) != "image/png" {
			t.Fatalf("valid cover did not retain its actual format: bytes=%d type=%s err=%v", len(data), ContentType(data), err)
		}
	}
	if requests.Load() != 2 {
		t.Fatalf("expected two network requests before the disk cache, got %d", requests.Load())
	}
}

func encryptedArtwork(t *testing.T, plain []byte) []byte {
	t.Helper()
	if pad := (aes.BlockSize - len(plain)%aes.BlockSize) % aes.BlockSize; pad > 0 {
		plain = append(append([]byte{}, plain...), make([]byte, pad)...)
	}
	block, err := aes.NewCipher(encryptedImageKey)
	if err != nil {
		t.Fatal(err)
	}
	sealed := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, encryptedImageIV).CryptBlocks(sealed, plain)
	return sealed
}

func TestEncryptedArtworkIsDecryptedAndCached(t *testing.T) {
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	plain := append([]byte{}, picture.Bytes()...)
	if pad := (aes.BlockSize - len(plain)%aes.BlockSize) % aes.BlockSize; pad > 0 {
		plain = append(plain, make([]byte, pad)...)
	}
	sealed := encryptedArtwork(t, plain)
	decoded, err := Transcode(sealed, false)
	if err != nil || !bytes.Equal(decoded, plain) || ContentType(decoded) != "image/png" {
		t.Fatalf("encrypted artwork did not decode: bytes=%d type=%s err=%v", len(decoded), ContentType(decoded), err)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "binary/octet-stream")
		requests.Add(1)
		_, _ = w.Write(sealed)
	}))
	defer server.Close()
	dir := t.TempDir()
	address := server.URL + "/cover.jpg"
	service := New(dir, nil)
	data, err := service.Get(context.Background(), "huangguoai", address, false)
	if err != nil || !bytes.Equal(data, plain) || ContentType(data) != "image/png" {
		t.Fatalf("encrypted cover fetch failed: bytes=%d type=%s err=%v", len(data), ContentType(data), err)
	}
	cached, err := New(dir, nil).Get(context.Background(), "huangguoai", address, false)
	if err != nil || !bytes.Equal(cached, plain) {
		t.Fatalf("decrypted cover was not cached: bytes=%d err=%v", len(cached), err)
	}
	if requests.Load() != 1 {
		t.Fatalf("expected one network request for decrypted disk cache, got %d", requests.Load())
	}
	for _, payload := range [][]byte{encryptedArtwork(t, bytes.Repeat([]byte("not-an-image"), 4)), make([]byte, 17), {}} {
		if data, err := Transcode(payload, false); err == nil || len(data) != 0 {
			t.Fatalf("invalid encrypted artwork was accepted: bytes=%d err=%v", len(data), err)
		}
	}
}
