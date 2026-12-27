//go:build !unix

package main

import (
	"log"
	"os"
)

// startAgain ends the catalog with code 3: here it cannot run itself anew, so whatever started it (a service's
// restart rule) starts it again.
func startAgain() {
	log.Printf("Stopped to restore a backup: start the catalog again")
	os.Exit(3)
}
