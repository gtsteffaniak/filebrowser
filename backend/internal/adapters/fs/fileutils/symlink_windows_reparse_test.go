package fileutils

import (
	"encoding/binary"
	"errors"
	"os"
	"strings"
	"syscall"
	"testing"
	"unicode/utf16"
)

func decodeUTF16LE(t *testing.T, b []byte) string {
	t.Helper()
	if len(b)%2 != 0 {
		t.Fatalf("odd UTF-16LE byte length: %d", len(b))
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i : 2*i+2])
	}
	return string(utf16.Decode(u))
}

func TestValidateWindowsSymlinkName(t *testing.T) {
	valid := []string{
		"link",
		"dir-link",
		"my.link",
		"console",
		"com10",
		"lpt10",
		"nullify",
		"测试链接",
	}
	for _, name := range valid {
		if err := validateWindowsSymlinkName(name); err != nil {
			t.Errorf("validateWindowsSymlinkName(%q) = %v, want nil", name, err)
		}
	}

	invalid := []string{
		"",
		".",
		"..",
		"a/b",
		`a\b`,
		"a:b",
		"a\x00b",
		"NUL",
		"nul",
		"NUL.txt",
		"NUL ",
		"CON",
		"prn",
		"AUX.log",
		"COM1",
		"com9",
		"LPT1",
		"lpt9.dat",
	}
	for _, name := range invalid {
		err := validateWindowsSymlinkName(name)
		if !errors.Is(err, os.ErrInvalid) {
			t.Errorf("validateWindowsSymlinkName(%q) = %v, want os.ErrInvalid", name, err)
		}
	}
}

func TestBuildWindowsSymlinkReparseBuffer(t *testing.T) {
	cases := []struct {
		name          string
		input         string
		wantSub       string
		wantPrint     string
		wantFlags     uint32
		wantSharedBuf bool
	}{
		{
			name:          "relative path with forward slashes",
			input:         "sub/dir/target",
			wantSub:       `sub\dir\target`,
			wantPrint:     `sub\dir\target`,
			wantFlags:     windowsSymlinkFlagRelative,
			wantSharedBuf: true,
		},
		{
			name:          "parent relative path",
			input:         "../outside/dir",
			wantSub:       `..\outside\dir`,
			wantPrint:     `..\outside\dir`,
			wantFlags:     windowsSymlinkFlagRelative,
			wantSharedBuf: true,
		},
		{
			name:          "root-relative path",
			input:         `/root/dir`,
			wantSub:       `\root\dir`,
			wantPrint:     `\root\dir`,
			wantFlags:     windowsSymlinkFlagRelative,
			wantSharedBuf: true,
		},
		{
			name:          "drive-letter absolute path",
			input:         `C:\Users\demo\dir`,
			wantSub:       `\??\C:\Users\demo\dir`,
			wantPrint:     `C:\Users\demo\dir`,
			wantFlags:     0,
			wantSharedBuf: false,
		},
		{
			name:          "drive-letter absolute path with forward slashes",
			input:         `D:/Projects/demo`,
			wantSub:       `\??\D:\Projects\demo`,
			wantPrint:     `D:\Projects\demo`,
			wantFlags:     0,
			wantSharedBuf: false,
		},
		{
			name:          "UNC path",
			input:         `\\server\share\dir`,
			wantSub:       `\??\UNC\server\share\dir`,
			wantPrint:     `\\server\share\dir`,
			wantFlags:     0,
			wantSharedBuf: false,
		},
		{
			name:          "extended-length drive path",
			input:         `\\?\C:\very\long\dir`,
			wantSub:       `\??\C:\very\long\dir`,
			wantPrint:     `C:\very\long\dir`,
			wantFlags:     0,
			wantSharedBuf: false,
		},
		{
			name:          "extended-length UNC path lowercase",
			input:         `\\?\unc\filesrv\public\dir`,
			wantSub:       `\??\UNC\filesrv\public\dir`,
			wantPrint:     `\\filesrv\public\dir`,
			wantFlags:     0,
			wantSharedBuf: false,
		},
		{
			name:          "extended-length volume GUID path",
			input:         `\\?\Volume{01234567-89ab-cdef-0123-456789abcdef}\dir`,
			wantSub:       `\??\Volume{01234567-89ab-cdef-0123-456789abcdef}\dir`,
			wantPrint:     `\\?\Volume{01234567-89ab-cdef-0123-456789abcdef}\dir`,
			wantFlags:     0,
			wantSharedBuf: false,
		},
		{
			name:          "already NT drive path",
			input:         `\??\C:\data\folder`,
			wantSub:       `\??\C:\data\folder`,
			wantPrint:     `C:\data\folder`,
			wantFlags:     0,
			wantSharedBuf: false,
		},
		{
			name:          "already NT UNC path",
			input:         `\??\UNC\srv\share`,
			wantSub:       `\??\UNC\srv\share`,
			wantPrint:     `\\srv\share`,
			wantFlags:     0,
			wantSharedBuf: false,
		},
		{
			name:          "device namespace path",
			input:         `\\.\C:\folder`,
			wantSub:       `\??\C:\folder`,
			wantPrint:     `\\.\C:\folder`,
			wantFlags:     0,
			wantSharedBuf: false,
		},
		{
			name:          "unicode and surrogate pair target",
			input:         `C:\目录\📁\sub`,
			wantSub:       `\??\C:\目录\📁\sub`,
			wantPrint:     `C:\目录\📁\sub`,
			wantFlags:     0,
			wantSharedBuf: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			buf, err := buildWindowsSymlinkReparseBuffer(tc.input)
			if err != nil {
				t.Fatalf("buildWindowsSymlinkReparseBuffer(%q): %v", tc.input, err)
			}
			if len(buf) < windowsSymlinkReparseHeaderSize {
				t.Fatalf("buffer too short: %d", len(buf))
			}

			reparseTag := binary.LittleEndian.Uint32(buf[0:4])
			reparseDataLen := binary.LittleEndian.Uint16(buf[4:6])
			reserved := binary.LittleEndian.Uint16(buf[6:8])
			subOff := binary.LittleEndian.Uint16(buf[8:10])
			subLen := binary.LittleEndian.Uint16(buf[10:12])
			printOff := binary.LittleEndian.Uint16(buf[12:14])
			printLen := binary.LittleEndian.Uint16(buf[14:16])
			flags := binary.LittleEndian.Uint32(buf[16:20])
			pathBuf := buf[windowsSymlinkReparseHeaderSize:]

			if reparseTag != windowsIOReparseTagSymlink {
				t.Errorf("ReparseTag = %#x, want %#x", reparseTag, windowsIOReparseTagSymlink)
			}
			if int(reparseDataLen) != len(buf)-windowsReparseHeaderSize {
				t.Errorf("ReparseDataLength = %d, want %d", reparseDataLen, len(buf)-windowsReparseHeaderSize)
			}
			if reserved != 0 {
				t.Errorf("Reserved = %d, want 0", reserved)
			}
			if flags != tc.wantFlags {
				t.Errorf("Flags = %#x, want %#x", flags, tc.wantFlags)
			}

			if tc.wantSharedBuf {
				if subOff != 0 || printOff != 0 || subLen != printLen {
					t.Errorf("expected shared path buffer, got sub=(%d,%d) print=(%d,%d)", subOff, subLen, printOff, printLen)
				}
				if len(pathBuf) != int(subLen) {
					t.Errorf("PathBuffer len = %d, want %d", len(pathBuf), subLen)
				}
			} else {
				if subOff != 0 || printOff != subLen {
					t.Errorf("unexpected offsets: sub=(%d,%d) print=(%d,%d)", subOff, subLen, printOff, printLen)
				}
				if len(pathBuf) != int(subLen)+int(printLen) {
					t.Errorf("PathBuffer len = %d, want %d", len(pathBuf), int(subLen)+int(printLen))
				}
			}

			gotSub := decodeUTF16LE(t, pathBuf[subOff:subOff+subLen])
			gotPrint := decodeUTF16LE(t, pathBuf[printOff:printOff+printLen])
			if gotSub != tc.wantSub {
				t.Errorf("SubstituteName = %q, want %q", gotSub, tc.wantSub)
			}
			if gotPrint != tc.wantPrint {
				t.Errorf("PrintName = %q, want %q", gotPrint, tc.wantPrint)
			}
		})
	}
}

func TestBuildWindowsSymlinkReparseBuffer_Errors(t *testing.T) {
	invalidTargets := []struct {
		name    string
		target  string
		wantErr error
	}{
		{"empty", "", syscall.EINVAL},
		{"embedded NUL", "sub\x00dir", syscall.EINVAL},
		{"bare NT prefix", `\??\`, syscall.EINVAL},
		{"bare NT UNC prefix", `\??\UNC\`, syscall.EINVAL},
		{"bare extended prefix", `\\?\`, syscall.EINVAL},
		{"bare extended UNC prefix", `\\?\UNC\`, syscall.EINVAL},
		{"bare device prefix", `\\.\`, syscall.EINVAL},
		{"bare UNC prefix", `\\`, syscall.EINVAL},
		{"exceeds max reparse buffer", `C:\` + strings.Repeat("a", 5000), syscall.ENAMETOOLONG},
	}

	for _, tc := range invalidTargets {
		t.Run(tc.name, func(t *testing.T) {
			buf, err := buildWindowsSymlinkReparseBuffer(tc.target)
			if err == nil {
				t.Fatalf("buildWindowsSymlinkReparseBuffer(%q) succeeded with len=%d, want error %v", tc.target, len(buf), tc.wantErr)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("buildWindowsSymlinkReparseBuffer(%q) error = %v, want %v", tc.target, err, tc.wantErr)
			}
		})
	}
}
