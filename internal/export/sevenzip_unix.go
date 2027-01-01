//go:build !windows

package export

import (
	"bytes"
	"errors"
	"os/exec"
	"strings"
	"syscall"
)

// run7z runs program, the 7-Zip found by find7z, as "7z a" in dir with the archive password supplied on standard
// input. The password must not go on the command line: any local user can
// read another process's arguments (ps, /proc/<pid>/cmdline) while it runs.
//
// A bare -p makes 7z ask for the password. 7-Zip 21 and later read it from
// standard input and ask once. p7zip 16.02 (Ubuntu 22.04's p7zip-full) asks
// twice, enter and verify, through getpass(), which prefers the controlling
// terminal over standard input. So the password is written twice, which
// satisfies either version, and the child gets its own session with no
// controlling terminal, which makes getpass() fall back to standard input
// even when the app was started from a terminal.
func run7z(program, dir, password string, args ...string) (string, error) {
	if strings.ContainsAny(password, "\r\n") {
		return "", errors.New("archive password must not contain line breaks")
	}

	cmd := exec.Command(program, append([]string{"a", "-p"}, args...)...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(password + "\n" + password + "\n")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return out.String(), err
}
