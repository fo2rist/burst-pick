package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func waitForPhotos(t *testing.T, a *App, n int) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		a.mu.Lock()
		ok := !a.state.Scanning && len(a.photos) == n
		a.mu.Unlock()
		if ok {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("watcher did not reach %d photos", n)
}
func TestWatchFolderAddDeleteAndSwitch(t *testing.T) {
	a, dir := testApp(t)
	makeJPEG(t, filepath.Join(dir, "a.jpg"), "2026:12:12 12:00:00", false)
	if err := a.scan(dir, 1); err != nil {
		t.Fatal(err)
	}
	p := a.state.Groups[0].Photos[0]
	choose(t, a, p.ID, DecisionKeep)
	a.mu.Lock()
	p.Analysis = sampleAnalysis()
	if err := a.save(); err != nil {
		t.Fatal(err)
	}
	a.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); a.watchFolders(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	makeJPEG(t, filepath.Join(dir, "b.jpg"), "2026:12:12 12:00:00", false)
	waitForPhotos(t, a, 2)
	a.mu.Lock()
	if a.photos[p.ID].Decision != DecisionKeep || a.photos[p.ID].Analysis == nil {
		t.Error("refresh lost saved review")
	}
	revision := a.state.Revision
	a.mu.Unlock()
	os.WriteFile(filepath.Join(dir, "ignore.txt"), []byte("ignore"), 0600)
	time.Sleep(time.Second)
	a.mu.Lock()
	if a.state.Revision != revision {
		t.Error("unrelated file caused rescan")
	}
	a.mu.Unlock()
	os.Remove(filepath.Join(dir, "b.jpg"))
	waitForPhotos(t, a, 1)
	next := t.TempDir()
	next, _ = filepath.EvalSymlinks(next)
	makeJPEG(t, filepath.Join(next, "c.jpg"), "2026:12:12 13:00:00", false)
	a.op.Lock()
	err := a.scan(next, 1)
	a.op.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	makeJPEG(t, filepath.Join(next, "d.jpg"), "2026:12:12 13:00:00", false)
	waitForPhotos(t, a, 2)
	makeJPEG(t, filepath.Join(dir, "old-folder.jpg"), "2026:12:12 12:00:00", false)
	time.Sleep(time.Second)
	a.mu.Lock()
	if a.state.Folder != next || len(a.photos) != 2 {
		t.Error("old watch changed active folder")
	}
	a.mu.Unlock()
}
