//go:build windows

package main

import "syscall"

// Windows の接続の誤りは Winsock の番号（WSAE…）で返る。syscall.ECONNREFUSED などは Go が作った別の番号で、
// syscall.Errno の Is も Winsock の番号と結び付けないので、errors.Is では拾えない。番号で比べる。
const (
	wsaeNetUnreach  syscall.Errno = 10051
	wsaeConnReset   syscall.Errno = 10054
	wsaeTimedOut    syscall.Errno = 10060
	wsaeConnRefused syscall.Errno = 10061
	wsaeHostUnreach syscall.Errno = 10065
)

// transientErrno は、待てば直る見込みのある接続の errno かを返す。
func transientErrno(e syscall.Errno) bool {
	switch e {
	case wsaeConnRefused, wsaeConnReset, wsaeHostUnreach, wsaeNetUnreach, wsaeTimedOut,
		syscall.ECONNREFUSED, syscall.ECONNRESET, syscall.EHOSTUNREACH, syscall.ENETUNREACH,
		syscall.ETIMEDOUT, syscall.ENOENT:
		return true
	}
	return false
}
