//go:build unix

package main

import (
	"log"
	"os"
	"syscall"
)

// startAgain runs the catalog anew in this process (the same PID, so a container or a service sees no exit).
func startAgain() {
	exe, err := os.Executable()
	if err == nil {
		err = syscall.Exec(exe, os.Args, os.Environ())
	}
	log.Printf("Could not start again (%v): start the catalog by hand", err)
	os.Exit(3)
}
