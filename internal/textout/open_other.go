//go:build !unix

package textout

// openFlags are added to the flags of OpenIn; none outside Unix, where a
// FIFO cannot stand in a folder.
const openFlags = 0
