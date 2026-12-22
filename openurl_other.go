//go:build !windows

package main

import (
	"fmt"
	"os/exec"
	"runtime"
)

func openExternalURL(target string) error {
	cmdName := "xdg-open"
	if runtime.GOOS == "darwin" {
		cmdName = "open"
	}
	cmd := exec.Command(cmdName, target)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%s: %w", cmdName, err)
	}
	go func() {
		_ = cmd.Wait()
	}()
	return nil
}
