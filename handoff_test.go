package ccm

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

// Captured across Linux/amd64 and NetBSD/amd64 QEMU guests. Kept here
// so every native runner must read and continue the same byte sequence.
const (
	linux777   = "5443434d303030319934d13ae2a6f4bfe3952fccbb20e91de5d4abd017cc4bdf12214e26b403f2b300112233445566778899aabbccddeeff0000000000000309000000050000000000000000000003260000000000000001000000000002acaf00000000000162e7cc949263810106bf19a30f9047bc8529622629bc21456e75c6263f29a5ca6610"
	netbsd2156 = "5443434d303030319934d13ae2a6f4bfe3952fccbb20e91de5d4abd017cc4bdf12214e26b403f2b300112233445566778899aabbccddeeff000000000000086c000000040000000000000000000001ce00000000000000010000000000060319000000000004da1e56e8b6b61dfe4424268b97bc3e101d3cc7dd376c2c5737066afff511505cc69c"
	final4003  = "5443434d303030319934d13ae2a6f4bfe3952fccbb20e91de5d4abd017cc4bdf12214e26b403f2b300112233445566778899aabbccddeeff0000000000000fa3000000060000000100000000000000000000000000000001000000000007a31400000000000328f07bfa3a9297e215fe6c66dfe9efb11567f557c146ef2af936c490dc89f783202a"
)

func TestGuestHandoff(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	for k, v := range map[string][]byte{"state": unhex(t, linux777), "program": trial} {
		if err := os.WriteFile(filepath.Join(dir, k), v, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		n    uint64
		want string
	}{{1379, netbsd2156}, {5000, final4003}} {
		if _, err := Resume(dir, tc.n); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(state)
		if err != nil || !bytes.Equal(b, unhex(t, tc.want)) {
			t.Fatalf("wrong checkpoint after budget %d: %v %x", tc.n, err, b)
		}
	}
}

func unhex(t *testing.T, s string) []byte {
	b, e := hex.DecodeString(s)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
