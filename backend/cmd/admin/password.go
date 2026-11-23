package main

import (
	"errors"
	"io"
	"os"
	"strings"
	"syscall"
)

func readPassword(path string) (string, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return "", errors.New("password file must be a regular owner-only file")
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return "", errors.New("password file must be a regular owner-only file")
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); !ok || stat.Uid != uint32(os.Geteuid()) {
		return "", errors.New("password file must belong to current operator")
	}
	data, err := io.ReadAll(io.LimitReader(f, 74))
	if err != nil {
		return "", errors.New("cannot read password file")
	}
	password := strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	if len(password) < 12 || len(password) > 72 || strings.ContainsAny(password, "\r\n") {
		return "", errors.New("password must be 12–72 bytes in a single line")
	}
	return password, nil
}
