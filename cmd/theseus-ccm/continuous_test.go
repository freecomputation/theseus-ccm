package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestContinuous(t *testing.T) {
	d := t.TempDir()
	if e := os.WriteFile(filepath.Join(d, "program"), []byte{6, 0, 0, 0, 7, 0, 0, 0}, 0600); e != nil {
		t.Fatal(e)
	}
	hosts := filepath.Join(d, "hosts")
	if e := os.WriteFile(hosts, []byte("# inventory\r\nlocal\r\n"), 0600); e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		argv   []string
		status int
	}{
		{[]string{"init", d, "00112233445566778899aabbccddeeff"}, 0},
		{[]string{"run", d, "0"}, 64}, {[]string{"run", d, "10000001"}, 64},
		{[]string{"run", d, "10", hosts}, 0}, {[]string{"recover", d}, 0},
		{[]string{"run", d, "1"}, 0},
	} {
		if got := run(tc.argv); got != tc.status {
			t.Fatal(tc, got)
		}
	}
}
