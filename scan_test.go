package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestScanPublishesPartialGroupsAndFinalizes(t *testing.T) {
	a, oldFolder := testApp(t)
	makeJPEG(t, filepath.Join(oldFolder, "old.jpg"), "2026:12:12 12:00:00", false)
	if err := a.scan(oldFolder, 1.2); err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	target, _ = filepath.EvalSymlinks(target)
	paths := []string{filepath.Join(target, "a.jpg"), filepath.Join(target, "b.jpg")}
	for _, p := range paths {
		makeJPEG(t, p, "2026:12:12 13:00:00", false)
	}
	gate := filepath.Join(t.TempDir(), "continue")
	first, _ := json.Marshal(meta{Path: paths[0], Date: "2026:12:12 13:00:00", Model: "Test"})
	second, _ := json.Marshal(meta{Path: paths[1], Date: "2026:12:12 13:00:01", Model: "Test"})
	fake := filepath.Join(t.TempDir(), "stream-metadata")
	script := "#!/bin/sh\nprintf '%s\\n' '" + string(first) + "'\nwhile [ ! -f '" + gate + "' ]; do sleep 0.01; done\nprintf '%s\\n' '" + string(second) + "'\n"
	os.WriteFile(fake, []byte(script), 0700)
	a.helper = fake
	done := make(chan error, 1)
	go func() { done <- a.scan(target, 1.2) }()
	t.Cleanup(func() { os.WriteFile(gate, []byte("ok"), 0600) })
	deadline := time.Now().Add(3 * time.Second)
	partial := false
	for time.Now().Before(deadline) {
		a.mu.Lock()
		partial = a.state.Scanning && a.state.ScanRead == 1 && len(a.photos) == 1
		a.mu.Unlock()
		if partial {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !partial {
		t.Fatal("no partial group was published")
	}
	w := request(a, "GET", "/api/state", "", a.token, "", "127.0.0.1:8765")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"scanning":true`) {
		t.Fatal(w.Body.String())
	}
	prefs, err := readPreferences(a.configPath)
	if err != nil || prefs.LastFolder != oldFolder {
		t.Fatal("partial scan committed last folder", prefs, err)
	}
	os.WriteFile(gate, []byte("ok"), 0600)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if a.state.Scanning || len(a.photos) != 2 || a.state.ScanRead != 2 || a.state.ScanTotal != 2 {
		t.Fatal(a.state)
	}
}
func TestFailedStreamingScanRestoresPreviousFolder(t *testing.T) {
	a, dir := testApp(t)
	makeJPEG(t, filepath.Join(dir, "a.jpg"), "2026:12:12 12:00:00", false)
	if err := a.scan(dir, 1.2); err != nil {
		t.Fatal(err)
	}
	oldID := a.state.Groups[0].Photos[0].ID
	other := t.TempDir()
	makeJPEG(t, filepath.Join(other, "b.jpg"), "2026:12:12 13:00:00", false)
	fake := filepath.Join(t.TempDir(), "broken-metadata")
	os.WriteFile(fake, []byte("#!/bin/sh\nexit 1\n"), 0700)
	a.helper = fake
	if err := a.scan(other, 1.2); err == nil {
		t.Fatal("failed scan succeeded")
	}
	if a.state.Folder != dir || a.state.Scanning || a.photos[oldID] == nil {
		t.Fatal("previous folder not restored")
	}
}
func TestBatchDecisionsAreAtomic(t *testing.T) {
	a, dir := decisionFixture(t)
	group := a.state.Groups[0]
	ids := []string{}
	for _, p := range group.Photos {
		ids = append(ids, p.ID)
	}
	for _, decision := range []string{DecisionKeep, DecisionDelete} {
		b, _ := json.Marshal(map[string]any{"ids": ids, "decision": decision})
		w := request(a, "POST", "/api/decision", string(b), a.token, "", "127.0.0.1:8765")
		if w.Code != 200 {
			t.Fatal(w.Body.String())
		}
		for _, p := range group.Photos {
			if p.Decision != decision {
				t.Fatal("batch incomplete")
			}
		}
	}
	body, _ := json.Marshal(map[string]any{"ids": []string{ids[0], "missing"}, "decision": DecisionKeep})
	w := request(a, "POST", "/api/decision", string(body), a.token, "", "127.0.0.1:8765")
	if w.Code != 400 || group.Photos[0].Decision != DecisionDelete {
		t.Fatal("invalid batch partially applied")
	}
	os.Remove(filepath.Join(dir, ".burstpick-state.json"))
	os.Mkdir(filepath.Join(dir, ".burstpick-state.json"), 0700)
	body, _ = json.Marshal(map[string]any{"ids": ids, "decision": DecisionKeep})
	w = request(a, "POST", "/api/decision", string(body), a.token, "", "127.0.0.1:8765")
	if w.Code != 400 {
		t.Fatal("failed save accepted")
	}
	for _, p := range group.Photos {
		if p.Decision != DecisionDelete {
			t.Fatal("failed batch not rolled back")
		}
	}
}
