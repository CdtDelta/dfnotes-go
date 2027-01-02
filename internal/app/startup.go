package app

import "sync"

// Startup phases, as GetStartupStatus reports them to the page.
const (
	// StartupStarting: the settings file is being read.
	StartupStarting = "starting"
	// StartupOpening: the configured database is being opened.
	StartupOpening = "opening"
	// StartupUpgrading: the database is being copied to a pre-migration
	// snapshot and upgraded. This is the slow one.
	StartupUpgrading = "upgrading"
	// StartupReady: startup has finished, with or without a database.
	StartupReady = "ready"
)

// startupState lets bindings wait for startup.
//
// Wails runs startup on its own goroutine while the window loads the page,
// so the page's first calls can arrive before the settings are read or the
// database is open. A binding that answered then would see no database and
// say so, which is how a user with a database was once shown the setup
// wizard during an upgrade. Bindings the page can reach before login
// therefore wait here first.
//
// The channels are made by expect, which Run calls before the window exists.
// An App built without it, as tests do when they open a database directly,
// has nothing to wait for and every wait returns at once.
type startupState struct {
	mu     sync.Mutex
	phase  string
	config chan struct{} // closed when the settings file has been read
	done   chan struct{} // closed when startup has returned
}

// expect says that startup is going to run, so waits must block until it has.
func (s *startupState) expect() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.phase = StartupStarting
	s.config = make(chan struct{})
	s.done = make(chan struct{})
}

func (s *startupState) setPhase(phase string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Only while startup is running. Opening another database later (Change
	// Location, the setup wizard) must not put the page back on the wait
	// screen's wording.
	if s.phase != "" && s.phase != StartupReady {
		s.phase = phase
	}
}

func (s *startupState) current() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.phase == "" {
		return StartupReady
	}
	return s.phase
}

func closeOnce(ch chan struct{}) {
	if ch == nil {
		return
	}
	select {
	case <-ch:
	default:
		close(ch)
	}
}

// configLoaded is called by startup once a.cfg is set.
func (s *startupState) configLoaded() {
	s.mu.Lock()
	defer s.mu.Unlock()
	closeOnce(s.config)
}

// finish is called when startup returns, however it returns.
func (s *startupState) finish() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.phase != "" {
		s.phase = StartupReady
	}
	closeOnce(s.config)
	closeOnce(s.done)
}

// waitConfig blocks until the settings file has been read.
func (s *startupState) waitConfig() {
	s.mu.Lock()
	ch := s.config
	s.mu.Unlock()
	if ch != nil {
		<-ch
	}
}

// wait blocks until startup has finished.
func (s *startupState) wait() {
	s.mu.Lock()
	ch := s.done
	s.mu.Unlock()
	if ch != nil {
		<-ch
	}
}

// GetStartupStatus reports how far startup has got: "starting", "opening",
// "upgrading" or "ready". It never waits. The page polls it to show a wait
// screen instead of asking anything else before the database is open.
func (a *App) GetStartupStatus() string {
	return a.start.current()
}
