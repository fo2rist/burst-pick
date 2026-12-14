package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func choose(t *testing.T, a *App, id, decision string) {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"id": id, "decision": decision})
	w := request(a, "POST", "/api/decision", string(b), a.token, "", "127.0.0.1:8765")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
}
func decisionFixture(t *testing.T) (*App, string) {
	a, dir := testApp(t)
	for _, v := range []struct{ name, date string }{{"a.jpg", "2026:12:12 15:00:00"}, {"b.jpg", "2026:12:12 15:00:00"}, {"c.jpg", "2026:12:12 15:00:01"}, {"single.jpg", "2026:12:12 15:01:00"}} {
		makeJPEG(t, filepath.Join(dir, v.name), v.date, false)
	}
	if err := a.scan(dir, 1.2); err != nil {
		t.Fatal(err)
	}
	return a, dir
}
func TestUndecidedDefaultAndTrashProtection(t *testing.T) {
	a, _ := decisionFixture(t)
	for _, p := range a.photos {
		if p.Decision != DecisionUndecided {
			t.Fatal("new photo was not undecided")
		}
	}
	p := a.state.Groups[0].Photos[0]
	if _, err := a.trash([]string{p.ID}); err == nil {
		t.Fatal("undecided photo was trashed")
	}
	choose(t, a, p.ID, DecisionDelete)
	if _, err := a.trash([]string{p.ID}); err != nil {
		t.Fatal(err)
	}
}
func TestFirstKeeperAutoMarksOnlyUndecidedBurstPeers(t *testing.T) {
	a, dir := decisionFixture(t)
	if !a.preferences.Settings.AutoReject {
		t.Fatal("automatic peer marking must default on")
	}
	g := a.state.Groups[0]
	single := a.state.Groups[1].Photos[0]
	choose(t, a, g.Photos[0].ID, DecisionKeep)
	if g.Photos[1].Decision != DecisionDelete || g.Photos[2].Decision != DecisionDelete || single.Decision != DecisionUndecided {
		t.Fatal("wrong photos marked")
	}
	choose(t, a, g.Photos[2].ID, DecisionUndecided)
	choose(t, a, g.Photos[1].ID, DecisionKeep)
	if g.Photos[0].Decision != DecisionKeep || g.Photos[1].Decision != DecisionKeep || g.Photos[2].Decision != DecisionUndecided {
		t.Fatal("additional keeper altered earlier choices")
	}
	next := restart(t, a)
	if err := next.scan(dir, 1.2); err != nil {
		t.Fatal(err)
	}
	for i, p := range g.Photos {
		if next.photos[p.ID].Decision != g.Photos[i].Decision {
			t.Fatal("decision did not survive restart")
		}
	}
	s := a.preferences.Settings
	s.AutoReject = false
	if err := a.updateSettings(s); err != nil {
		t.Fatal(err)
	}
	for _, p := range g.Photos {
		choose(t, a, p.ID, DecisionUndecided)
	}
	choose(t, a, g.Photos[0].ID, DecisionKeep)
	if g.Photos[1].Decision != DecisionUndecided || g.Photos[2].Decision != DecisionUndecided {
		t.Fatal("disabled option still marked peers")
	}
	if restart(t, a).preferences.Settings.AutoReject {
		t.Fatal("disabled setting not persisted")
	}
}
func TestDecisionRollbackOnSaveFailure(t *testing.T) {
	a, dir := decisionFixture(t)
	os.Mkdir(filepath.Join(dir, ".burstpick-state.json"), 0700)
	p := a.state.Groups[0].Photos[0]
	w := request(a, "POST", "/api/decision", `{"id":"`+p.ID+`","decision":"keep"}`, a.token, "", "127.0.0.1:8765")
	if w.Code != 400 {
		t.Fatal(w.Body.String())
	}
	for _, p := range a.photos {
		if p.Decision != DecisionUndecided {
			t.Fatal("failed save left partial decisions")
		}
	}
}
func TestVersionTwoMigrationKeepsAnalysisAndDefaultsToUndecided(t *testing.T) {
	a, dir := decisionFixture(t)
	records := map[string]PhotoRecord{}
	for _, p := range a.photos {
		records[p.Name] = PhotoRecord{LegacyKeep: p.Name == "a.jpg", Analysis: sampleAnalysis(), AnalysisVersion: analysisVersion, Source: p.stamps[p.Name]}
	}
	if err := writeJSON(filepath.Join(dir, ".burstpick-state.json"), FolderState{Version: 2, Photos: records}, false); err != nil {
		t.Fatal(err)
	}
	if err := a.scan(dir, 1.2); err != nil {
		t.Fatal(err)
	}
	for _, p := range a.photos {
		want := DecisionUndecided
		if p.Name == "a.jpg" {
			want = DecisionKeep
		}
		if p.Decision != want || p.Analysis == nil {
			t.Fatal("migration lost choice or analysis", p.Name)
		}
	}
	if err := a.save(); err != nil {
		t.Fatal(err)
	}
	saved, _, err := readFolderState(dir)
	if err != nil || saved.Version != 3 {
		t.Fatal(err, saved)
	}
}
func TestExistingSettingsEnablePeerMarkingByDefault(t *testing.T) {
	_, dir := testApp(t)
	p := filepath.Join(dir, "settings.json")
	os.WriteFile(p, []byte(`{"version":1,"settings":{"gap":1.2,"auto":false,"mode":"all"},"lastFolder":""}`), 0600)
	pref, err := readPreferences(p)
	if err != nil || !pref.Settings.AutoReject {
		t.Fatal(pref, err)
	}
}
func TestChooseFolderReturnsBeforeAnyScan(t *testing.T) {
	a, _ := testApp(t)
	a.picker = func(context.Context, string) (string, error) { return "/chosen/not-yet-read", nil }
	w := request(a, "POST", "/api/choose-folder", `{}`, a.token, "", "127.0.0.1:8765")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "/chosen/not-yet-read") {
		t.Fatal(w.Code, w.Body.String())
	}
	if a.state.Folder != "" || len(a.photos) != 0 {
		t.Fatal("picker scanned files before returning the selected name")
	}
}

func TestFirstKeepDoesNotOverrideReviewedBurst(t *testing.T) {
	for _, targetDeleted := range []bool{false, true} {
		a, _ := decisionFixture(t)
		g := a.state.Groups[0]
		choose(t, a, g.Photos[0].ID, DecisionDelete)
		target := 1
		if targetDeleted {
			target = 0
		}
		choose(t, a, g.Photos[target].ID, DecisionKeep)
		if g.Photos[2].Decision != DecisionUndecided {
			t.Fatal("existing Delete decision did not prevent automatic marking")
		}
		if !targetDeleted && g.Photos[0].Decision != DecisionDelete {
			t.Fatal("explicit Delete changed")
		}
	}
}
