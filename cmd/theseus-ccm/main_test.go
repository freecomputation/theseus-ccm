package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScheduler(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "program"), []byte{6, 0, 0, 0, 7, 0, 0, 0}, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		op, arg string
		status  int
	}{
		{"unknown", "0", 64}, {"init", "00", 64}, {"resume", "0", 64}, {"resume", "-1", 64},
		{"resume", "5", 1}, {"init", "00112233445566778899aabbccddeeff", 0},
		{"init", "00112233445566778899aabbccddeeff", 1}, {"resume", "8", 10}, {"resume", "8", 0}, {"resume", "8", 0},
	} {
		if got := run([]string{tc.op, dir, tc.arg}); got != tc.status {
			t.Fatalf("%v got %d", tc, got)
		}
	}
	if run(nil) != 64 {
		t.Fatal("missing arguments")
	}
}
