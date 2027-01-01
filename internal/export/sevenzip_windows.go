//go:build windows

package export

import (
	"bytes"
	"errors"
	"os/exec"
	"strings"
	"syscall"
)

// run7z runs program, the 7-Zip found by find7z, as "7z a" in dir. On Windows the password is still passed as an
// argument. Standard input there is decoded with the console code page, which
// would silently change a non-ASCII password, and that has not been tested;
// an archive nobody can open is worse than the exposure, which on Windows is
// limited to processes of the same user and administrators.
func run7z(program, dir, password string, args ...string) (string, error) {
	if strings.ContainsAny(password, "\r\n") {
		return "", errors.New("archive password must not contain line breaks")
	}

	cmd := exec.Command(program, append([]string{"a", "-p" + password}, args...)...)
	cmd.Dir = dir
	// 7z.exe is a console program; without this a console window flashes
	// up over the app while the archive is written.
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return out.String(), err
}
