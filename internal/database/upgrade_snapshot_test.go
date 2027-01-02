package database

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func latestVersion(t *testing.T) int {
	t.Helper()
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

// The app shows "Upgrading your database" from this callback, so it has to
// fire for a database that needs an upgrade and only for that.
func TestOpenNotifyReportsAnUpgrade(t *testing.T) {
	latest := latestVersion(t)
	type call struct{ from, to int }
	var calls []call
	notify := func(from, to int) { calls = append(calls, call{from, to}) }

	// A brand-new database is created, not upgraded.
	fresh := filepath.Join(t.TempDir(), "fresh.db")
	db, err := OpenNotify(fresh, notify)
	if err != nil {
		t.Fatalf("open a new database: %v", err)
	}
	db.Close()
	if len(calls) != 0 {
		t.Errorf("a new database was reported as an upgrade: %+v", calls)
	}

	// One that is a version behind is.
	old := filepath.Join(t.TempDir(), "dfnotes.db")
	openAtVersion(t, old, latest-1).Close()
	db, err = OpenNotify(old, notify)
	if err != nil {
		t.Fatalf("open a database one version behind: %v", err)
	}
	db.Close()
	if len(calls) != 1 || calls[0] != (call{latest - 1, latest}) {
		t.Errorf("upgrade calls = %+v, want one from %d to %d", calls, latest-1, latest)
	}

	// Opening it again has nothing to do.
	calls = nil
	db, err = OpenNotify(old, notify)
	if err != nil {
		t.Fatalf("open the upgraded database: %v", err)
	}
	db.Close()
	if len(calls) != 0 {
		t.Errorf("an up-to-date database was reported as an upgrade: %+v", calls)
	}
}

// A file with the snapshot name must always be a complete snapshot. The copy
// is written under a .tmp name, and what an interrupted upgrade left behind
// under that name is removed by the next one.
//
// Folder and database names with characters a file name pattern treats as
// special are covered: the cleanup once used such a pattern on the full path
// and found nothing in a folder like "Cases [2026]".
func TestSnapshotIsNeverLeftHalfWrittenUnderItsName(t *testing.T) {
	cases := []struct{ name, folder, stem string }{
		{"plain names", "cases", "dfnotes"},
		{"brackets in the folder name", "Cases [2026]", "dfnotes"},
		{"brackets in the database name", "cases", "notes [lab-2]"},
		{"brackets in both", "Cases [2026] {a,b}", "dfnotes [1]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), tc.folder)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			checkSnapshotCleanup(t, dir, tc.stem)
		})
	}
}

func checkSnapshotCleanup(t *testing.T, dir, stem string) {
	t.Helper()
	latest := latestVersion(t)
	path := filepath.Join(dir, stem+".db")
	openAtVersion(t, path, latest-1).Close()

	// What a close during the copy leaves: an unfinished file and SQLite's
	// journal beside it. Plus files that only look similar and must stay.
	stale := filepath.Join(dir, stem+".pre-migration-v18-to-v19-20261231T000000Z.db.tmp")
	finished := stem + ".pre-migration-v17-to-v18-20261230T000000Z.db"
	keep := []string{
		filepath.Join(dir, finished), // a finished snapshot
		filepath.Join(dir, "other.pre-migration-v18-to-v19-20261231T000000Z.db.tmp"), // another database's
		filepath.Join(dir, "x"+stem+".pre-migration-v18-to-v19-20261231T000000Z.db.tmp"),
		filepath.Join(dir, stem+".db.tmp"),
		filepath.Join(dir, stem+".pre-migration-notes.txt"),
	}
	for _, f := range append([]string{stale, stale + "-journal"}, keep...) {
		if err := os.WriteFile(f, []byte("leftover"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	db, err := Open(path)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	db.Close()

	for _, f := range []string{stale, stale + "-journal"} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("the unfinished snapshot %s was not removed", filepath.Base(f))
		}
	}
	for _, f := range keep {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("%s should have been left alone: %v", filepath.Base(f), err)
		}
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var snapshots []string
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, stem+".pre-migration-v") || name == finished {
			continue
		}
		if strings.HasSuffix(name, snapshotTempSuffix) || strings.HasSuffix(name, "-journal") {
			t.Errorf("the upgrade left a temporary file behind: %s", name)
			continue
		}
		snapshots = append(snapshots, name)
	}
	if len(snapshots) != 1 {
		t.Fatalf("snapshots after the upgrade = %v, want exactly one", snapshots)
	}
	if err := CheckIntegrity(filepath.Join(dir, snapshots[0])); err != nil {
		t.Errorf("snapshot: %v", err)
	}
	snap, err := openConn(filepath.Join(dir, snapshots[0]))
	if err != nil {
		t.Fatal(err)
	}
	defer snap.Close()
	var version int
	if err := snap.QueryRow("SELECT MAX(version) FROM schema_version").Scan(&version); err != nil || version != latest-1 {
		t.Errorf("snapshot schema version = %d, err=%v; want %d, the state before the upgrade", version, err, latest-1)
	}
}
