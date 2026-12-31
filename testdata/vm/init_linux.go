// Disposable Linux initramfs only. This program is never linked into the worker.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

func check(e error) {
	if e != nil {
		panic(e)
	}
}
func command(status int, cmd string, args ...string) {
	c := exec.Command(cmd, args...)
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	err := c.Run()
	var x *exec.ExitError
	if err != nil && !errors.As(err, &x) {
		panic(err)
	}
	if c.ProcessState.ExitCode() != status {
		panic(fmt.Sprintf("%s: %v expected %d", cmd, err, status))
	}
}

func main() {
	if os.Getpid() != 1 {
		panic("requires isolated guest PID 1")
	}
	check(syscall.Mount("proc", "/proc", "proc", 0, ""))
	check(syscall.Mount("devtmpfs", "/dev", "devtmpfs", 0, ""))
	check(os.Setenv("TMPDIR", "/tmp"))
	command(0, "/tests", "-test.v")
	command(0, "/scheduler-tests", "-test.v")
	if _, err := os.Stat("/run/state"); os.IsNotExist(err) {
		command(0, "/worker", "init", "/run", "00112233445566778899aabbccddeeff")
		command(10, "/worker", "resume", "/run", "777")
	} else {
		command(0, "/worker", "resume", "/run", "5000")
		command(0, "/worker", "resume", "/run", "1")
	}
	data, e := os.ReadFile("/run/state")
	check(e)
	fmt.Printf("CCM-SNAPSHOT=%x\n", data)
	check(syscall.Reboot(syscall.LINUX_REBOOT_CMD_POWER_OFF))
}
