package ccm

import (
	"os"
	"syscall"
)

func acquire(path string) (*os.File, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	// A zero sharing mask excludes other openers until this handle closes.
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), path), nil
}

// Go does not expose a portable directory flush on Windows. The file itself
// is flushed before replacement. No Windows power-loss guarantee is made.
func syncDir(string) error { return nil }
