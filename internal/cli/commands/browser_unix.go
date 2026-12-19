//go:build !windows

package commands

import (
	"fmt"
	"os/exec"
	"runtime"
)

func openBrowser(url string) error {
	command := ""
	switch runtime.GOOS {
	case "darwin":
		command = "open"
	case "linux":
		command = "xdg-open"
	default:
		return fmt.Errorf("opening a browser is not supported on %s", runtime.GOOS)
	}
	cmd := exec.Command(command, url)
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}
