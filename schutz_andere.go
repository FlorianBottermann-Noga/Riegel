//go:build !windows

package main

import "os"

func schuetzeOrdner(path string) error {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return err
	}
	return os.Chmod(path, 0o700)
}
