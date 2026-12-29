//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// starteInstaller übergibt den Installer an systemd: Als Kind des Agenten endete er mit ihm,
// sobald er den Dienst anhält.
func starteInstaller(ordner string) error {
	skript := filepath.Join(ordner, "starter.sh")
	if err := os.WriteFile(skript, []byte(starterLinux), 0o700); err != nil {
		return err
	}
	b, err := exec.Command("systemd-run", "--quiet", "--collect", "--unit=riegel-aktualisierung",
		"--description=Riegel aktualisieren", "/bin/sh", skript).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemd-run: %w: %s", err, b)
	}
	return nil
}
