package export

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// sevenZipPlaces lists, for each system, the full paths where the 7-Zip
// command line program is normally installed. They are looked at before
// PATH because a desktop app often does not get the PATH a terminal has:
// the 7-Zip installer for Windows does not add itself to PATH, and a macOS
// app opened from Finder does not see Homebrew's folders.
//
// Only fixed, absolute paths in places that need administrator rights (or
// Homebrew's own prefix) belong here. Never add the current folder, the
// app's folder or a path built from an environment variable: this program
// is handed the archive password.
var sevenZipPlaces = map[string][]string{
	"windows": {
		`C:\Program Files\7-Zip\7z.exe`,
		`C:\Program Files (x86)\7-Zip\7z.exe`,
	},
	"darwin": {
		"/opt/homebrew/bin/7z",  // Homebrew on Apple silicon: p7zip
		"/opt/homebrew/bin/7zz", // Homebrew on Apple silicon: sevenzip
		"/usr/local/bin/7z",     // Homebrew on Intel
		"/usr/local/bin/7zz",
		"/opt/local/bin/7z", // MacPorts
		"/opt/local/bin/7zz",
	},
	"linux": {
		"/usr/bin/7z",
		"/usr/bin/7zz",
		"/usr/local/bin/7z",
		"/usr/local/bin/7zz",
	},
}

// sevenZipNames are the program names tried on PATH after the fixed places.
// 7zz is what 7-Zip's own builds for Linux and macOS are called.
var sevenZipNames = []string{"7z", "7zz"}

// sevenZipHelp says what to install, for the system the app runs on.
var sevenZipHelp = map[string]string{
	"windows": `install 7-Zip from https://www.7-zip.org/ (the default folder, C:\Program Files\7-Zip, is found automatically; for another folder, add it to PATH), then export again`,
	"darwin":  "install it with Homebrew (brew install sevenzip, or brew install p7zip), then export again",
	"linux":   "install it (Debian and Ubuntu: sudo apt install p7zip-full, or 7zip on newer releases), then export again",
}

// locate7z is find7z, replaceable in tests that stand in for the program.
var locate7z = find7z

// find7z returns the full path of the 7-Zip command line program.
func find7z() (string, error) {
	return find7zOn(runtime.GOOS, isProgram, exec.LookPath)
}

func find7zOn(goos string, isProgram func(string) bool, lookPath func(string) (string, error)) (string, error) {
	for _, p := range sevenZipPlaces[goos] {
		if isProgram(p) {
			return p, nil
		}
	}
	for _, name := range sevenZipNames {
		// LookPath refuses a match in the current folder; any error is
		// treated as not found. A relative result is not used either.
		if p, err := lookPath(name); err == nil && isAbs(goos, p) {
			return p, nil
		}
	}
	help := sevenZipHelp[goos]
	if help == "" {
		help = "install the 7z command line program, then export again"
	}
	return "", errors.New("the 7-Zip program (7z) that case export needs was not found: " + help)
}

func isAbs(goos, p string) bool {
	if goos != runtime.GOOS {
		// Only tests ask about another system; accept either form there.
		return filepath.IsAbs(p) || (len(p) > 2 && p[1] == ':') || (len(p) > 0 && p[0] == '/')
	}
	return filepath.IsAbs(p)
}

// isProgram reports whether path is a regular file (after following links)
// that can be run.
func isProgram(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	return runtime.GOOS == "windows" || info.Mode().Perm()&0o111 != 0
}
