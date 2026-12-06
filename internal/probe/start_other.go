//go:build !linux

package probe

import "os/exec"

// start starts the child. Outside Linux no kernel signal ties the child to
// the tool: Stop kills the children in flight when the tool stops, and a
// child whose tool died otherwise ends by its own timer.
func start(cmd *exec.Cmd) error {
	return cmd.Start()
}
