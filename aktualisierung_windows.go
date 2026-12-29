//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

// starteInstaller startet den Installer als eigenen Prozess ohne Fenster. Unter Windows läuft er
// weiter, wenn er den Dienst des Agenten anhält.
func starteInstaller(ordner string) error {
	skript := filepath.Join(ordner, "starter.ps1")
	if err := os.WriteFile(skript, []byte(starterWindows), 0o600); err != nil {
		return err
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	c := exec.Command(filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe"),
		"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", skript)
	c.Dir = system
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP}
	if err := c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
}
