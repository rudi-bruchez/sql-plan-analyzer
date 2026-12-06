//go:build unix

package textout

import "syscall"

// openFlags are added to the flags of OpenIn: O_NONBLOCK, so that a FIFO
// swapped in for a plan file does not block the open until a writer comes.
const openFlags = syscall.O_NONBLOCK
