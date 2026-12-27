//go:build !linux

package diskspace

// Of does not know here.
func Of(dir string) *Space { return nil }
