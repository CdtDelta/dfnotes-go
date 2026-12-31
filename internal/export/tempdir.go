package export

import (
	"log"
	"os"
	"path/filepath"
	"time"
)

// tempDirPattern is the os.MkdirTemp pattern for the folder an export is
// assembled in. It holds decrypted notes and images until the archive is
// written.
const tempDirPattern = "dfnotes-export-*"

// staleAfter is how old a leftover export folder must be before startup
// cleanup removes it. An export takes seconds; the margin only protects an
// export that another running copy of the app has in progress.
const staleAfter = time.Hour

// CleanStaleTempDirs removes export folders left in the system temp directory
// by a run that crashed or was killed before its deferred cleanup ran. Those
// folders hold decrypted case data. Called at startup; failures are logged,
// never fatal.
func CleanStaleTempDirs() {
	cleanStaleTempDirs(os.TempDir(), time.Now())
}

func cleanStaleTempDirs(root string, now time.Time) {
	matches, err := filepath.Glob(filepath.Join(root, tempDirPattern))
	if err != nil {
		return
	}
	for _, dir := range matches {
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() {
			// Lstat, not Stat: never follow a symlink someone planted under
			// this name.
			continue
		}
		if now.Sub(info.ModTime()) < staleAfter {
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			log.Printf("export: could not remove leftover temp folder %s: %v", dir, err)
			continue
		}
		log.Printf("export: removed leftover temp folder %s", dir)
	}
}
