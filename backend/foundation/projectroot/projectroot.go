// Package projectroot finds the folder the application reads its files from at run time: the
// definitions (backend/definitions) and the translations.
package projectroot

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
)

var (
	mu  sync.RWMutex
	set string
)

// Find is the folder given with Set, else the nearest folder with a go.mod, from the working
// directory up (the release image has go.mod as the marker too)
func Find() (string, error) {
	mu.RLock()
	dir := set
	mu.RUnlock()
	if dir != "" {
		return dir, nil
	}
	return Nearest()
}

// Nearest is the nearest folder with a go.mod, from the working directory up
func Nearest() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		_, err := os.Stat(filepath.Join(dir, "go.mod"))
		if err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("project root not found (no go.mod)")
		}
		dir = parent
	}
}

// Set gives the folder instead of searching for it ("" searches again). An extension app's
// tests run in the app's folder, which has a go.mod of its own: backend/apptest sets the base
// application's. It must be set before the files are read, which happens once.
func Set(dir string) {
	mu.Lock()
	defer mu.Unlock()
	set = dir
}
