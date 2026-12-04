//go:build unix

package git

import "golang.org/x/sys/unix"

const copySourceOpenFlags = unix.O_NONBLOCK
