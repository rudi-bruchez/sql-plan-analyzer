package server

import (
	"os/exec"
	"runtime"
)

// OpenBrowser asks the desktop to open url in the default browser and
// reports the command it used. A failure is for the caller to print, not a
// reason to stop: a machine without a desktop still gets the printed URL.
// The URL holds the per-run token, so it reaches the argument list of a
// child process; that is the exposure it already has from being printed.
func OpenBrowser(url string) (string, error) {
	name, args := browserCommand(url)
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return name, err
	}
	// Reaped in the background so an exited browser is not left a zombie.
	go func() { _ = cmd.Wait() }()
	return name, nil
}

// browserCommand returns the launcher of the platform. Windows' start takes
// an empty title first, or a quoted URL is read as the title.
func browserCommand(url string) (string, []string) {
	switch runtime.GOOS {
	case "darwin":
		return "open", []string{url}
	case "windows":
		return "cmd", []string{"/c", "start", "", url}
	default:
		return "xdg-open", []string{url}
	}
}
