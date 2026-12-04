package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"agentflow/internal/runner"
	"golang.org/x/sys/windows"
)

// Only the installer opts in. The control request supplies no command, URL or path.
func configureInstalledUpdate(cfg *runner.Config) {
	if os.Getenv("AGENTFLOW_WINDOWS_WEB_UPDATE") != "1" || !filepath.IsAbs(cfg.StatePath) {
		return
	}
	dir := filepath.Dir(cfg.StatePath)
	binary, err := os.Executable()
	if err != nil || !strings.EqualFold(filepath.Dir(filepath.Dir(filepath.Dir(binary))), dir) ||
		!strings.EqualFold(filepath.Base(filepath.Dir(filepath.Dir(binary))), "bin") {
		return
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return
	}
	cfg.InstalledUpdate = func(ctx context.Context) error {
		cmd := exec.CommandContext(ctx, filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe"),
			"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", filepath.Join(dir, "install.ps1"),
			"-InstallDirectory", dir, "-ServerUrl", cfg.ServerURL, "-Update", "-ExpectedRunnerPID", strconv.Itoa(os.Getpid()))
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		return cmd.Run()
	}
}

// restartRunner fails closed because Windows Runner upgrades require a stopped process.
func restartRunner(_ string) error {
	return errors.New("automatic Runner restart is unsupported on Windows; stop the Runner before replacing its binaries")
}
