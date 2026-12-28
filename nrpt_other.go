//go:build !windows

package main

import "errors"

// WendeNRPTAn gibt es nur unter Windows (Namensauflösungsrichtlinie des DNS-Clients).
func WendeNRPTAn(namensraeume []string, server string) error {
	return errors.New("Namensauflösungsregeln (NRPT) gibt es nur unter Windows")
}
