package app

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"dfnotes-go/internal/database"
)

func TestStartupDatabaseMessage(t *testing.T) {
	inUse := startupDatabaseMessage("/cases/dfnotes.db", fmt.Errorf("%w: switching: database is locked", database.ErrInUse))
	for _, want := range []string{"Another program has the database open", "/cases/dfnotes.db", "start dfnotes-go again"} {
		if !strings.Contains(inUse, want) {
			t.Errorf("in-use message is missing %q:\n%s", want, inUse)
		}
	}
	if strings.Contains(inUse, "database is locked") {
		t.Errorf("in-use message shows the raw SQLite error:\n%s", inUse)
	}

	newer := startupDatabaseMessage("/cases/dfnotes.db", fmt.Errorf("migrate: %w (database is at schema 25)", database.ErrNewerDatabase))
	if !strings.Contains(newer, "newer version of dfnotes-go") || !strings.Contains(newer, "restore a backup") || strings.Contains(newer, "schema 25") {
		t.Errorf("newer-database message = %q", newer)
	}
	other := startupDatabaseMessage("/cases/dfnotes.db", errors.New("migrate: boom"))
	if !strings.Contains(other, "migrate: boom") || !strings.Contains(other, "/cases/dfnotes.db") {
		t.Errorf("other failures must show the path and the reason:\n%s", other)
	}
}
