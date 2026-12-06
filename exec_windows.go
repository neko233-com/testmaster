//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

// hideConsole keeps adb's console window out of the GUI session.
func hideConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW
	}
}
