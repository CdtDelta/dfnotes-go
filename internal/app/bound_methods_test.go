package app

import (
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// Wails makes every exported method of *App callable from the page, so the
// set of exported methods is the app's whole interface to untrusted note
// content. testdata/bound_methods.txt pins that set, with signatures. Adding,
// removing or changing a binding must show up as an edit to that file in
// review; a new binding also needs its gate listed in app_guard_test.go.
func TestBoundMethodsArePinned(t *testing.T) {
	typ := reflect.TypeOf(&App{})
	var got []string
	for i := 0; i < typ.NumMethod(); i++ {
		m := typ.Method(i)
		got = append(got, m.Name+" "+strings.Replace(m.Type.String(), "*app.App", "*App", 1))
	}
	sort.Strings(got)

	raw, err := os.ReadFile("testdata/bound_methods.txt")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")

	seen := map[string]bool{}
	for _, w := range want {
		seen[w] = true
	}
	for _, g := range got {
		if !seen[g] {
			t.Errorf("bound method not in testdata/bound_methods.txt: %s", g)
		}
		delete(seen, g)
	}
	for w := range seen {
		t.Errorf("listed in testdata/bound_methods.txt but not bound: %s", w)
	}
}
