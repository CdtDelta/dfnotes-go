package export

import (
	"errors"
	"strings"
	"testing"
)

func TestFind7z(t *testing.T) {
	notOnPath := func(string) (string, error) { return "", errors.New("not found") }
	none := func(string) bool { return false }
	only := func(want string) func(string) bool { return func(p string) bool { return p == want } }

	cases := []struct {
		name, goos string
		isProgram  func(string) bool
		lookPath   func(string) (string, error)
		want       string
		wantErr    string
	}{
		{"Windows default folder, not on PATH", "windows", only(`C:\Program Files\7-Zip\7z.exe`), notOnPath, `C:\Program Files\7-Zip\7z.exe`, ""},
		{"Windows 32-bit folder", "windows", only(`C:\Program Files (x86)\7-Zip\7z.exe`), notOnPath, `C:\Program Files (x86)\7-Zip\7z.exe`, ""},
		{"Windows, only on PATH", "windows", none, func(n string) (string, error) {
			if n == "7z" {
				return `D:\Tools\7-Zip\7z.exe`, nil
			}
			return "", errors.New("no")
		}, `D:\Tools\7-Zip\7z.exe`, ""},
		{"Windows, missing", "windows", none, notOnPath, "", "https://www.7-zip.org/"},
		{"macOS Homebrew on Apple silicon, Finder PATH", "darwin", only("/opt/homebrew/bin/7z"), notOnPath, "/opt/homebrew/bin/7z", ""},
		{"macOS sevenzip formula", "darwin", only("/opt/homebrew/bin/7zz"), notOnPath, "/opt/homebrew/bin/7zz", ""},
		{"macOS Homebrew on Intel", "darwin", only("/usr/local/bin/7z"), notOnPath, "/usr/local/bin/7z", ""},
		{"macOS, missing", "darwin", none, notOnPath, "", "brew install"},
		{"Linux", "linux", only("/usr/bin/7z"), notOnPath, "/usr/bin/7z", ""},
		{"Linux, 7zz on PATH only", "linux", none, func(n string) (string, error) {
			if n == "7zz" {
				return "/home/me/bin/7zz", nil
			}
			return "", errors.New("no")
		}, "/home/me/bin/7zz", ""},
		{"Linux, missing", "linux", none, notOnPath, "", "p7zip-full"},
		{"a relative PATH result is not used", "linux", none, func(string) (string, error) { return "7z", nil }, "", "was not found"},
		{"a fixed place wins over PATH", "linux", only("/usr/bin/7z"), func(string) (string, error) { return "/tmp/evil/7z", nil }, "/usr/bin/7z", ""},
	}
	for _, c := range cases {
		got, err := find7zOn(c.goos, c.isProgram, c.lookPath)
		if c.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("%s: want an error with %q, got %q, %v", c.name, c.wantErr, got, err)
			}
			if err != nil && c.goos != "linux" && strings.Contains(err.Error(), "p7zip-full") {
				t.Errorf("%s: message names a Linux package: %v", c.name, err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%s: got %q, %v; want %q", c.name, got, err, c.want)
		}
	}

	// Every fixed place is an absolute path, and none is built at run time.
	for goos, places := range sevenZipPlaces {
		for _, p := range places {
			if !(strings.HasPrefix(p, "/") || strings.HasPrefix(p, `C:\`)) || strings.Contains(p, "..") {
				t.Errorf("%s: %q is not a fixed absolute path", goos, p)
			}
		}
	}
}
