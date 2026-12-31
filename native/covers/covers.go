// Package covers fetches, caches and transcodes artwork through the source's
// configured proxy route. HEIC and oversized images are normalized to JPEG.
package covers

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gen2brain/h265/heic"
	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"playlet/netx"
)

const (
	MaxBytes     = 20 << 20
	memoryBytes  = 4 << 20
	memoryItems  = 64
	side         = 720
	jpegQuality  = 82
	cacheFolder  = "covers-jpeg"
	fetchTimeout = 20 * time.Second
)

var ErrUnavailable = errors.New("封面加载失败")

type call struct {
	done chan struct{}
	data []byte
	err  error
}

type Service struct {
	dir        string
	net        *netx.Manager
	mu         sync.Mutex
	memory     map[string][]byte
	order      []string
	memorySize int
	inflight   map[string]*call
	fetchSlots chan struct{}
}

func New(dir string, network *netx.Manager) *Service {
	return &Service{dir: dir, net: network, memory: map[string][]byte{}, inflight: map[string]*call{}, fetchSlots: make(chan struct{}, 8)}
}

func Key(source, id, address string) string {
	sum := sha256.Sum256([]byte(source + "|" + id + "|" + address))
	return hex.EncodeToString(sum[:])
}

// Get returns JPEG/PNG/etc artwork bytes for the requested remote URL. The
// network request uses the proxy route of source.
func (s *Service) Get(ctx context.Context, source, address string, force bool) ([]byte, error) {
	return s.GetWithClient(ctx, source, address, force, nil)
}

func (s *Service) GetWithClient(ctx context.Context, source, address string, force bool, clientFor func(*url.URL) (*http.Client, error)) ([]byte, error) {
	address = strings.TrimSpace(address)
	u, err := url.Parse(address)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("封面地址无效")
	}
	key := Key(source, "", address)
	s.mu.Lock()
	if data, ok := s.memory[key]; !force && ok {
		s.mu.Unlock()
		return data, nil
	}
	if c, ok := s.inflight[key]; ok {
		s.mu.Unlock()
		select {
		case <-c.done:
			return c.data, c.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	c := &call{done: make(chan struct{})}
	s.inflight[key] = c
	s.mu.Unlock()

	var fromDisk bool
	if !force {
		c.data, fromDisk = s.readDisk(key)
	}
	if !fromDisk {
		c.data, c.err = s.fetchAndTranscode(ctx, source, address, clientFor)
	}
	s.mu.Lock()
	if s.inflight[key] == c {
		if c.err == nil {
			if !fromDisk {
				s.writeDisk(key, c.data)
			}
			s.rememberLocked(key, c.data)
		}
		delete(s.inflight, key)
	}
	close(c.done)
	s.mu.Unlock()
	return c.data, c.err
}

func (s *Service) fetchAndTranscode(ctx context.Context, source, address string, clientFor func(*url.URL) (*http.Client, error)) ([]byte, error) {
	reqCtx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	select {
	case s.fetchSlots <- struct{}{}:
		defer func() { <-s.fetchSlots }()
	case <-reqCtx.Done():
		return nil, errors.New("封面加载超时")
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("封面地址无效")
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 13) AppleWebKit/537.36 Chrome/124.0 Mobile Safari/537.36")
	req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/heic,image/*,*/*;q=0.8")
	client := http.DefaultClient
	if clientFor != nil {
		client, err = clientFor(req.URL)
		if err != nil {
			return nil, err
		}
	} else if s.net != nil {
		client = s.net.Client(source)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("封面加载失败")
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusGone:
		return nil, ErrUnavailable
	default:
		return nil, errors.New("封面加载失败")
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxBytes+1))
	if err != nil || len(raw) == 0 {
		return nil, errors.New("封面加载失败")
	}
	if len(raw) > MaxBytes {
		return nil, errors.New("封面过大")
	}
	heicFlag := strings.Contains(strings.ToLower(address), ".heic") || strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "heic")
	return Transcode(raw, heicFlag)
}

// IsHEIC checks the ISO-BMFF ftyp brand for HEIC/HEIF images.
func IsHEIC(data []byte) bool {
	if len(data) < 12 || string(data[4:8]) != "ftyp" {
		return false
	}
	brand := string(data[8:12])
	return brand == "heic" || brand == "heix" || brand == "hevc" || brand == "hevx" || brand == "mif1" || brand == "msf1"
}

// ContentType describes the artwork returned to clients, independent of its URL.
func ContentType(data []byte) string {
	if len(data) >= 16 && string(data[4:8]) == "ftyp" {
		brand := string(data[8:12])
		if brand == "avif" || brand == "avis" {
			return "image/avif"
		}
	}
	return http.DetectContentType(data)
}

func supportedImage(data []byte) bool {
	if ContentType(data) == "image/avif" {
		return true
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	return err == nil && cfg.Width > 0 && cfg.Height > 0
}

// encryptedImageKey and encryptedImageIV come from the public artwork
// decryption protocol published by the upstream website's crypto worker.
var (
	encryptedImageKey = []byte("f5d965df75336270")
	encryptedImageIV  = []byte("97b60394abc2fbe1")
)

func decryptImage(data []byte) ([]byte, bool) {
	if len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return nil, false
	}
	block, err := aes.NewCipher(encryptedImageKey)
	if err != nil {
		return nil, false
	}
	plain := make([]byte, len(data))
	cipher.NewCBCDecrypter(block, encryptedImageIV).CryptBlocks(plain, data)
	if !supportedImage(plain) {
		return nil, false
	}
	return plain, true
}

func Transcode(data []byte, heicFlag bool) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("封面为空")
	}
	if !heicFlag && !IsHEIC(data) {
		if !supportedImage(data) {
			if plain, ok := decryptImage(data); ok {
				return plain, nil
			}
			return nil, errors.New("封面不可用：站源未返回可识别的图片")
		}
		return data, nil
	}
	img, err := heic.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("封面解码失败")
	}
	return EncodeJPEG(img)
}

func EncodeJPEG(img image.Image) ([]byte, error) {
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return nil, errors.New("封面尺寸无效")
	}
	if width > side || height > side {
		nextW, nextH := side, (height*side+width/2)/width
		if height > width {
			nextH, nextW = side, (width*side+height/2)/height
		}
		if nextW < 1 {
			nextW = 1
		}
		if nextH < 1 {
			nextH = 1
		}
		dst := image.NewRGBA(image.Rect(0, 0, nextW, nextH))
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, bounds, draw.Over, nil)
		img = dst
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return nil, errors.New("封面编码失败")
	}
	return buf.Bytes(), nil
}

func (s *Service) rememberLocked(key string, data []byte) {
	if len(data) == 0 || len(data) > memoryBytes {
		return
	}
	if _, exists := s.memory[key]; !exists {
		s.order = append(s.order, key)
	}
	s.memorySize -= len(s.memory[key])
	s.memory[key] = data
	s.memorySize += len(data)
	for len(s.order) > memoryItems || s.memorySize > memoryBytes {
		s.memorySize -= len(s.memory[s.order[0]])
		delete(s.memory, s.order[0])
		s.order = s.order[1:]
	}
}

func cacheDir(dir string) string { return filepath.Join(dir, "cache", cacheFolder) }

func (s *Service) readDisk(key string) ([]byte, bool) {
	if s.dir == "" {
		return nil, false
	}
	path := filepath.Join(cacheDir(s.dir), key+".jpg")
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > MaxBytes {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil || !supportedImage(data) {
		return nil, false
	}
	return data, true
}

func (s *Service) writeDisk(key string, data []byte) {
	if s.dir == "" || len(data) == 0 || len(data) > MaxBytes {
		return
	}
	folder := cacheDir(s.dir)
	if os.MkdirAll(folder, 0o700) != nil {
		return
	}
	tmp, err := os.CreateTemp(folder, ".cover-*.tmp")
	if err != nil {
		return
	}
	name := tmp.Name()
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Rename(name, filepath.Join(folder, key+".jpg")) != nil {
		_ = os.Remove(name)
	}
}

func (s *Service) Clear() {
	s.mu.Lock()
	s.memory = map[string][]byte{}
	s.order = nil
	s.memorySize = 0
	s.inflight = map[string]*call{}
	defer s.mu.Unlock()
	if s.dir != "" {
		_ = os.RemoveAll(cacheDir(s.dir))
	}
}

// DiskBytes returns the total cache size for the storage screen.
func (s *Service) DiskBytes() int64 {
	if s.dir == "" {
		return 0
	}
	var total int64
	entries, _ := os.ReadDir(cacheDir(s.dir))
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
	}
	return total
}
