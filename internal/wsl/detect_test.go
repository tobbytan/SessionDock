//go:build windows

package wsl

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

func utf16LE(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 0, len(u)*2)
	for _, c := range u {
		b = append(b, byte(c), byte(c>>8))
	}
	return b
}

func TestParseFirstDistro(t *testing.T) {
	cases := []struct {
		name string
		out  []byte
		want string
	}{
		{"utf16 ubuntu", utf16LE("Ubuntu\r\n"), "Ubuntu"},
		{"utf16 with docker first", utf16LE("docker-desktop\r\nUbuntu-24.04\r\n"), "Ubuntu-24.04"},
		{"utf8", []byte("Debian\n"), "Debian"},
		{"empty", nil, ""},
		{"no distros message", utf16LE("Windows Subsystem for Linux has no installed distributions.\r\n"), ""},
		{"wsl not installed message", utf16LE("Windows Subsystem for Linux is not installed.\r\n"), ""},
		{"blank lines", utf16LE("\r\n\r\nUbuntu\r\n"), "Ubuntu"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseFirstDistro(tc.out); got != tc.want {
				t.Errorf("parseFirstDistro() = %q, want %q", got, tc.want)
			}
		})
	}
	var _ = binary.LittleEndian
}
