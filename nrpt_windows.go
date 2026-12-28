//go:build windows

package main

import (
	"context"
	_ "embed"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

//go:embed nrpt_apply.ps1
var nrptScript string

// WendeNRPTAn ersetzt die eigene Windows-Namensauflösungsregel (NRPT): Die genannten
// Namensräume werden an den DNS-Server unter server geschickt. Leere Liste = Regel entfernen.
func WendeNRPTAn(namensraeume []string, server string) error {
	ip := net.ParseIP(server)
	if ip == nil || !ip.IsLoopback() {
		return errors.New("NRPT-Ziel muss eine Loopback-Adresse sein")
	}
	skript := strings.ReplaceAll(nrptScript, "__TARGET__", ip.String())
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	ps := filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ps, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", skript)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Stdin = strings.NewReader(strings.Join(namensraeume, "\n"))
	if err := cmd.Run(); err != nil {
		return errors.New("Windows konnte die eigene Namensauflösungsregel nicht bestätigen")
	}
	return nil
}
