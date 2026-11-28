package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"
)

// Terminal handling of the CLI (Linux, as the rest of the binary).

func termios(fd uintptr) (syscall.Termios, error) {
	var t syscall.Termios
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TCGETS, uintptr(unsafe.Pointer(&t))); e != 0 {
		return t, e
	}
	return t, nil
}

func setTermios(fd uintptr, t *syscall.Termios) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TCSETS, uintptr(unsafe.Pointer(t))); e != 0 {
		return e
	}
	return nil
}

func isTerminal(f *os.File) bool {
	_, err := termios(f.Fd())
	return err == nil
}

// readHiddenLine reads one line from a terminal with echo turned off.
func readHiddenLine(f *os.File) (string, error) {
	fd := f.Fd()
	old, err := termios(fd)
	if err != nil {
		return "", err
	}
	quiet := old
	quiet.Lflag &^= syscall.ECHO
	quiet.Lflag |= syscall.ICANON | syscall.ISIG
	quiet.Iflag |= syscall.ICRNL
	if err := setTermios(fd, &quiet); err != nil {
		return "", err
	}
	defer setTermios(fd, &old)
	return readLine(f, 8192)
}

// runEditor opens path in $VISUAL or $EDITOR (default vi) on the terminal.
func runEditor(ctx context.Context, getenv func(string) string, path string) error {
	editor := strings.Fields(getenv("VISUAL"))
	if len(editor) == 0 {
		editor = strings.Fields(getenv("EDITOR"))
	}
	if len(editor) == 0 {
		editor = []string{"vi"}
	}
	cmd := exec.CommandContext(ctx, editor[0], append(editor[1:], path)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return errors.New("the editor " + editor[0] + " failed: " + err.Error())
	}
	return nil
}
