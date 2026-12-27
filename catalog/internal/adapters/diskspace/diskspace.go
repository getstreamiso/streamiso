// Package diskspace tells how much room a folder's disk has, where the system says (Linux); elsewhere it does not know.
package diskspace

// Space is a disk's free and total bytes.
type Space struct {
	Free  uint64 `json:"free"`
	Total uint64 `json:"total"`
}
