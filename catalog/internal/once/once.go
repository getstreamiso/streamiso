// Package once keeps what is slow to read, such as a disc's titles, reading each key one time however many ask for it
// together. A key being read holds only those who ask for that key: a slow disc does not stop the others.
package once

import "sync"

// Cache holds the values read, by key. The zero value is ready to use.
type Cache[T any] struct {
	mu   sync.Mutex
	kept map[string]*entry[T]
}

type entry[T any] struct {
	mu    sync.Mutex
	done  bool
	value T
}

// Get is the value of a key, read with read the first time. An error is not kept: the next to ask reads again.
func (c *Cache[T]) Get(key string, read func() (T, error)) (T, error) {
	c.mu.Lock()
	if c.kept == nil {
		c.kept = map[string]*entry[T]{}
	}
	e := c.kept[key]
	if e == nil {
		e = &entry[T]{}
		c.kept[key] = e
	}
	c.mu.Unlock()

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.done {
		return e.value, nil
	}
	v, err := read()
	if err != nil {
		return v, err
	}
	e.value, e.done = v, true
	return v, nil
}
