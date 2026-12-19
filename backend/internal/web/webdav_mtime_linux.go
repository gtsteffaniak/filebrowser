//go:build linux

package web

import (
	"os"
	"time"

	"golang.org/x/sys/unix"
)

func webDAVProppatchOpenFlags(flag int) int {
	return flag&^os.O_RDWR | os.O_RDONLY
}

func webDAVFileMtimeRepresentable(value time.Time) bool {
	nanoseconds, ok := webDAVUnixNano(value)
	if !ok {
		return false
	}
	timespec := unix.NsecToTimespec(nanoseconds)
	seconds, subsecond := timespec.Unix()
	return seconds == value.Unix() && subsecond == int64(value.Nanosecond())
}

func setWebDAVFileMtime(file *os.File, value time.Time) error {
	if !webDAVFileMtimeRepresentable(value) {
		return unix.EOVERFLOW
	}
	nanoseconds, _ := webDAVUnixNano(value)
	times := []unix.Timespec{
		{Nsec: unix.UTIME_OMIT},
		unix.NsecToTimespec(nanoseconds),
	}
	return unix.UtimesNanoAt(int(file.Fd()), "", times, unix.AT_EMPTY_PATH)
}

func webDAVFileAccessTime(info os.FileInfo) (time.Time, bool) {
	stat, ok := info.Sys().(*unix.Stat_t)
	if !ok {
		return time.Time{}, false
	}
	return time.Unix(int64(stat.Atim.Sec), int64(stat.Atim.Nsec)), true
}
