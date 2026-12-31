package ccm

import (
	"bytes"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Keep the Linux and NetBSD captures available to hosts in other languages.
// Embedding them lets the test binary run on a guest without a checkout.
//
//go:embed testdata/handoff.json
var handoff []byte

func TestGuestHandoff(t *testing.T) {
	var v struct {
		Program, ID string
		Slices      []struct {
			Budget     uint64
			Checkpoint string
		}
	}
	if err := json.Unmarshal(handoff, &v); err != nil {
		t.Fatal(err)
	}
	code, id := unhex(t, v.Program), unhex(t, v.ID)
	if !bytes.Equal(code, trial) || len(id) != 16 || len(v.Slices) != 3 {
		t.Fatal("incomplete handoff fixture")
	}
	p := must(t, code)
	input := p.Start([16]byte(id)).Snapshot()
	for _, tc := range v.Slices {
		// Only program and state cross the boundary between directories.
		dir := t.TempDir()
		for name, data := range map[string][]byte{"state": input[:], "program": code} {
			if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := Resume(dir, tc.Budget); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(dir, "state"))
		if err != nil || len(got) != StateSize || !bytes.Equal(got, unhex(t, tc.Checkpoint)) {
			t.Fatalf("wrong checkpoint after budget %d: %v %x", tc.Budget, err, got)
		}
		input = [StateSize]byte(got)
	}
}

func unhex(t *testing.T, s string) []byte {
	b, e := hex.DecodeString(s)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
