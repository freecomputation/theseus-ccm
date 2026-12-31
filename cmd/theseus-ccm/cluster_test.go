package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClusterArguments(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	cfg := `{"id":"00112233445566778899aabbccddeeff","endpoint":"http://127.0.0.1:2379","node":"a","ttl_seconds":10,"budget":10}`
	for _, text := range []string{"{}", cfg + "{}", strings.Replace(cfg, "budget", "bugdet", 1), strings.Repeat("z", 16385)} {
		if e := os.WriteFile(path, []byte(text), 0600); e != nil {
			t.Fatal(e)
		}
		if code := run([]string{"cluster", "status", path}); code != 64 && code != 1 {
			t.Fatal(code)
		}
	}
	if e := os.WriteFile(path, []byte(cfg), 0600); e != nil {
		t.Fatal(e)
	}
	for _, args := range [][]string{{}, {"status"}, {"unknown", path}, {"seed", path}, {"run", path, ""}, {"snapshot", path, "extra"}} {
		if code := run(append([]string{"cluster"}, args...)); code != 64 {
			t.Fatal(args, code)
		}
	}
	if code := run([]string{"cluster", "seed", path, path, path}); code != 1 {
		t.Fatal(code)
	}
}
