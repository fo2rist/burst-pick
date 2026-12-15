package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func assemblePhotos(paths []string, metas map[string]meta, infos map[string]os.FileInfo, saved FolderState, legacy map[string]bool, partial bool) (map[string]*Photo, []string) {
	warnings := []string{}
	// RAW+JPEG with the same stem is a single selectable photograph.
	bundles := map[string][]string{}
	for _, p := range paths {
		stem := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		bundles[stem] = append(bundles[stem], p)
	}
	sidecars := sidecarsByStem(paths, infos)
	photos := map[string]*Photo{}
	fallbacks := 0
	for _, ps := range bundles {
		sort.Slice(ps, func(i, j int) bool {
			if raw(ps[i]) != raw(ps[j]) {
				return raw(ps[i])
			}
			return ps[i] < ps[j]
		})
		p := ps[0]
		if partial {
			if _, ok := metas[p]; !ok {
				continue
			}
		}
		m := metas[p]
		t, src := parseTime(m, infos[p].ModTime())
		if src != "capture time" {
			fallbacks++
		}
		if m.Error != "" {
			warnings = append(warnings, filepath.Base(p)+": "+m.Error)
		}
		item := &Photo{ID: identifier(p), Name: filepath.Base(p), Files: []string{}, Time: t, TimeSource: src, Model: m.Model, Capture: m.Capture, Sequence: m.Sequence, Width: m.Width, Height: m.Height, path: p, stamps: map[string]stamp{}}
		for _, f := range ps {
			name := filepath.Base(f)
			item.Files = append(item.Files, name)
			inf := infos[f]
			item.stamps[name] = stamp{inf.Size(), inf.ModTime().UnixNano()}
		}
		stem := strings.TrimSuffix(item.Name, filepath.Ext(item.Name))
		item.Sidecars = sidecars[stem]
		for _, name := range item.Sidecars {
			inf := infos[filepath.Join(filepath.Dir(p), name)]
			item.stamps[name] = stamp{inf.Size(), inf.ModTime().UnixNano()}
		}
		if record, ok := saved.Photos[item.Name]; ok {
			item.Decision = record.Decision
			if record.Source == item.stamps[item.Name] && record.AnalysisVersion == analysisVersion {
				if validAnalysis(record.Analysis) {
					item.Analysis = record.Analysis
				}
				if validRegion(record.AnalysisRegion) {
					item.AnalysisRegion = record.AnalysisRegion
				}
			}
		} else {
			item.Decision = DecisionUndecided
			if legacy[item.ID] {
				item.Decision = DecisionKeep
			}
		}
		photos[item.ID] = item
	}
	if fallbacks > 0 {
		warnings = append(warnings, fmt.Sprintf("%d photos lack a readable capture time; grouped using file modification time. Check these groups carefully.", fallbacks))
	}
	return photos, warnings
}
func (a *App) scan(folder string, gap float64) error {
	if gap < .05 || gap > 30 || math.IsNaN(gap) || math.IsInf(gap, 0) {
		return errors.New("burst gap must be between 0.05 and 30 seconds")
	}
	folder, err := filepath.Abs(folder)
	if err != nil {
		return err
	}
	folder, err = filepath.EvalSymlinks(folder)
	if err != nil {
		return err
	}
	paths, infos, err := readImageInventory(folder)
	if err != nil {
		return err
	}
	saved, legacy, err := readFolderState(folder)
	if err != nil {
		return err
	}
	a.mu.Lock()
	previousState, previousPhotos, previousRecords := a.state, a.photos, a.records
	adjacent := a.preferences.Settings.AdjacentGap
	if adjacent == 0 {
		adjacent = defaultAdjacentGap
	}
	a.mu.Unlock()
	committed := false
	defer func() {
		if !committed {
			a.mu.Lock()
			a.state = previousState
			a.photos = previousPhotos
			a.records = previousRecords
			a.mu.Unlock()
		}
	}()
	metas := map[string]meta{}
	processed := 0
	publish := func() {
		photos, warnings := assemblePhotos(paths, metas, infos, saved, legacy, true)
		count := 0
		for _, p := range photos {
			count += len(p.Files)
		}
		a.mu.Lock()
		a.photos = photos
		a.records = saved.Photos
		a.state = State{Folder: folder, SelectedPhoto: saved.SelectedPhoto, Gap: gap, AdjacentGap: adjacent, Groups: groupsFor(photos, gap, adjacent), FileCount: count, Warnings: warnings, TrashCount: trashCount(folder), Scanning: true, ScanRead: processed, ScanTotal: len(paths)}
		a.mu.Unlock()
	}
	publish()
	if len(paths) > 0 {
		cmd := exec.Command(a.helper, "metadata")
		cmd.Stdin = strings.NewReader(strings.Join(paths, "\n") + "\n")
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.StdoutPipe()
		if err != nil {
			return err
		}
		if err = cmd.Start(); err != nil {
			return err
		}
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 4096), 1024*1024)
		last := time.Now()
		for sc.Scan() {
			var m meta
			if err = json.Unmarshal(sc.Bytes(), &m); err != nil {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
				return err
			}
			if _, known := infos[m.Path]; known {
				m.Sequence = readSequence(m.Path)
			}
			metas[m.Path] = m
			processed++
			if processed <= 4 || processed%16 == 0 || time.Since(last) > 75*time.Millisecond {
				publish()
				last = time.Now()
			}
		}
		if err = sc.Err(); err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return err
		}
		if err = cmd.Wait(); err != nil {
			return fmt.Errorf("image metadata: %v %s", err, stderr.String())
		}
	}
	photos, warnings := assemblePhotos(paths, metas, infos, saved, legacy, false)
	a.mu.Lock()
	defer a.mu.Unlock()
	next := a.preferences
	next.LastFolder = folder
	next.Settings.Gap = gap
	if err := writeJSON(a.configPath, next, true); err != nil {
		return fmt.Errorf("save last folder: %w", err)
	}
	a.preferences = next
	a.records = saved.Photos
	a.photos = photos
	a.revision++
	a.state = State{Revision: a.revision, Folder: folder, SelectedPhoto: saved.SelectedPhoto, Gap: gap, AdjacentGap: adjacent, Groups: groupsFor(photos, gap, adjacent), FileCount: len(paths), Warnings: warnings, TrashCount: trashCount(folder), ScanRead: len(paths), ScanTotal: len(paths)}
	committed = true
	return nil
}
