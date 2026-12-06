package server

import (
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
)

// startProcess starts a launcher without waiting for it; tests replace it to
// record the name and arguments without starting anything. The launcher is
// reaped in the background so an exited one is not left a zombie.
var startProcess = func(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// OpenBrowser asks the desktop to open url in the default browser and
// reports the command it used. A failure is for the caller to print, not a
// reason to stop: a machine without a desktop still gets the printed URL.
// The URL holds the per-run token, and the arguments of a process are
// readable by every account of the machine. The launcher is therefore given
// the path of a page that redirects to the URL, written in a private
// directory (0700) with mode 0600, and no argument holds the token.
// cleanup removes the directory; the caller runs it at shutdown, not on a
// timer, because a browser may start late. It is never nil and may be called
// twice.
func OpenBrowser(url string) (name string, cleanup func(), err error) {
	dir, err := os.MkdirTemp("", "sql-plan-analyzer-")
	if err != nil {
		return "", func() {}, err
	}
	var once sync.Once
	cleanup = func() { once.Do(func() { _ = os.RemoveAll(dir) }) }
	u := html.EscapeString(url)
	page := "<!doctype html><meta http-equiv=\"refresh\" content=\"0; url=" + u + "\"><a href=\"" + u + "\">Open sql-plan-analyzer</a>"
	path := filepath.Join(dir, "open.html")
	if err := os.WriteFile(path, []byte(page), 0o600); err != nil {
		cleanup()
		return "", func() {}, err
	}
	name, args := browserCommand(path)
	if err := startProcess(name, args...); err != nil {
		cleanup()
		return name, func() {}, err
	}
	return name, cleanup, nil
}

// browserCommand returns the launcher of the platform, given the page to
// open. Windows goes through rundll32, not cmd: Go quotes an argument only
// when it holds a space, and cmd would split an unquoted path at & or ^.
func browserCommand(target string) (string, []string) {
	switch runtime.GOOS {
	case "darwin":
		return "open", []string{target}
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler", target}
	default:
		return "xdg-open", []string{target}
	}
}
