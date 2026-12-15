package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func sampleAnalysis() *Analysis {
	return &Analysis{Sharpness: 1234.5, Region: []float64{.2, .1, .5, .7}, Subject: "manual region", Confidence: 1}
}
func restart(t *testing.T, a *App) *App {
	t.Helper()
	next, err := newApp("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(next.cache) })
	return next
}
func TestRememberSettingsAndLastFolder(t *testing.T) {
	a, dir := testApp(t)
	makeJPEG(t, filepath.Join(dir, "a.jpg"), "2026:12:12 15:00:00", false)
	if err := a.scan(dir, 1.2); err != nil {
		t.Fatal(err)
	}
	s := Settings{Gap: 2.5, AdjacentGap: 0.6, Auto: true, Mode: "bursts"}
	if err := a.updateSettings(s); err != nil {
		t.Fatal(err)
	}
	next := restart(t, a)
	if next.initial != dir || next.preferences.Settings != s {
		t.Fatal(next.initial, next.preferences)
	}
	if err := next.scan(next.initial, next.preferences.Settings.Gap); err != nil {
		t.Fatal(err)
	}
	if next.state.Gap != 2.5 {
		t.Fatal(next.state.Gap)
	}
	explicit, err := newApp("/explicit/folder")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(explicit.cache)
	if explicit.initial != "/explicit/folder" {
		t.Fatal("explicit folder did not override remembered folder")
	}
}
func TestStateMigrationAndAnalysisRestart(t *testing.T) {
	a, dir := testApp(t)
	makeJPEG(t, filepath.Join(dir, "a.jpg"), "2026:12:12 15:00:00", false)
	makeJPEG(t, filepath.Join(dir, "b.jpg"), "2026:12:12 15:00:01", false)
	id := identifier(filepath.Join(dir, "a.jpg"))
	data, _ := json.Marshal(map[string]bool{id: true})
	statePath := filepath.Join(dir, ".burstpick-state.json")
	os.WriteFile(statePath, data, 0600)
	if err := a.scan(dir, 1.2); err != nil {
		t.Fatal(err)
	}
	p := a.photos[id]
	if p.Decision != DecisionKeep {
		t.Fatal("legacy keeper lost")
	}
	// Exercise the real HTTP analysis commit with deterministic native output.
	helper := a.helper
	fake := filepath.Join(t.TempDir(), "fake-analysis")
	result, _ := json.Marshal(sampleAnalysis())
	os.WriteFile(fake, []byte("#!/bin/sh\nprintf '%s\\n' '"+string(result)+"'\n"), 0700)
	a.helper = fake
	w := request(a, "POST", "/api/analyze/"+id, `{"region":[]}`, a.token, "", "127.0.0.1:8765")
	a.helper = helper
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	saved, legacy, err := readFolderState(dir)
	if err != nil || legacy != nil || saved.Version != 3 || saved.Photos["a.jpg"].Decision != DecisionKeep || saved.Photos["a.jpg"].Analysis == nil {
		t.Fatal(saved, err)
	}
	next := restart(t, a)
	if err := next.scan(next.initial, next.preferences.Settings.Gap); err != nil {
		t.Fatal(err)
	}
	p = next.photos[id]
	if p.Decision != DecisionKeep || p.Analysis == nil || p.Analysis.Sharpness != 1234.5 || len(p.AnalysisRegion) != 0 {
		t.Fatal("restart lost photo state", p)
	}
	// Changing a choice must preserve all existing analysis records.
	p.Decision = DecisionDelete
	if err := next.save(); err != nil {
		t.Fatal(err)
	}
	if err := next.scan(dir, 1.2); err != nil {
		t.Fatal(err)
	}
	if next.photos[id].Decision == DecisionKeep || next.photos[id].Analysis == nil {
		t.Fatal("analysis lost while updating choice")
	}
	// Moving the whole folder changes IDs but filename-based v2 records survive.
	moved := dir + "-moved"
	if err := os.Rename(dir, moved); err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(moved)
	if err := next.scan(moved, 1.2); err != nil {
		t.Fatal(err)
	}
	newID := identifier(filepath.Join(moved, "a.jpg"))
	if next.photos[newID].Analysis == nil {
		t.Fatal("folder move lost analysis")
	}
}
func TestChangedSourceInvalidatesAnalysis(t *testing.T) {
	a, dir := testApp(t)
	makeJPEG(t, filepath.Join(dir, "a.jpg"), "2026:12:12 15:00:00", false)
	if err := a.scan(dir, 1.2); err != nil {
		t.Fatal(err)
	}
	p := a.state.Groups[0].Photos[0]
	p.Decision = DecisionKeep
	p.Analysis = sampleAnalysis()
	p.AnalysisRegion = []float64{.2, .1, .5, .7}
	if err := a.save(); err != nil {
		t.Fatal(err)
	}
	f, _ := os.OpenFile(p.path, os.O_APPEND|os.O_WRONLY, 0600)
	f.Write([]byte("changed"))
	f.Close()
	if err := a.scan(dir, 1.2); err != nil {
		t.Fatal(err)
	}
	p = a.photos[p.ID]
	if p.Analysis != nil || len(p.AnalysisRegion) > 0 || p.Decision != DecisionKeep {
		t.Fatal("stale result restored or choice lost")
	}
}
func TestLegacyManualAnalysisRemainsReadable(t *testing.T) {
	a, dir := testApp(t)
	p := addPhoto(t, a, dir, "a.jpg", false)
	p.Analysis = sampleAnalysis()
	p.AnalysisRegion = []float64{.2, .1, .5, .7}
	if err := a.save(); err != nil {
		t.Fatal(err)
	}
	next := restart(t, a)
	if err := next.scan(dir, 1.2); err != nil {
		t.Fatal(err)
	}
	if next.photos[p.ID].Analysis == nil {
		t.Fatal("legacy cached analysis was lost")
	}
	w := request(a, "POST", "/api/analysis-region", `{}`, a.token, "", "127.0.0.1:8765")
	if w.Code != 404 {
		t.Fatal("manual region endpoint remains")
	}
}
func TestUndoRetainsAnalysisAfterOtherSaves(t *testing.T) {
	a, dir := testApp(t)
	p := addPhoto(t, a, dir, "a.ORF", false)
	other := addPhoto(t, a, dir, "b.DNG", true)
	p.Analysis = sampleAnalysis()
	if err := a.save(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.trash([]string{p.ID}); err != nil {
		t.Fatal(err)
	}
	other.Decision = DecisionDelete
	if err := a.save(); err != nil {
		t.Fatal(err)
	}
	if err := a.restore(); err != nil {
		t.Fatal(err)
	}
	if a.photos[p.ID].Analysis == nil {
		t.Fatal("Undo lost saved analysis")
	}
}
func TestInvalidStateIsNotOverwritten(t *testing.T) {
	a, dir := testApp(t)
	path := filepath.Join(dir, ".burstpick-state.json")
	for _, data := range []string{`{"version":99,"photos":{}}`, `{"broken"`, `null`} {
		os.WriteFile(path, []byte(data), 0600)
		if err := a.scan(dir, 1.2); err == nil {
			t.Fatal("invalid state accepted")
		}
		after, _ := os.ReadFile(path)
		if string(after) != data {
			t.Fatal("invalid state overwritten")
		}
	}
}
func TestSettingsHTTPAndFailure(t *testing.T) {
	a, _ := testApp(t)
	w := request(a, "POST", "/api/settings", `{"gap":2,"auto":true,"mode":"bursts"}`, a.token, "", "127.0.0.1:8765")
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	next := restart(t, a)
	if next.preferences.Settings.Gap != 2 || !next.preferences.Settings.Auto || next.preferences.Settings.Mode != "bursts" {
		t.Fatal(next.preferences)
	}
	old := a.preferences
	w = request(a, "POST", "/api/settings", `{"gap":0,"mode":"all"}`, a.token, "", "127.0.0.1:8765")
	if w.Code != 400 || a.preferences != old {
		t.Fatal("invalid settings changed preferences")
	}
	a.configPath = filepath.Join(t.TempDir(), "directory")
	os.Mkdir(a.configPath, 0700)
	if err := a.updateSettings(Settings{Gap: 3, Mode: "all"}); err == nil || a.preferences != old {
		t.Fatal("failed save applied settings")
	}
}

func TestGroupingSettingsMigration(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(p, []byte(`{"version":1,"settings":{"gap":1.9,"auto":true,"autoReject":false,"mode":"bursts"},"lastFolder":"/last/folder"}`), 0600)
	pref, err := readPreferences(p)
	if err != nil || pref.Version != 2 || pref.Settings.Gap != defaultBurstSpan || pref.Settings.AdjacentGap != defaultAdjacentGap || !pref.Settings.Auto || pref.Settings.AutoReject || pref.Settings.Mode != "bursts" || pref.LastFolder != "/last/folder" {
		t.Fatal(pref, err)
	}
	for _, gap := range []float64{-.1, 31, math.NaN(), math.Inf(1)} {
		if validSettings(Settings{Gap: 1, AdjacentGap: gap, Mode: "all"}) {
			t.Fatal("invalid secondary gap accepted", gap)
		}
	}
}

func TestSelectionPerFolder(t *testing.T) {
	a, dir := decisionFixture(t)
	p := a.state.Groups[0].Photos[1]
	selectPhoto := func(folder, id string) int {
		t.Helper()
		b, _ := json.Marshal(map[string]string{"folder": folder, "id": id})
		return request(a, "POST", "/api/selection", string(b), a.token, "", "127.0.0.1:8765").Code
	}
	if selectPhoto(dir, p.ID) != 200 || a.state.SelectedPhoto != p.Name {
		t.Fatal("selection was not saved")
	}
	choose(t, a, p.ID, "keep")
	other := t.TempDir()
	makeJPEG(t, filepath.Join(other, p.Name), "2026:12:12 15:00:00", false)
	if err := a.scan(other, 1); err != nil {
		t.Fatal(err)
	}
	if a.state.SelectedPhoto != "" || selectPhoto(dir, a.state.Groups[0].Photos[0].ID) == 200 || selectPhoto(other, p.ID) == 200 {
		t.Fatal("stale selection crossed folders")
	}
	if _, err := os.Stat(filepath.Join(other, ".burstpick-state.json")); !os.IsNotExist(err) {
		t.Fatal("unexpected write to new folder", err)
	}
	next := restart(t, a)
	if err := next.scan(dir, 1); err != nil {
		t.Fatal(err)
	}
	if next.state.SelectedPhoto != p.Name || next.photos[p.ID].Decision != "keep" {
		t.Fatal("restart lost selection or decision")
	}
}
