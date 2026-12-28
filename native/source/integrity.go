package source

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	srcapi "playlet/contract/source"
)

func digestOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (e *Engine) verifyDocument(repo Repository, data []byte) (Catalog, error) {
	catalog, err := ParseCatalog(data)
	if err != nil {
		return Catalog{}, err
	}
	if !repo.Official && repo.ID != OfficialRepoID && repo.ID != OfficialAdultRepoID {
		if e.family {
			return Catalog{}, errors.New("家庭版仅支持官方公开目录")
		}
		return catalog, nil
	}
	if err := catalog.VerifySignature(e.officialKey); err != nil {
		return Catalog{}, err
	}
	channel := "public"
	if repo.ID == OfficialAdultRepoID {
		if !e.adultAllowed() {
			return Catalog{}, errors.New("站源未解锁")
		}
		channel = "adult"
	}
	if catalog.Channel != channel || catalog.SchemaVersion != 1 {
		return Catalog{}, errors.New("官方目录的渠道或版本不匹配")
	}
	for _, entry := range catalog.Entries {
		if entry.Adult != (channel == "adult") || entry.ManifestSHA256 == "" {
			return Catalog{}, errors.New("站源分级或文件摘要不完整")
		}
	}
	return catalog, nil
}

func (e *Engine) validateInstalled(m srcapi.Manifest, manifest, script []byte, origin originMeta) bool {
	if len(script) == 0 || len(script) > MaxScriptBytes || len(manifest) > 64<<10 ||
		(m.Adult && !e.adultAllowed()) || (m.MinAppVersion != "" && CompareVersions(m.MinAppVersion, e.appVersion) > 0) {
		return false
	}
	digest := digestOf(script)
	if digest != origin.SHA256 {
		return false
	}
	switch origin.Repository {
	case "bundled":
		original, err := bundledFS.ReadFile("bundled/" + m.ID + "/manifest.json")
		if err != nil {
			return false
		}
		expected, err := ParseManifest(original)
		if err != nil || !reflect.DeepEqual(expected, m) || expected.Adult {
			return false
		}
		bundled, err := bundledFS.ReadFile("bundled/" + m.ID + "/main.js")
		return err == nil && digest == digestOf(bundled)
	case OfficialRepoID, OfficialAdultRepoID:
		catalog, err := e.verifyDocument(Repository{ID: origin.Repository, Official: true}, origin.Proof)
		if err != nil {
			return false
		}
		for _, entry := range catalog.Entries {
			if entry.ID == m.ID && entry.Version == m.Version && entry.Adult == m.Adult && entry.SHA256 == digest && entry.ManifestSHA256 == digestOf(manifest) {
				return true
			}
		}
		return false
	default:
		return !e.family && (origin.Repository == "zip" || strings.HasPrefix(origin.Repository, "repo-"))
	}
}

func previousDir(modules, id string) string { return filepath.Join(modules, ".previous-"+id) }

// Recover a swap interrupted between the two directory renames.
func (e *Engine) recoverModules() {
	root := filepath.Join(e.dir, "modules")
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, entry := range entries {
		id, ok := strings.CutPrefix(entry.Name(), ".previous-")
		if !ok || !entry.IsDir() || !ValidID(id) {
			continue
		}
		target := filepath.Join(root, id)
		if _, err := os.Stat(target); errors.Is(err, os.ErrNotExist) {
			if err := os.Rename(previousDir(root, id), target); err != nil {
				e.warnings = append(e.warnings, "未能恢复站源 "+id)
			}
		}
	}
}
