package services

import (
	"crypto/ed25519"
	"sync"

	"dfnotes-go/internal/models"
)

type Session struct {
	mu         sync.RWMutex
	user       *models.UserIdentity
	derivedKey []byte
	privateKey ed25519.PrivateKey
}

func NewSession() *Session {
	return &Session{}
}

func (s *Session) SetAuthenticated(user *models.UserIdentity, derivedKey []byte, privateKey ed25519.PrivateKey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.user = user
	s.derivedKey = derivedKey
	s.privateKey = privateKey
}

func (s *Session) IsAuthenticated() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.user != nil && s.derivedKey != nil
}

func (s *Session) User() *models.UserIdentity {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.user
}

// DerivedKey returns a copy of the master key, or nil when locked. A copy,
// so that an operation already under way when the session is locked finishes
// with the whole key: Clear zeroes the session's own bytes in place, and a
// case key wrapped with a half-zeroed master key could never be opened again.
func (s *Session) DerivedKey() []byte {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.derivedKey == nil {
		return nil
	}
	return append([]byte(nil), s.derivedKey...)
}

// PrivateKey returns a copy of the signing key, or nil when locked, for the
// same reason as DerivedKey.
func (s *Session) PrivateKey() ed25519.PrivateKey {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.privateKey == nil {
		return nil
	}
	return append(ed25519.PrivateKey(nil), s.privateKey...)
}

func (s *Session) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Zero key material
	for i := range s.derivedKey {
		s.derivedKey[i] = 0
	}
	for i := range s.privateKey {
		s.privateKey[i] = 0
	}
	s.derivedKey = nil
	s.privateKey = nil
	s.user = nil
}
