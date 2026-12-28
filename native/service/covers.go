package service

import (
	"os"
	"path/filepath"
)

// clearCaches removes cached artwork and catalog files. Downloaded media is
// user data and is never deleted by clearCache.
func (a *application) clearCaches() {
	a.eng.Covers().Clear()
}

// storageStats reports cache bytes and free disk space for the data volume.
func (a *application) storageStats() Params {
	cache := a.eng.Covers().DiskBytes()
	free, total := freeSpace(a.dir)
	return Params{"cacheBytes": cache, "downloadBytes": dirBytes(filepath.Join(a.dir, "downloads")), "freeBytes": free, "totalBytes": total}
}

func dirBytes(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}
