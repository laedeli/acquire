package sitedef

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestCorpus reads every definition in the folder SITEDEF_CORPUS names — a
// copy of the community's collection, say — and reports which the engine
// can run, which it reads but does not run and why, and which it cannot
// read. It asks no site. Skipped without the variable.
func TestCorpus(t *testing.T) {
	dir := os.Getenv("SITEDEF_CORPUS")
	if dir == "" {
		t.Skip("SITEDEF_CORPUS not set")
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.yml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no definitions in %s", dir)
	}
	runs, invalid := 0, 0
	reasons := map[string]int{}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		d, err := Parse(data)
		if err != nil {
			invalid++
			t.Logf("unreadable %s: %v", filepath.Base(f), err)
			continue
		}
		if d.CannotRun() == "" {
			runs++
			continue
		}
		for _, r := range d.Reasons() {
			key := r
			if i := strings.Index(key, ": "); i > 0 && strings.HasPrefix(key, "line ") {
				key = key[i+2:]
			}
			reasons[clip(key, 110)]++
		}
		t.Logf("cannot run %s: %s", filepath.Base(f), d.CannotRun())
	}
	keys := make([]string, 0, len(reasons))
	for k := range reasons {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return reasons[keys[i]] > reasons[keys[j]] })
	for _, k := range keys {
		t.Logf("%4d × %s", reasons[k], k)
	}
	t.Logf("%d definitions: %d run, %d read but not run, %d unreadable", len(files), runs, len(files)-runs-invalid, invalid)
}
