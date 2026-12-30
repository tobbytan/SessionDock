//go:build !windows

package wsl

import "fmt"

// DetectDistro is only meaningful on Windows hosts.
func DetectDistro() string { return "" }

// Available is always false on non-Windows hosts.
func Available() bool { return false }

func Scan() (Result, error) {
	return Result{Warnings: []string{}}, fmt.Errorf("当前平台不支持 WSL 同步")
}
