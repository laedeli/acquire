package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// A MEDIA_VOLUMES that can't be used stops the start, before anything else is
// read or done (L.C41). The service is started as a process of its own.
func TestABadTableOfVolumesStopsTheStart_L_C41(t *testing.T) {
	if os.Getenv("ACQUIRE_TEST_START") == "1" {
		main()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestABadTableOfVolumesStopsTheStart_L_C41$")
	// A database nothing answers for: a start that went on would end there.
	cmd.Env = append(os.Environ(), "ACQUIRE_TEST_START=1", "MEDIA_VOLUMES=media",
		"PG_URL=postgres://127.0.0.1:1/none?connect_timeout=1")
	out, err := cmd.CombinedOutput()
	if said := string(out); err == nil || !strings.Contains(said, "MEDIA_VOLUMES") || strings.Contains(said, "acquire: store:") {
		t.Errorf("the start: %v\n%s", err, said)
	}
}
