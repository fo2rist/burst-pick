package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
)

const stateVersion = 3
const (
	DecisionUndecided = "undecided"
	DecisionDelete    = "delete"
	DecisionKeep      = "keep"
)

func validDecision(s string) bool {
	return s == DecisionUndecided || s == DecisionDelete || s == DecisionKeep
}

const analysisVersion = 1

type Settings struct {
	Gap         float64 `json:"gap"`
	AdjacentGap float64 `json:"adjacentGap"`
	Auto        bool    `json:"auto"`
	AutoReject  bool    `json:"autoReject"`
	Mode        string  `json:"mode"`
}
type Preferences struct {
	Version    int      `json:"version"`
	Settings   Settings `json:"settings"`
	LastFolder string   `json:"lastFolder"`
}
type Analysis struct {
	Sharpness  float64   `json:"sharpness"`
	Region     []float64 `json:"region"`
	Subject    string    `json:"subject"`
	Confidence float64   `json:"confidence"`
	EdgeTouch  bool      `json:"edgeTouch"`
}
type PhotoRecord struct {
	Decision        string    `json:"decision"`
	LegacyKeep      bool      `json:"keep,omitempty"`
	Analysis        *Analysis `json:"analysis,omitempty"`
	AnalysisRegion  []float64 `json:"analysisRegion,omitempty"`
	AnalysisVersion int       `json:"analysisVersion,omitempty"`
	Source          stamp     `json:"source"`
}
type FolderState struct {
	SelectedPhoto string                 `json:"selectedPhoto,omitempty"`
	Version       int                    `json:"version"`
	Photos        map[string]PhotoRecord `json:"photos"`
}

func validSettings(s Settings) bool {
	return (s.AdjacentGap == 0 || (s.AdjacentGap >= .05 && s.AdjacentGap <= 30 && !math.IsNaN(s.AdjacentGap) && !math.IsInf(s.AdjacentGap, 0))) && s.Gap >= .05 && s.Gap <= 30 && !math.IsNaN(s.Gap) && !math.IsInf(s.Gap, 0) && (s.Mode == "all" || s.Mode == "bursts")
}
func validRegion(r []float64) bool {
	if len(r) == 0 {
		return true
	}
	if len(r) != 4 {
		return false
	}
	for _, v := range r {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1 {
			return false
		}
	}
	return r[2] >= .02 && r[3] >= .02 && r[0]+r[2] <= 1.00001 && r[1]+r[3] <= 1.00001
}
func validAnalysis(a *Analysis) bool {
	if a == nil || len(a.Region) != 4 {
		return false
	}
	for _, v := range a.Region {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1 {
			return false
		}
	}
	return a.Region[2] > 0 && a.Region[3] > 0 && a.Region[0]+a.Region[2] <= 1.00001 && a.Region[1]+a.Region[3] <= 1.00001 && a.Subject != "" && a.Sharpness >= 0 && !math.IsNaN(a.Sharpness) && !math.IsInf(a.Sharpness, 0) && a.Confidence >= 0 && a.Confidence <= 1
}
func sameRegion(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
func preferencePath() (string, error) {
	dir := os.Getenv("BURSTPICK_CONFIG_DIR")
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(base, "BurstPick")
	}
	return filepath.Join(dir, "settings.json"), nil
}
func readPreferences(path string) (Preferences, error) {
	p := Preferences{Version: 2, Settings: Settings{Gap: defaultBurstSpan, AdjacentGap: defaultAdjacentGap, Mode: "all", AutoReject: true}}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal(data, &p); err != nil {
		return p, fmt.Errorf("read settings: %w", err)
	}
	// Version 1 used gap as a consecutive interval. Migrate grouping defaults,
	// retaining review preferences and the remembered folder.
	if p.Version == 1 {
		p.Version = 2
		p.Settings.Gap = defaultBurstSpan
		p.Settings.AdjacentGap = defaultAdjacentGap
	}
	if p.Settings.AdjacentGap == 0 {
		p.Settings.AdjacentGap = defaultAdjacentGap
	}
	if p.Version != 2 || !validSettings(p.Settings) {
		return p, errors.New("unsupported or invalid BurstPick settings file")
	}
	return p, nil
}
func writeJSON(path string, value any, mkdir bool) error {
	if mkdir {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
	}
	if inf, err := os.Lstat(path); err == nil && !inf.Mode().IsRegular() {
		return fmt.Errorf("refusing to replace non-regular state file: %s", path)
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".burstpick-save-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
func readFolderState(folder string) (FolderState, map[string]bool, error) {
	saved := FolderState{Version: stateVersion, Photos: map[string]PhotoRecord{}}
	data, err := os.ReadFile(filepath.Join(folder, ".burstpick-state.json"))
	if os.IsNotExist(err) {
		return saved, nil, nil
	}
	if err != nil {
		return saved, nil, err
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(data, &fields); err != nil {
		return saved, nil, fmt.Errorf("read photo state: %w", err)
	}
	if fields == nil {
		return saved, nil, errors.New("photo state must be a JSON object")
	}
	if _, ok := fields["version"]; !ok {
		var legacy map[string]bool
		if err = json.Unmarshal(data, &legacy); err != nil {
			return saved, nil, fmt.Errorf("read legacy photo state: %w", err)
		}
		return saved, legacy, nil
	}
	if err = json.Unmarshal(data, &saved); err != nil {
		return saved, nil, err
	}
	if saved.Version != stateVersion && saved.Version != 2 {
		return saved, nil, errors.New("unsupported photo state version; file was left unchanged")
	}
	if saved.Photos == nil {
		saved.Photos = map[string]PhotoRecord{}
	}
	for name, record := range saved.Photos {
		if saved.Version == 2 {
			record.Decision = DecisionUndecided
			if record.LegacyKeep {
				record.Decision = DecisionKeep
			}
			record.LegacyKeep = false
		}
		if record.Decision == "" {
			record.Decision = DecisionUndecided
		}
		if !validDecision(record.Decision) {
			return saved, nil, fmt.Errorf("invalid decision for %s", name)
		}
		saved.Photos[name] = record
	}
	saved.Version = stateVersion
	return saved, nil, nil
}

// Called while a.mu is held. Retain records for trashed files so Undo restores
// their decisions and scores even after other choices have been saved.
func (a *App) save() error {
	records := make(map[string]PhotoRecord, len(a.records)+len(a.photos))
	for k, v := range a.records {
		records[k] = v
	}
	for _, p := range a.photos {
		records[p.Name] = PhotoRecord{Decision: p.Decision, Analysis: p.Analysis, AnalysisRegion: p.AnalysisRegion, AnalysisVersion: analysisVersion, Source: p.stamps[p.Name]}
	}
	if err := writeJSON(filepath.Join(a.state.Folder, ".burstpick-state.json"), FolderState{Version: stateVersion, SelectedPhoto: a.state.SelectedPhoto, Photos: records}, false); err != nil {
		return err
	}
	a.records = records
	return nil
}
func (a *App) updateSettings(s Settings) error {
	if s.AdjacentGap == 0 {
		s.AdjacentGap = defaultAdjacentGap
	}
	if !validSettings(s) {
		return errors.New("invalid settings")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	next := a.preferences
	next.Settings = s
	if err := writeJSON(a.configPath, next, true); err != nil {
		return err
	}
	a.preferences = next
	a.state.Gap = s.Gap
	a.state.AdjacentGap = s.AdjacentGap
	a.state.Groups = groupsFor(a.photos, s.Gap, s.AdjacentGap)
	return nil
}
