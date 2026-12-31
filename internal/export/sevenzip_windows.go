//go:build windows

package export

import (
	"bytes"
	"errors"
	"os/exec"
	"strings"
)

// run7z runs "7z a" in dir. On Windows the password is still passed as an
// argument. Standard input there is decoded with the console code page, which
// would silently change a non-ASCII password, and that has not been tested;
// an archive nobody can open is worse than the exposure, which on Windows is
// limited to processes of the same user and administrators.
func run7z(dir, password string, args ...string) (string, error) {
	if strings.ContainsAny(password, "\r\n") {
		return "", errors.New("archive password must not contain line breaks")
	}

	cmd := exec.Command("7z", append([]string{"a", "-p" + password}, args...)...)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return out.String(), err
}
