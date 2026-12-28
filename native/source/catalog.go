package source

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	srcapi "playlet/contract/source"
)

const (
	OfficialRepoID       = "official"
	OfficialRepoURL      = "https://raw.githubusercontent.com/Serendipity404/playlet-sources/main/catalogs/public.json"
	OfficialAdultRepoID  = "official-adult"
	OfficialAdultRepoURL = "https://raw.githubusercontent.com/Serendipity404/playlet-sources/main/catalogs/adult.json"
	MaxCatalogBytes      = 2 << 20
	MaxScriptBytes       = 2 << 20
	MaxZipBytes          = 4 << 20
)

// Catalog is the single index.json of a source repository.
type Catalog struct {
	SchemaVersion int     `json:"schemaVersion,omitempty"`
	Channel       string  `json:"channel,omitempty"`
	Document      []byte  `json:"-"`
	APIVersion    int     `json:"apiVersion"`
	Name          string  `json:"name,omitempty"`
	UpdatedAt     string  `json:"updatedAt,omitempty"`
	Entries       []Entry `json:"entries"`
	Signature     string  `json:"-"`
	SignedData    []byte  `json:"-"`
}

// Entry describes one hot-updatable source in a repository.
type Entry struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Version        string   `json:"version"`
	APIVersion     int      `json:"apiVersion"`
	MinAppVersion  string   `json:"minAppVersion,omitempty"`
	Adult          bool     `json:"adult,omitempty"`
	ContinuousFeed bool     `json:"continuousFeed,omitempty"`
	Description    string   `json:"description,omitempty"`
	Hosts          []string `json:"hosts"`
	Capabilities   []string `json:"capabilities,omitempty"`
	Path           string   `json:"path,omitempty"`
	ManifestSHA256 string   `json:"manifestSha256,omitempty"`
	SHA256         string   `json:"sha256"`
	Changelog      string   `json:"changelog,omitempty"`
	UpdatedAt      string   `json:"updatedAt,omitempty"`
}

func ParseCatalog(data []byte) (Catalog, error) {
	if len(data) > MaxCatalogBytes {
		return Catalog{}, errors.New("站源索引过大")
	}
	var env struct {
		Payload   string `json:"payload"`
		Signature string `json:"signature"`
	}
	if err := json.Unmarshal(data, &env); err == nil && env.Payload != "" {
		payload, err := base64.StdEncoding.DecodeString(env.Payload)
		if err != nil || len(payload) == 0 || len(payload) > MaxCatalogBytes {
			return Catalog{}, errors.New("站源索引签名封装无效")
		}
		var c Catalog
		if err := json.Unmarshal(payload, &c); err != nil {
			return c, fmt.Errorf("站源索引格式无效: %w", err)
		}
		c.Document = append([]byte(nil), data...)
		c.Signature = env.Signature
		c.SignedData = payload
		return validateCatalog(c)
	}
	var c Catalog
	if err := json.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("站源索引格式无效: %w", err)
	}
	c.SignedData = append([]byte(nil), data...)
	c.Document = c.SignedData
	return validateCatalog(c)
}

// VerifySignature verifies a signed catalog envelope with an Ed25519 key.
func (c Catalog) VerifySignature(key ed25519.PublicKey) error {
	if len(key) != ed25519.PublicKeySize || len(c.Signature) == 0 || len(c.SignedData) == 0 {
		return errors.New("站源索引缺少有效签名")
	}
	sig, err := base64.StdEncoding.DecodeString(c.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize || !ed25519.Verify(key, c.SignedData, sig) {
		return errors.New("站源索引签名校验失败")
	}
	return nil
}

func validateCatalog(c Catalog) (Catalog, error) {
	if c.APIVersion != 1 {
		return c, fmt.Errorf("不支持的站源索引版本 %d", c.APIVersion)
	}
	if len(c.Entries) == 0 || len(c.Entries) > 200 {
		return c, errors.New("站源索引条目数量无效")
	}
	seen := map[string]bool{}
	for i := range c.Entries {
		e := &c.Entries[i]
		if !ValidID(e.ID) {
			return c, fmt.Errorf("站源索引包含无效 ID %q", e.ID)
		}
		if seen[e.ID] {
			return c, fmt.Errorf("站源索引包含重复 ID %q", e.ID)
		}
		seen[e.ID] = true
		if e.Path == "" {
			e.Path = "sources/" + e.ID
		}
		if !validRelativePath(e.Path) {
			return c, fmt.Errorf("站源 %s 路径无效", e.ID)
		}
		if e.ManifestSHA256 != "" {
			if digest, err := hex.DecodeString(e.ManifestSHA256); err != nil || len(digest) != 32 {
				return c, fmt.Errorf("站源 %s 清单摘要无效", e.ID)
			}
		}
		if len(e.SHA256) != 64 {
			return c, fmt.Errorf("站源 %s 校验值无效", e.ID)
		}
		for _, ch := range strings.ToLower(e.SHA256) {
			if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
				return c, fmt.Errorf("站源 %s 校验值无效", e.ID)
			}
		}
		e.SHA256 = strings.ToLower(e.SHA256)
		entryManifest := srcapi.Manifest{
			ID: e.ID, Name: e.Name, Version: e.Version, APIVersion: e.APIVersion,
			MinAppVersion: e.MinAppVersion, Adult: e.Adult, ContinuousFeed: e.ContinuousFeed,
			Description: e.Description, Hosts: e.Hosts, Capabilities: e.Capabilities,
		}
		if err := ValidateManifest(entryManifest); err != nil {
			return c, fmt.Errorf("站源 %s：%w", e.ID, err)
		}
	}
	return c, nil
}

func validRelativePath(p string) bool {
	if p == "" || len(p) > 128 || strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\\%?#:") {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

// ValidateRepoURL checks that a repository URL is HTTPS, or HTTP only for
// loopback development servers, without embedded credentials.
func ValidateRepoURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil {
		return nil, errors.New("站源仓库地址无效")
	}
	switch u.Scheme {
	case "https":
	case "http":
		host := strings.ToLower(u.Hostname())
		if host != "127.0.0.1" && host != "localhost" && host != "::1" {
			return nil, errors.New("站源仓库必须使用 HTTPS")
		}
	default:
		return nil, errors.New("站源仓库必须使用 HTTPS")
	}
	if u.Fragment != "" {
		return nil, errors.New("站源仓库地址无效")
	}
	return u, nil
}

func CompareVersion(a, b string) int { return CompareVersions(a, b) }
