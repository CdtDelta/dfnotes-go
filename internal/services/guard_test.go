package services

import (
	"strings"
	"testing"
)

func TestCheckPasswordLength(t *testing.T) {
	for _, pw := range []string{"", "short", "seven77"} {
		if err := checkPasswordLength("password", pw); err == nil {
			t.Errorf("%q accepted", pw)
		}
	}
	// Four emoji are eight UTF-16 units, which the frontend accepts.
	for _, pw := range []string{"eight888", "a much longer passphrase", "\U0001F600\U0001F600\U0001F600\U0001F600"} {
		if err := checkPasswordLength("password", pw); err != nil {
			t.Errorf("%q rejected: %v", pw, err)
		}
	}
	if err := checkPasswordLength("case password", "x"); err == nil || !strings.Contains(err.Error(), "case password") {
		t.Errorf("error does not name the field: %v", err)
	}
}
