package main

import (
	"context"
	"log"
	"path/filepath"
	"syscall"
	"time"
)

// kqueue observes the directory itself. A slow reconciliation also catches
// incomplete copies finishing and changes made while a watch was registered.
func (a *App) watchFolders(ctx context.Context) {
	queue, err := syscall.Kqueue()
	if err != nil {
		log.Print("Folder watcher: ", err)
		return
	}
	defer syscall.Close(queue)
	fd := -1
	folder := ""
	defer func() {
		if fd >= 0 {
			syscall.Close(fd)
		}
	}()
	var candidate map[string]stamp
	stable := time.Now()
	check := time.Now()
	dirty := false
	events := make([]syscall.Kevent_t, 8)
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		a.mu.Lock()
		wanted, scanning := a.state.Folder, a.state.Scanning
		a.mu.Unlock()
		if !scanning && wanted != folder {
			if fd >= 0 {
				syscall.Close(fd)
				fd = -1
			}
			folder = wanted
			candidate = nil
			dirty = true
			stable = time.Now()
			if folder != "" {
				fd, err = syscall.Open(folder, syscall.O_EVTONLY, 0)
				if err == nil {
					ev := syscall.Kevent_t{Ident: uint64(fd), Filter: syscall.EVFILT_VNODE, Flags: syscall.EV_ADD | syscall.EV_CLEAR, Fflags: syscall.NOTE_WRITE | syscall.NOTE_DELETE | syscall.NOTE_RENAME | syscall.NOTE_ATTRIB}
					_, err = syscall.Kevent(queue, []syscall.Kevent_t{ev}, nil, nil)
				}
				if err != nil {
					log.Print("Folder watcher: ", err)
				}
			}
		}
		timeout := syscall.NsecToTimespec(int64(200 * time.Millisecond))
		n, e := syscall.Kevent(queue, nil, events, &timeout)
		if e != nil && e != syscall.EINTR {
			log.Print("Folder watcher: ", e)
			return
		}
		if n > 0 {
			dirty = true
		}
		if time.Since(check) > 2*time.Second {
			dirty = true
			check = time.Now()
		}
		if !dirty || folder == "" || scanning {
			continue
		}
		files, e := folderFiles(folder)
		if e != nil {
			continue
		}
		if !sameFiles(candidate, files) {
			candidate = files
			stable = time.Now()
			continue
		}
		if time.Since(stable) < 400*time.Millisecond {
			continue
		}
		if !a.op.TryLock() {
			continue
		}
		a.mu.Lock()
		current := a.state.Folder == folder && !a.state.Scanning
		gap := a.state.Gap
		known := map[string]stamp{}
		for _, p := range a.photos {
			for name, s := range p.stamps {
				known[name] = s
			}
		}
		a.mu.Unlock()
		if current && !sameFiles(known, files) {
			if e = a.scan(folder, gap); e != nil {
				log.Print("Folder refresh: ", e)
			}
		}
		a.op.Unlock()
		dirty = false
	}
}
func folderFiles(folder string) (map[string]stamp, error) {
	_, infos, err := readImageInventory(folder)
	if err != nil {
		return nil, err
	}
	out := map[string]stamp{}
	for path, info := range infos {
		out[filepath.Base(path)] = stamp{info.Size(), info.ModTime().UnixNano()}
	}
	return out, nil
}
func sameFiles(a, b map[string]stamp) bool {
	if a == nil || b == nil || len(a) != len(b) {
		return false
	}
	for name, s := range a {
		if other, ok := b[name]; !ok || other != s {
			return false
		}
	}
	return true
}
