// Package source implements Playlet's own hot-updatable source runtime,
// catalog verification, installation and lifecycle. It shares no format or
// code with any third-party module system.
package source

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	srcapi "playlet/contract/source"
)

var (
	sourceIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,31}$`)
	semverPattern   = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	hostLabel       = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)
)

var allowedCapabilities = map[string]bool{
	"search": true, "account": true, "dynamicHosts": true, "danmaku": true, "continuousFeed": true,
}

func ValidID(id string) bool { return sourceIDPattern.MatchString(id) }

func ParseManifest(data []byte) (srcapi.Manifest, error) {
	var m srcapi.Manifest
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return m, fmt.Errorf("manifest 格式无效: %w", err)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return m, errors.New("manifest 包含多余数据")
	}
	if err := ValidateManifest(m); err != nil {
		return m, err
	}
	return m, nil
}

func ValidateManifest(m srcapi.Manifest) error {
	if !sourceIDPattern.MatchString(m.ID) {
		return errors.New("站源 ID 无效")
	}
	if strings.TrimSpace(m.Name) == "" || len([]rune(m.Name)) > 64 {
		return errors.New("站源名称无效")
	}
	if !semverPattern.MatchString(m.Version) {
		return errors.New("站源版本号无效")
	}
	if m.APIVersion != 1 {
		return fmt.Errorf("不支持的站源 API 版本 %d", m.APIVersion)
	}
	if m.MinAppVersion != "" && !semverPattern.MatchString(m.MinAppVersion) {
		return errors.New("最低应用版本无效")
	}
	if len([]rune(m.Description)) > 200 {
		return errors.New("站源描述过长")
	}
	if len(m.Hosts) == 0 || len(m.Hosts) > 32 {
		return errors.New("站源主机白名单无效")
	}
	for _, h := range m.Hosts {
		if err := validateHostPattern(h); err != nil {
			return err
		}
	}
	seen := map[string]bool{}
	for _, c := range m.Capabilities {
		if !allowedCapabilities[c] {
			return fmt.Errorf("不支持的站源能力 %q", c)
		}
		if seen[c] {
			return fmt.Errorf("重复的能力 %q", c)
		}
		seen[c] = true
	}
	if m.ContinuousFeed && !seen["continuousFeed"] {
		return errors.New("continuousFeed 需要在 capabilities 中声明")
	}
	return nil
}

func validateHostPattern(pattern string) error {
	p := strings.ToLower(strings.TrimSpace(pattern))
	if p == "" || len(p) > 253 || strings.ContainsAny(p, "/\\:@ \t\r\n") {
		return fmt.Errorf("主机白名单无效: %q", pattern)
	}
	check := p
	if strings.HasPrefix(check, "*.") {
		check = strings.TrimPrefix(check, "*.")
		if check == "" {
			return fmt.Errorf("主机白名单无效: %q", pattern)
		}
	}
	labels := strings.Split(check, ".")
	if len(labels) < 2 {
		return fmt.Errorf("主机白名单无效: %q", pattern)
	}
	for _, label := range labels {
		if label == "" || len(label) > 63 || !hostLabel.MatchString(label) {
			return fmt.Errorf("主机白名单无效: %q", pattern)
		}
	}
	return nil
}

// CompareVersions compares dotted numeric versions, returning -1, 0 or 1.
func CompareVersions(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x < y {
			return -1
		}
		if x > y {
			return 1
		}
	}
	return 0
}

func HostAllowed(host string, patterns []string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "" {
		return false
	}
	// Strip a port if present.
	if idx := strings.LastIndex(h, ":"); idx > 0 && !strings.Contains(h, "]") {
		if _, err := strconv.Atoi(h[idx+1:]); err == nil {
			h = h[:idx]
		}
	}
	for _, raw := range patterns {
		p := strings.ToLower(strings.TrimSpace(raw))
		if strings.HasPrefix(p, "*.") {
			suffix := strings.TrimPrefix(p, "*.")
			if strings.HasSuffix(h, "."+suffix) && len(h) > len(suffix)+1 {
				return true
			}
			continue
		}
		if h == p {
			return true
		}
	}
	return false
}
