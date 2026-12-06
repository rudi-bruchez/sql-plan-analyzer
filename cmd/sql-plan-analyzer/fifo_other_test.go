//go:build !unix

package main

import "testing"

// mkfifo reports false: there are no FIFOs to make outside Unix.
func mkfifo(t *testing.T, path string) bool { return false }
