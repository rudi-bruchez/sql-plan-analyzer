package probe

import (
	"os/exec"
	"runtime"
	"syscall"
)

// start starts the child with the kernel told to kill it when the thread
// that started it exits: the tool dying without calling Stop (a crash, a
// SIGKILL, the memory ceiling's exit) then takes the child with it. The
// signal is tied to the starting thread, so the goroutine holds its thread
// for the Start call; Go keeps an unlocked thread alive until the process
// ends.
func start(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	return cmd.Start()
}
