//go:build linux

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"unsafe"

	"github.com/rs/zerolog/log"
	"golang.org/x/sys/unix"
)

// watchRequests watches dir for new files with inotify (design 2.1.5). Each
// observed CREATE/MOVED_TO event is handed to agent.handleRequest. The
// skeleton's handleRequest returns errNotImplemented; PR 4 fills it in.
func watchRequests(ctx context.Context, dir string, a *agent) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC)
	if err != nil {
		return err
	}
	var once sync.Once
	closeFD := func() { once.Do(func() { _ = unix.Close(fd) }) }
	defer closeFD()
	if _, err := unix.InotifyAddWatch(fd, dir, unix.IN_CREATE|unix.IN_MOVED_TO); err != nil {
		return err
	}
	go func() { <-ctx.Done(); closeFD() }()

	buf := make([]byte, 4096)
	for {
		n, err := unix.Read(fd, buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		for i := 0; i+unix.SizeofInotifyEvent <= n; {
			ev := (*unix.InotifyEvent)(unsafe.Pointer(&buf[i])) // #nosec G103 -- standard inotify event parsing (unix.InotifyEvent docs)
			end := i + unix.SizeofInotifyEvent + int(ev.Len)
			if end > n {
				break
			}
			name := cstr(buf[i+unix.SizeofInotifyEvent : end])
			if name != "" {
				path := filepath.Join(dir, name)
				if err := a.handleRequest(path); err != nil && !errors.Is(err, errNotImplemented) {
					log.Error().Err(err).Str("path", path).Msg("request handler failed")
				}
			}
			i = end
		}
	}
}

func cstr(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}
