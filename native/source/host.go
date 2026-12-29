package source

import (
	"bytes"
	"context"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	_ "crypto/md5" // Registers the legacy checksum used by source API compatibility.
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/dop251/goja"
)

const maxHeaders = 32

func (rt *Runtime) httpRequest(call goja.FunctionCall) goja.Value {
	raw, ok := call.Argument(0).Export().(map[string]any)
	if !ok {
		return rt.vm.ToValue(map[string]any{"code": "invalid_request", "error": "http.request 参数无效"})
	}
	method := strings.ToUpper(strings.TrimSpace(stringValue(raw["method"])))
	if method == "" {
		method = http.MethodGet
	}
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead, http.MethodOptions:
	default:
		return rt.vm.ToValue(map[string]any{"code": "invalid_request", "error": "不支持的 HTTP 方法"})
	}
	rawURL := strings.TrimSpace(stringValue(raw["url"]))
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return rt.vm.ToValue(map[string]any{"code": "invalid_request", "error": "无效的请求地址"})
	}
	if u.User != nil {
		return rt.vm.ToValue(map[string]any{"code": "invalid_request", "error": "请求地址不能包含认证信息"})
	}
	if !rt.hostAllowed(u.Hostname()) {
		return rt.vm.ToValue(map[string]any{"code": "forbidden_host", "error": "请求主机不在站源白名单内"})
	}
	body := stringValue(raw["body"])
	if len(body) > maxRequestBody {
		return rt.vm.ToValue(map[string]any{"code": "invalid_request", "error": "请求体过大"})
	}
	timeout := defaultHTTPTimeout
	if sec := intValue(raw["timeoutMs"]); sec > 0 {
		timeout = time.Duration(sec) * time.Millisecond
		if timeout > defaultCallTimeout {
			timeout = defaultCallTimeout
		}
	}
	parent := rt.callCtx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return rt.vm.ToValue(map[string]any{"code": "invalid_request", "error": "无法创建请求"})
	}
	req.Header.Set("User-Agent", "Playlet/1.0")
	if headers, ok := raw["headers"].(map[string]any); ok {
		count := 0
		for k, v := range headers {
			count++
			if count > maxHeaders || strings.TrimSpace(k) == "" {
				return rt.vm.ToValue(map[string]any{"code": "invalid_request", "error": "请求头无效"})
			}
			lower := strings.ToLower(k)
			if lower == "host" || lower == "content-length" || lower == "connection" {
				continue
			}
			req.Header.Set(k, stringValue(v))
		}
	}
	// A WebView verification session is attached only to hosts declared in the
	// module manifest (not dynamically discovered hosts) and overrides any
	// module-supplied Cookie/User-Agent so Cloudflare sees a matching pair.
	if HostAllowed(u.Hostname(), rt.manifest.Hosts) && rt.sessionFunc != nil {
		if session := rt.sessionFunc(); session.Valid(time.Now()) {
			req.Header.Set("Cookie", session.Cookie)
			if session.UserAgent != "" {
				req.Header.Set("User-Agent", session.UserAgent)
			}
		}
	}
	client := rt.client
	if !followRedirects(raw["redirect"]) {
		client = &http.Client{
			Transport:     rt.client.Transport,
			Jar:           rt.client.Jar,
			Timeout:       rt.client.Timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return rt.vm.ToValue(map[string]any{"code": "network_error", "error": cleanHTTPError(err)})
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return rt.vm.ToValue(map[string]any{"code": "network_error", "error": "读取响应失败"})
	}
	if len(data) > maxResponseBytes {
		return rt.vm.ToValue(map[string]any{"code": "response_too_large", "error": "响应内容过大"})
	}
	responseHeaders := map[string]any{}
	for k, vals := range resp.Header {
		if strings.EqualFold(k, "set-cookie") {
			// Preserve separate cookies from this module's allowlisted request.
			// Expires attributes can contain commas.
			responseHeaders["set-cookie"] = vals
			continue
		}
		responseHeaders[strings.ToLower(k)] = strings.Join(vals, ", ")
	}
	var responseBody string
	if strings.EqualFold(stringValue(raw["responseType"]), "base64") {
		responseBody = base64.StdEncoding.EncodeToString(data)
	} else {
		responseBody = string(data)
	}
	return rt.vm.ToValue(map[string]any{
		"status": resp.StatusCode, "headers": responseHeaders, "body": responseBody,
		"url": resp.Request.URL.String(),
	})
}

func followRedirects(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		s := strings.ToLower(strings.TrimSpace(x))
		return !(s == "manual" || s == "none" || s == "false" || s == "0")
	}
	return true
}

func cleanHTTPError(err error) string {
	msg := err.Error()
	switch {
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "context deadline exceeded"):
		return "请求超时"
	case strings.Contains(msg, "connection refused"):
		return "连接被拒绝"
	case strings.Contains(msg, "no such host"):
		return "域名解析失败"
	case strings.Contains(msg, "certificate") || strings.Contains(msg, "tls:"):
		return "TLS 握手失败"
	case strings.Contains(msg, "Host not allowed") || strings.Contains(msg, "not allowed"):
		return "请求主机不在白名单内"
	}
	if strings.Contains(msg, "@") {
		return "网络请求失败"
	}
	return "网络请求失败"
}

func stringValue(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	case nil:
		return ""
	default:
		return fmt.Sprint(x)
	}
}

func intValue(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case json.Number:
		n, _ := x.Int64()
		return int(n)
	}
	return 0
}

func bytesValue(call goja.FunctionCall, idx int) []byte {
	arg := call.Argument(idx)
	if goja.IsUndefined(arg) || goja.IsNull(arg) {
		return nil
	}
	if exported, ok := arg.Export().([]byte); ok {
		return exported
	}
	if arr, ok := arg.Export().([]any); ok {
		out := make([]byte, 0, len(arr))
		for _, item := range arr {
			out = append(out, byte(intValue(item)))
		}
		return out
	}
	return []byte(arg.String())
}

func legacyChecksum(vm *goja.Runtime, algorithm crypto.Hash) func(goja.FunctionCall) goja.Value {
	return func(call goja.FunctionCall) goja.Value {
		h := algorithm.New()
		_, _ = io.WriteString(h, call.Argument(0).String())
		return vm.ToValue(hex.EncodeToString(h.Sum(nil)))
	}
}

func cryptoAPI(vm *goja.Runtime) map[string]any {
	return map[string]any{
		// Legacy API checksums only. Catalog integrity uses SHA-256 and Ed25519.
		"md5":  legacyChecksum(vm, crypto.MD5),
		"sha1": legacyChecksum(vm, crypto.SHA1),
		"sha256": func(call goja.FunctionCall) goja.Value {
			sum := sha256.Sum256([]byte(call.Argument(0).String()))
			return vm.ToValue(hex.EncodeToString(sum[:]))
		},
		"md5Hex":    hashHexFunc(vm, crypto.MD5.New),
		"sha256Hex": hashHexFunc(vm, func() hash.Hash { return sha256.New() }),
		"sha512Hex": hashHexFunc(vm, func() hash.Hash { return sha512.New() }),
		"sm3Hex":    hashHexFunc(vm, func() hash.Hash { return &sm3Digest{} }),
		"hexToUtf8": func(call goja.FunctionCall) goja.Value {
			data, ok := decodeHexArg(call.Argument(0).String())
			if !ok {
				return vm.ToValue("")
			}
			return vm.ToValue(string(data))
		},
		"utf8ToHex": func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(hex.EncodeToString([]byte(call.Argument(0).String())))
		},
		"base64ToHex": func(call goja.FunctionCall) goja.Value {
			data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(call.Argument(0).String()))
			if err != nil {
				return vm.ToValue("")
			}
			return vm.ToValue(hex.EncodeToString(data))
		},
		"hexToBase64": func(call goja.FunctionCall) goja.Value {
			data, ok := decodeHexArg(call.Argument(0).String())
			if !ok {
				return vm.ToValue("")
			}
			return vm.ToValue(base64.StdEncoding.EncodeToString(data))
		},
		"aesCbcEncryptRawHex": func(call goja.FunctionCall) goja.Value {
			return aesRawHex(call, true, vm)
		},
		"aesCbcDecryptRawHex": func(call goja.FunctionCall) goja.Value {
			return aesRawHex(call, false, vm)
		},
		"hmac": func(call goja.FunctionCall) goja.Value {
			alg := strings.ToLower(call.Argument(0).String())
			key := bytesValue(call, 1)
			msg := bytesValue(call, 2)
			var mac hashWriteCloser
			switch alg {
			case "sha1":
				mac = hmac.New(sha1.New, key)
			case "sha256", "":
				mac = hmac.New(sha256.New, key)
			default:
				return vm.ToValue("")
			}
			_, _ = mac.Write(msg)
			return vm.ToValue(hex.EncodeToString(mac.Sum(nil)))
		},
		"base64Encode": func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(base64.StdEncoding.EncodeToString(bytesValue(call, 0)))
		},
		"base64Decode": func(call goja.FunctionCall) goja.Value {
			data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(call.Argument(0).String()))
			if err != nil {
				return vm.ToValue("")
			}
			return vm.ToValue(string(data))
		},
		"base64UrlEncode": func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(base64.RawURLEncoding.EncodeToString(bytesValue(call, 0)))
		},
		"base64UrlDecode": func(call goja.FunctionCall) goja.Value {
			data, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(call.Argument(0).String()))
			if err != nil {
				return vm.ToValue("")
			}
			return vm.ToValue(string(data))
		},
		"aesEncrypt": func(call goja.FunctionCall) goja.Value {
			return aesCrypt(call, true, vm)
		},
		"aesDecrypt": func(call goja.FunctionCall) goja.Value {
			return aesCrypt(call, false, vm)
		},
		"rsaEncrypt": func(call goja.FunctionCall) goja.Value {
			pub, err := parsePublicKey(call.Argument(0).String())
			if err != nil {
				return vm.ToValue("")
			}
			enc, err := rsa.EncryptPKCS1v15(rand.Reader, pub, bytesValue(call, 1))
			if err != nil {
				return vm.ToValue("")
			}
			return vm.ToValue(base64.StdEncoding.EncodeToString(enc))
		},
		"randomHex": func(call goja.FunctionCall) goja.Value {
			n := intValue(call.Argument(0).Export())
			if n <= 0 || n > 128 {
				n = 16
			}
			buf := make([]byte, n)
			_, _ = rand.Read(buf)
			return vm.ToValue(hex.EncodeToString(buf))
		},
		"uuid": func(call goja.FunctionCall) goja.Value {
			buf := make([]byte, 16)
			_, _ = rand.Read(buf)
			buf[6] = (buf[6] & 0x0f) | 0x40
			buf[8] = (buf[8] & 0x3f) | 0x80
			h := hex.EncodeToString(buf)
			return vm.ToValue(h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32])
		},
	}
}

type hashWriteCloser interface {
	Write([]byte) (int, error)
	Sum([]byte) []byte
}

func aesCrypt(call goja.FunctionCall, encrypt bool, vm *goja.Runtime) goja.Value {
	key := bytesValue(call, 0)
	iv := bytesValue(call, 1)
	input := bytesValue(call, 2)
	if !encrypt {
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(input)))
		if err != nil {
			return vm.ToValue("")
		}
		input = decoded
	}
	mode := strings.ToLower(call.Argument(3).String())
	if mode == "" {
		mode = "cbc"
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return vm.ToValue("")
	}
	if mode == "ecb" {
		if len(input) == 0 || len(input)%aes.BlockSize != 0 {
			if !encrypt {
				return vm.ToValue("")
			}
		}
		if encrypt {
			input = pkcs7Pad(input, aes.BlockSize)
		}
		if len(input) == 0 || len(input)%aes.BlockSize != 0 {
			return vm.ToValue("")
		}
		out := make([]byte, len(input))
		for i := 0; i < len(input); i += aes.BlockSize {
			block.Encrypt(out[i:i+aes.BlockSize], input[i:i+aes.BlockSize])
		}
		if encrypt {
			return vm.ToValue(base64.StdEncoding.EncodeToString(out))
		}
		out = pkcs7Unpad(out, aes.BlockSize)
		return vm.ToValue(string(out))
	}
	if len(iv) != aes.BlockSize {
		return vm.ToValue("")
	}
	if encrypt {
		plain := pkcs7Pad(input, aes.BlockSize)
		out := make([]byte, len(plain))
		cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, plain)
		return vm.ToValue(base64.StdEncoding.EncodeToString(out))
	}
	if len(input) == 0 || len(input)%aes.BlockSize != 0 {
		return vm.ToValue("")
	}
	out := make([]byte, len(input))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, input)
	out = pkcs7Unpad(out, aes.BlockSize)
	return vm.ToValue(string(out))
}

func pkcs7Pad(data []byte, size int) []byte {
	pad := size - len(data)%size
	return append(append([]byte(nil), data...), bytes.Repeat([]byte{byte(pad)}, pad)...)
}

func pkcs7Unpad(data []byte, size int) []byte {
	if len(data) == 0 || len(data)%size != 0 {
		return data
	}
	pad := int(data[len(data)-1])
	if pad == 0 || pad > size || pad > len(data) {
		return data
	}
	for i := len(data) - pad; i < len(data); i++ {
		if int(data[i]) != pad {
			return data
		}
	}
	return data[:len(data)-pad]
}

func decodeHexArg(text string) ([]byte, bool) {
	text = strings.TrimSpace(text)
	if len(text) == 0 {
		return []byte{}, true
	}
	if len(text) > maxResponseBytes*2 || len(text)%2 != 0 {
		return nil, false
	}
	data, err := hex.DecodeString(text)
	if err != nil {
		return nil, false
	}
	return data, true
}

func hashHexFunc(vm *goja.Runtime, newHash func() hash.Hash) func(goja.FunctionCall) goja.Value {
	return func(call goja.FunctionCall) goja.Value {
		data, ok := decodeHexArg(call.Argument(0).String())
		if !ok {
			return vm.ToValue("")
		}
		h := newHash()
		_, _ = h.Write(data)
		return vm.ToValue(hex.EncodeToString(h.Sum(nil)))
	}
}

func aesRawHex(call goja.FunctionCall, encrypt bool, vm *goja.Runtime) goja.Value {
	key, okKey := decodeHexArg(call.Argument(0).String())
	iv, okIV := decodeHexArg(call.Argument(1).String())
	data, okData := decodeHexArg(call.Argument(2).String())
	if !okKey || !okIV || !okData || len(iv) != aes.BlockSize || len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return vm.ToValue("")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return vm.ToValue("")
	}
	out := make([]byte, len(data))
	if encrypt {
		cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, data)
	} else {
		cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, data)
	}
	return vm.ToValue(hex.EncodeToString(out))
}

// sm3Digest implements GB/T 32905-2016 SM3 for module request signing.
type sm3Digest struct {
	buf []byte
}

func (s *sm3Digest) Write(p []byte) (int, error) {
	s.buf = append(s.buf, p...)
	return len(p), nil
}

func (s *sm3Digest) Sum(in []byte) []byte {
	return append(in, sm3Sum(s.buf)...)
}

func (s *sm3Digest) Reset()         { s.buf = s.buf[:0] }
func (s *sm3Digest) Size() int      { return 32 }
func (s *sm3Digest) BlockSize() int { return 64 }

func sm3Rotl(x uint32, n uint) uint32 {
	n &= 31
	if n == 0 {
		return x
	}
	return (x << n) | (x >> (32 - n))
}

func sm3Sum(data []byte) []byte {
	h := [8]uint32{0x7380166f, 0x4914b2b9, 0x172442d7, 0xda8a0600, 0xa96f30bc, 0x163138aa, 0xe38dee4d, 0xb0fb0e4e}
	bitLen := uint64(len(data)) * 8
	padded := append([]byte(nil), data...)
	padded = append(padded, 0x80)
	for len(padded)%64 != 56 {
		padded = append(padded, 0)
	}
	for shift := 56; shift >= 0; shift -= 8 {
		padded = append(padded, byte(bitLen>>uint(shift)))
	}
	var w [68]uint32
	var w1 [64]uint32
	for offset := 0; offset < len(padded); offset += 64 {
		for i := 0; i < 16; i++ {
			w[i] = uint32(padded[offset+i*4])<<24 | uint32(padded[offset+i*4+1])<<16 | uint32(padded[offset+i*4+2])<<8 | uint32(padded[offset+i*4+3])
		}
		for i := 16; i < 68; i++ {
			x := w[i-16] ^ w[i-9] ^ sm3Rotl(w[i-3], 15)
			w[i] = x ^ sm3Rotl(x, 15) ^ sm3Rotl(x, 23) ^ sm3Rotl(w[i-13], 7) ^ w[i-6]
		}
		for i := 0; i < 64; i++ {
			w1[i] = w[i] ^ w[i+4]
		}
		a, b, c, d, e, f, g, hh := h[0], h[1], h[2], h[3], h[4], h[5], h[6], h[7]
		for j := 0; j < 64; j++ {
			var ff, gg uint32
			var tj uint32
			if j < 16 {
				ff = a ^ b ^ c
				gg = e ^ f ^ g
				tj = 0x79cc4519
			} else {
				ff = (a & b) | (a & c) | (b & c)
				gg = (e & f) | (^e & g)
				tj = 0x7a879d8a
			}
			ss1 := sm3Rotl(sm3Rotl(a, 12)+e+sm3Rotl(tj, uint(j)), 7)
			ss2 := ss1 ^ sm3Rotl(a, 12)
			t1 := ff + d + ss2 + w1[j]
			t2 := gg + hh + ss1 + w[j]
			d = c
			c = sm3Rotl(b, 9)
			b = a
			a = t1
			hh = g
			g = sm3Rotl(f, 19)
			f = e
			e = t2 ^ sm3Rotl(t2, 9) ^ sm3Rotl(t2, 17)
		}
		h[0] ^= a
		h[1] ^= b
		h[2] ^= c
		h[3] ^= d
		h[4] ^= e
		h[5] ^= f
		h[6] ^= g
		h[7] ^= hh
	}
	out := make([]byte, 32)
	for i, v := range h {
		out[i*4] = byte(v >> 24)
		out[i*4+1] = byte(v >> 16)
		out[i*4+2] = byte(v >> 8)
		out[i*4+3] = byte(v)
	}
	return out
}

func parsePublicKey(text string) (*rsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(strings.TrimSpace(text)))
	if block == nil {
		return nil, errors.New("invalid public key")
	}
	if pub, err := x509.ParsePKIXPublicKey(block.Bytes); err == nil {
		if rsaPub, ok := pub.(*rsa.PublicKey); ok {
			return rsaPub, nil
		}
	}
	if rsaPub, err := x509.ParsePKCS1PublicKey(block.Bytes); err == nil {
		return rsaPub, nil
	}
	return nil, errors.New("unsupported public key")
}

// jsonUnused keeps the JSON import available for future host extensions.
var _ = json.Unmarshal
