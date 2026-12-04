package main

import (
	"os/exec"
	"strings"
	"testing"
)

// modernc.org/sqlite is transpiled against one modernc.org/libc, and upstream
// says to build with exactly that one. A newer libc still compiles, so a
// dependency bump would otherwise ship an untested pair.
func TestSQLiteLibcMatchesTheDriversOwnPin(t *testing.T) {
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("go", args...).Output()
		if err != nil {
			t.Fatalf("go %s: %v", strings.Join(args, " "), err)
		}
		return strings.TrimSpace(string(out))
	}
	const libc = "modernc.org/libc"
	selected := run("list", "-m", "-f", "{{.Version}}", libc)
	driver := run("list", "-m", "-f", "{{.GoMod}}", "modernc.org/sqlite")

	var want string
	for _, line := range strings.Split(run("mod", "edit", "-print", driver), "\n") {
		if f := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), "require ")); len(f) >= 2 && f[0] == libc {
			want = f[1]
		}
	}
	if want == "" {
		t.Fatalf("no %s in %s", libc, driver)
	}
	if selected != want {
		t.Errorf("go.mod selects %s %s, but modernc.org/sqlite pins %s", libc, selected, want)
	}
}
