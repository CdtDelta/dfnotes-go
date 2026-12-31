package services

import (
	"fmt"
	"unicode/utf16"
)

// MinPasswordLength is the shortest login or case password the backend
// accepts. The frontend checks the same length; this is the check that cannot
// be bypassed.
const MinPasswordLength = 8

// checkPasswordLength counts the way the frontend does (UTF-16 code units, as
// JavaScript's String.length), so the two checks never disagree.
func checkPasswordLength(what, password string) error {
	if len(utf16.Encode([]rune(password))) < MinPasswordLength {
		return fmt.Errorf("%s must be at least %d characters", what, MinPasswordLength)
	}
	return nil
}
