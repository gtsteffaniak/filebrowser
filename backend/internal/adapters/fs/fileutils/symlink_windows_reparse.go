package fileutils

import (
	"encoding/binary"
	"os"
	"strings"
	"syscall"
	"unicode/utf16"
)

const (
	windowsIOReparseTagSymlink      uint32 = 0xA000000C
	windowsSymlinkFlagRelative      uint32 = 0x00000001
	windowsReparseHeaderSize               = 8
	windowsSymlinkReparseHeaderSize        = 20
	windowsMaxReparseDataBufferSize        = 16 * 1024
)

// validateWindowsSymlinkName ensures name is a single safe path component for
// handle-relative NT symlink creation (no path separators, traversal, NUL, or
// reserved DOS device names).
func validateWindowsSymlinkName(name string) error {
	if name == "" || name == "." || name == ".." {
		return os.ErrInvalid
	}
	if strings.ContainsAny(name, "/\\:\x00") {
		return os.ErrInvalid
	}
	if isWindowsReservedDeviceName(name) {
		return os.ErrInvalid
	}
	return nil
}

func isWindowsReservedDeviceName(name string) bool {
	base := name
	if dot := strings.IndexByte(base, '.'); dot >= 0 {
		base = base[:dot]
	}
	base = strings.TrimRight(base, " ")
	switch len(base) {
	case 3:
		return strings.EqualFold(base, "CON") ||
			strings.EqualFold(base, "PRN") ||
			strings.EqualFold(base, "AUX") ||
			strings.EqualFold(base, "NUL")
	case 4:
		if strings.EqualFold(base[:3], "COM") || strings.EqualFold(base[:3], "LPT") {
			c := base[3]
			return c >= '0' && c <= '9'
		}
	}
	return false
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func isWindowsDrivePrefix(s string) bool {
	return len(s) >= 2 && isASCIIAlpha(s[0]) && s[1] == ':'
}

// normalizeWindowsSymlinkTarget converts a symlink target into the SubstituteName,
// PrintName, and relative flag required by a Windows IO_REPARSE_TAG_SYMLINK
// REPARSE_DATA_BUFFER.
func normalizeWindowsSymlinkTarget(linkTarget string) (substituteName, printName string, isRelative bool, err error) {
	if linkTarget == "" || strings.IndexByte(linkTarget, 0) >= 0 {
		return "", "", false, syscall.EINVAL
	}

	// Windows treats / and \ as equivalent in most APIs, but symlink targets
	// must use backslashes.
	target := strings.ReplaceAll(linkTarget, "/", `\`)

	switch {
	case strings.HasPrefix(target, `\??\`):
		rest := target[4:]
		if rest == "" {
			return "", "", false, syscall.EINVAL
		}
		if len(rest) >= 4 && strings.EqualFold(rest[:4], `UNC\`) {
			if len(rest) == 4 {
				return "", "", false, syscall.EINVAL
			}
			return `\??\UNC\` + rest[4:], `\\` + rest[4:], false, nil
		}
		if isWindowsDrivePrefix(rest) {
			return target, rest, false, nil
		}
		return target, target, false, nil

	case strings.HasPrefix(target, `\\?\`):
		rest := target[4:]
		if rest == "" {
			return "", "", false, syscall.EINVAL
		}
		if len(rest) >= 4 && strings.EqualFold(rest[:4], `UNC\`) {
			if len(rest) == 4 {
				return "", "", false, syscall.EINVAL
			}
			return `\??\UNC\` + rest[4:], `\\` + rest[4:], false, nil
		}
		if isWindowsDrivePrefix(rest) {
			return `\??\` + rest, rest, false, nil
		}
		return `\??\` + rest, target, false, nil

	case strings.HasPrefix(target, `\\.\`):
		rest := target[4:]
		if rest == "" {
			return "", "", false, syscall.EINVAL
		}
		return `\??\` + rest, target, false, nil

	case strings.HasPrefix(target, `\\`):
		rest := target[2:]
		if rest == "" {
			return "", "", false, syscall.EINVAL
		}
		return `\??\UNC\` + rest, target, false, nil

	case isWindowsDrivePrefix(target):
		return `\??\` + target, target, false, nil

	default:
		return target, target, true, nil
	}
}

// buildWindowsSymlinkReparseBuffer constructs the binary REPARSE_DATA_BUFFER
// payload for FSCTL_SET_REPARSE_POINT with IO_REPARSE_TAG_SYMLINK.
//
// Layout (little-endian, per MS-FSCC 2.1.2.4 / NTIFS _REPARSE_DATA_BUFFER):
//
//	[0:4]   ReparseTag           (uint32 = 0xA000000C)
//	[4:6]   ReparseDataLength    (uint16 = total bytes after 8-byte header)
//	[6:8]   Reserved             (uint16 = 0)
//	[8:10]  SubstituteNameOffset (uint16, byte offset in PathBuffer)
//	[10:12] SubstituteNameLength (uint16, byte length without NUL)
//	[12:14] PrintNameOffset      (uint16, byte offset in PathBuffer)
//	[14:16] PrintNameLength      (uint16, byte length without NUL)
//	[16:20] Flags                (uint32 = 0 or SYMLINK_FLAG_RELATIVE)
//	[20:]   PathBuffer           (UTF-16LE encoded names)
func buildWindowsSymlinkReparseBuffer(linkTarget string) ([]byte, error) {
	substituteName, printName, isRelative, err := normalizeWindowsSymlinkTarget(linkTarget)
	if err != nil {
		return nil, err
	}

	subU16 := utf16.Encode([]rune(substituteName))
	subByteLen := len(subU16) * 2

	var printU16 []uint16
	var printOff int
	var printByteLen int
	var pathBufLen int

	if substituteName == printName {
		printOff = 0
		printByteLen = subByteLen
		pathBufLen = subByteLen
	} else {
		printU16 = utf16.Encode([]rune(printName))
		printOff = subByteLen
		printByteLen = len(printU16) * 2
		pathBufLen = subByteLen + printByteLen
	}

	totalLen := windowsSymlinkReparseHeaderSize + pathBufLen
	if totalLen > windowsMaxReparseDataBufferSize {
		return nil, syscall.ENAMETOOLONG
	}

	buf := make([]byte, totalLen)
	binary.LittleEndian.PutUint32(buf[0:4], windowsIOReparseTagSymlink)
	binary.LittleEndian.PutUint16(buf[4:6], uint16(totalLen-windowsReparseHeaderSize))
	binary.LittleEndian.PutUint16(buf[6:8], 0)
	binary.LittleEndian.PutUint16(buf[8:10], 0)
	binary.LittleEndian.PutUint16(buf[10:12], uint16(subByteLen))
	binary.LittleEndian.PutUint16(buf[12:14], uint16(printOff))
	binary.LittleEndian.PutUint16(buf[14:16], uint16(printByteLen))
	if isRelative {
		binary.LittleEndian.PutUint32(buf[16:20], windowsSymlinkFlagRelative)
	}

	offset := windowsSymlinkReparseHeaderSize
	for _, u := range subU16 {
		binary.LittleEndian.PutUint16(buf[offset:offset+2], u)
		offset += 2
	}
	for _, u := range printU16 {
		binary.LittleEndian.PutUint16(buf[offset:offset+2], u)
		offset += 2
	}

	return buf, nil
}
