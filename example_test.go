package ccm_test

import (
	"fmt"
	"os"
	"path/filepath"

	ccm "github.com/freecomputation/theseus-ccm"
)

// Integrate a day of five-second power samples. Each scheduled slice
// loses its reply and is delivered a second time.
func ExampleResumeIf() {
	check := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	dir, err := os.MkdirTemp("", "meter-")
	check(err)
	defer os.RemoveAll(dir)

	// Twelve hours at 250 mW, then twelve at 750 mW. R1 accumulates mW.
	var code []byte
	for _, mw := range []uint16{250, 750} {
		for range 12 * 3600 / 5 {
			code = append(code, byte(ccm.Set), 0, byte(mw>>8), byte(mw),
				byte(ccm.Add), 1, 0, 0)
		}
	}
	code = append(code, byte(ccm.Halt), 0, 0, 0)
	check(os.WriteFile(filepath.Join(dir, "program"), code, 0600))
	check(ccm.Initialize(dir, [16]byte{1}))

	const budget = 1441 // odd, so slices can split a sample
	input, err := ccm.Recover(dir)
	check(err)
	jobs := 0
	for !input.Halted() {
		_, err = ccm.ResumeIf(dir, input, budget)
		check(err) // discard the result to simulate a lost reply
		if _, err = ccm.ResumeIf(dir, input, budget); err != ccm.ErrStale {
			panic("expected a stale delivery")
		}
		input, err = ccm.Recover(dir)
		check(err)
		jobs++
	}
	fmt.Println(input.Registers()[1]*5, "mJ in", jobs, "slices")
	// Output: 43200000 mJ in 24 slices
}
