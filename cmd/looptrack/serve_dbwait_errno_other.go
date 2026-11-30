//go:build !windows

package main

import "syscall"

// transientErrno は、待てば直る見込みのある接続の errno かを返す。
func transientErrno(e syscall.Errno) bool {
	switch e {
	case syscall.ECONNREFUSED, syscall.ECONNRESET, syscall.EHOSTUNREACH, syscall.ENETUNREACH,
		syscall.ETIMEDOUT, syscall.ENOENT:
		return true
	}
	return false
}
