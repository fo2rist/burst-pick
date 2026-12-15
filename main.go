package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed web/* native/helper
var assets embed.FS

type Photo struct {
	ID             string             `json:"id"`
	Name           string             `json:"name"`
	Files          []string           `json:"files"`
	Sidecars       []string           `json:"sidecars,omitempty"`
	Time           time.Time          `json:"time"`
	TimeSource     string             `json:"timeSource"`
	Model          string             `json:"model"`
	Capture        map[string]float64 `json:"capture,omitempty"`
	Width          int                `json:"width"`
	Height         int                `json:"height"`
	Sequence       Sequence           `json:"sequence,omitempty"`
	Decision       string             `json:"decision"`
	Analysis       *Analysis          `json:"analysis,omitempty"`
	AnalysisRegion []float64          `json:"analysisRegion,omitempty"`
	path           string
	stamps         map[string]stamp
}
type stamp struct {
	Size int64
	Mod  int64
}
type Group struct {
	ID     string   `json:"id"`
	Photos []*Photo `json:"photos"`
	Burst  bool     `json:"burst"`
}
type State struct {
	SelectedPhoto string   `json:"selectedPhoto,omitempty"`
	Revision      uint64   `json:"revision"`
	Folder        string   `json:"folder"`
	Gap           float64  `json:"gap"`
	AdjacentGap   float64  `json:"adjacentGap"`
	Groups        []Group  `json:"groups"`
	FileCount     int      `json:"fileCount"`
	Warnings      []string `json:"warnings"`
	TrashCount    int      `json:"trashCount"`
	Scanning      bool     `json:"scanning"`
	ScanRead      int      `json:"scanRead"`
	ScanTotal     int      `json:"scanTotal"`
}
type App struct {
	revision                      uint64
	mu                            sync.Mutex
	op                            sync.Mutex
	state                         State
	photos                        map[string]*Photo
	helper, cache, token, initial string
	workers                       chan struct{}
	picker                        func(context.Context, string) (string, error)
	trashMover                    func([]string) ([]TrashMove, error)
	preferences                   Preferences
	configPath                    string
	records                       map[string]PhotoRecord
}
type meta struct {
	Path      string             `json:"path"`
	Date      string             `json:"date"`
	Subsecond string             `json:"subsecond"`
	Model     string             `json:"model"`
	Capture   map[string]float64 `json:"capture,omitempty"`
	Width     int                `json:"width"`
	Height    int                `json:"height"`
	Error     string             `json:"error"`
	Sequence  Sequence           `json:"sequence"`
}

var extensions = map[string]bool{".orf": true, ".dng": true, ".pef": true, ".jpg": true, ".jpeg": true, ".png": true, ".heic": true, ".heif": true, ".tif": true, ".tiff": true, ".cr2": true, ".cr3": true, ".nef": true, ".arw": true, ".raf": true, ".rw2": true}

func supported(name string) bool { return extensions[strings.ToLower(filepath.Ext(name))] }
func raw(name string) bool {
	e := strings.ToLower(filepath.Ext(name))
	return e != ".jpg" && e != ".jpeg" && e != ".png" && e != ".heic" && e != ".heif" && e != ".tif" && e != ".tiff"
}
func identifier(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:12]) }
func parseTime(m meta, fallback time.Time) (time.Time, string) {
	t, err := time.ParseInLocation("2006:01:02 15:04:05", m.Date, time.Local)
	if err != nil {
		return fallback, "file modification time"
	}
	sub := strings.TrimPrefix(m.Subsecond, ".")
	if sub != "" {
		if n, err := strconv.ParseFloat("0."+sub, 64); err == nil && n >= 0 && n < 1 {
			t = t.Add(time.Duration(n * 1e9))
		}
	}
	return t, "capture time"
}
func newApp(dir string) (*App, error) {
	configPath, err := preferencePath()
	if err != nil {
		return nil, err
	}
	prefs, err := readPreferences(configPath)
	if err != nil {
		return nil, err
	}
	if dir == "" {
		dir = prefs.LastFolder
	}
	cache, err := os.MkdirTemp("", "burstpick-")
	if err != nil {
		return nil, err
	}
	helper := filepath.Join(cache, "image-helper")
	b, err := assets.ReadFile("native/helper")
	if err != nil {
		return nil, err
	}
	if err = os.WriteFile(helper, b, 0700); err != nil {
		return nil, err
	}
	secret := make([]byte, 32)
	if _, err = rand.Read(secret); err != nil {
		return nil, err
	}
	a := &App{cache: cache, helper: helper, token: hex.EncodeToString(secret), initial: dir, photos: map[string]*Photo{}, state: State{Gap: defaultBurstSpan, AdjacentGap: defaultAdjacentGap, Groups: []Group{}, Warnings: []string{}}, workers: make(chan struct{}, 3)}
	a.preferences = prefs
	a.configPath = configPath
	a.records = map[string]PhotoRecord{}
	a.state.Gap = prefs.Settings.Gap
	a.state.AdjacentGap = prefs.Settings.AdjacentGap
	a.picker = a.nativePicker
	a.trashMover = a.nativeTrash
	return a, nil
}
func (a *App) nativePicker(ctx context.Context, initial string) (string, error) {
	cmd := exec.CommandContext(ctx, a.helper, "choose-folder", initial)
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("folder picker unavailable: %v %s", err, stderr.String())
	}
	var result struct {
		Folder    string `json:"folder"`
		Cancelled bool   `json:"cancelled"`
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		return "", fmt.Errorf("invalid folder picker response: %w", err)
	}
	if result.Cancelled {
		return "", nil
	}
	if result.Folder == "" || !filepath.IsAbs(result.Folder) {
		return "", errors.New("folder picker did not return an absolute folder path")
	}
	return result.Folder, nil
}
func trashRoot(folder string) string { return filepath.Join(folder, ".burstpick-trash") }
func safeRoot(folder string) error {
	inf, err := os.Lstat(trashRoot(folder))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !inf.IsDir() || inf.Mode()&os.ModeSymlink != 0 {
		return errors.New("trash path must be a real directory")
	}
	return nil
}

type Batch struct {
	Names []string          `json:"names"`
	Moves map[string]string `json:"moves,omitempty"`
}

func batches(folder string) []string {
	if safeRoot(folder) != nil {
		return nil
	}
	entries, _ := os.ReadDir(trashRoot(folder))
	out := []string{}
	for _, e := range entries {
		if e.IsDir() && e.Type()&os.ModeSymlink == 0 && strings.HasPrefix(e.Name(), "batch-") {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}
func readBatch(folder, batch string) (Batch, error) {
	var b Batch
	if filepath.Base(batch) != batch {
		return b, errors.New("invalid batch")
	}
	path := filepath.Join(trashRoot(folder), batch, "manifest.json")
	inf, err := os.Lstat(path)
	if err != nil {
		return b, err
	}
	if !inf.Mode().IsRegular() {
		return b, errors.New("invalid manifest")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return b, err
	}
	if err = json.Unmarshal(data, &b); err != nil {
		return b, err
	}
	for _, name := range b.Names {
		if name == "" || filepath.Base(name) != name || name == "." || name == ".." || (!supported(name) && !auxiliary(name)) {
			return b, errors.New("invalid trash filename")
		}
		if len(b.Moves) > 0 && !systemTrashPath(b.Moves[name]) {
			return b, errors.New("invalid system Trash path")
		}
	}
	return b, nil
}
func trashCount(folder string) int {
	n := 0
	for _, name := range batches(folder) {
		if b, err := readBatch(folder, name); err == nil {
			for _, file := range b.Names {
				path := filepath.Join(trashRoot(folder), name, file)
				if len(b.Moves) > 0 {
					path = b.Moves[file]
				}
				if _, err := os.Lstat(path); err == nil {
					n++
				}
			}
		}
	}
	return n
}
func (a *App) trash(ids []string) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(ids) == 0 {
		return 0, errors.New("no photos selected for deletion")
	}
	if err := safeRoot(a.state.Folder); err != nil {
		return 0, err
	}
	names := []string{}
	imageCount := 0
	inventoryPaths, inventory, err := readImageInventory(a.state.Folder)
	if err != nil {
		return 0, err
	}
	sidecars := sidecarsByStem(inventoryPaths, inventory)
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			return 0, errors.New("duplicate photo ID")
		}
		seen[id] = true
		p, ok := a.photos[id]
		if !ok {
			return 0, errors.New("photo is no longer in this scan")
		}
		if p.Decision != DecisionDelete {
			return 0, errors.New("only photos explicitly marked Delete can be moved to trash")
		}
		for _, name := range p.Files {
			path := filepath.Join(a.state.Folder, name)
			inf, err := os.Lstat(path)
			if err != nil {
				return 0, err
			}
			s := p.stamps[name]
			if !inf.Mode().IsRegular() || inf.Size() != s.Size || inf.ModTime().UnixNano() != s.Mod {
				return 0, errors.New("file changed since scanning; reload before deleting")
			}
			names = append(names, name)
			imageCount++
		}
		stem := strings.TrimSuffix(p.Name, filepath.Ext(p.Name))
		// Re-read at deletion time: editors may create/update companions after
		// the scan. Only exact-name, regular files in this folder qualify.
		names = append(names, sidecars[stem]...)
	}
	root := trashRoot(a.state.Folder)
	if err := os.MkdirAll(root, 0700); err != nil {
		return 0, err
	}
	dest, err := os.MkdirTemp(root, "batch-"+time.Now().UTC().Format("20060102T150405.000000000")+"-")
	if err != nil {
		return 0, err
	}
	paths := []string{}
	for _, name := range names {
		paths = append(paths, filepath.Join(a.state.Folder, name))
	}
	moves, err := a.trashMover(paths)
	if err != nil {
		os.RemoveAll(dest)
		return 0, err
	}
	byName := map[string]string{}
	for _, move := range moves {
		if filepath.Dir(move.From) != a.state.Folder || !systemTrashPath(move.To) {
			return 0, errors.New("unexpected system Trash result")
		}
		byName[filepath.Base(move.From)] = move.To
	}
	if len(byName) != len(names) {
		return 0, errors.New("incomplete system Trash result")
	}
	manifest, _ := json.Marshal(Batch{Names: names, Moves: byName})
	if err = os.WriteFile(filepath.Join(dest, "manifest.json"), manifest, 0600); err != nil {
		for _, move := range moves {
			_ = os.Rename(move.To, move.From)
		}
		os.RemoveAll(dest)
		return 0, err
	}
	for _, id := range ids {
		delete(a.photos, id)
	}
	a.state.Groups = groupsFor(a.photos, a.state.Gap, a.state.AdjacentGap)
	a.state.FileCount -= imageCount
	a.state.TrashCount = trashCount(a.state.Folder)
	return len(names), nil
}
func (a *App) restore() error {
	a.mu.Lock()
	folder := a.state.Folder
	gap := a.state.Gap
	a.mu.Unlock()
	if folder == "" {
		return errors.New("open a folder first")
	}
	if err := safeRoot(folder); err != nil {
		return err
	}
	bs := batches(folder)
	if len(bs) == 0 {
		return errors.New("trash is empty")
	}
	batch := bs[len(bs)-1]
	b, err := readBatch(folder, batch)
	if err != nil {
		return err
	}
	dir := filepath.Join(trashRoot(folder), batch)
	source := func(name string) string {
		if len(b.Moves) > 0 {
			return b.Moves[name]
		}
		return filepath.Join(dir, name)
	}
	for _, name := range b.Names {
		if _, err = os.Lstat(filepath.Join(folder, name)); !os.IsNotExist(err) {
			return fmt.Errorf("restore would overwrite %s", name)
		}
		inf, e := os.Lstat(source(name))
		if e != nil {
			return e
		}
		if !inf.Mode().IsRegular() {
			return errors.New("invalid file in trash")
		}
	}
	moved := []string{}
	for _, name := range b.Names {
		if err = os.Rename(source(name), filepath.Join(folder, name)); err != nil {
			for _, done := range moved {
				_ = os.Rename(filepath.Join(folder, done), source(done))
			}
			return err
		}
		moved = append(moved, name)
	}
	if err = os.RemoveAll(dir); err != nil {
		return err
	}
	return a.scan(folder, gap)
}
func respond(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(400)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1024*1024)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		fail(w, err)
		return false
	}
	return true
}
func (a *App) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		b, _ := assets.ReadFile("web/index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(b)
	})
	sub, _ := fs.Sub(assets, "web")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(sub))))
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) { a.mu.Lock(); defer a.mu.Unlock(); respond(w, a.state) })
	mux.HandleFunc("GET /api/changes", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		respond(w, map[string]any{"revision": a.state.Revision, "folder": a.state.Folder, "scanning": a.state.Scanning})
	})
	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		respond(w, map[string]any{"initialFolder": a.initial, "settings": a.preferences.Settings})
	})
	mux.HandleFunc("POST /api/settings", func(w http.ResponseWriter, r *http.Request) {
		var q Settings
		if !decode(w, r, &q) {
			return
		}
		a.op.Lock()
		defer a.op.Unlock()
		if err := a.updateSettings(q); err != nil {
			fail(w, err)
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		respond(w, map[string]any{"settings": a.preferences.Settings, "state": a.state})
	})
	mux.HandleFunc("POST /api/choose-folder", func(w http.ResponseWriter, r *http.Request) {
		a.op.Lock()
		defer a.op.Unlock()
		a.mu.Lock()
		initial := a.state.Folder
		if initial == "" {
			initial = a.initial
		}
		a.mu.Unlock()
		folder, err := a.picker(r.Context(), initial)
		if err != nil {
			fail(w, err)
			return
		}
		respond(w, map[string]any{"folder": folder, "cancelled": folder == ""})
	})
	mux.HandleFunc("POST /api/open-folder", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Gap float64 }
		if !decode(w, r, &q) {
			return
		}
		if q.Gap < 0.05 || q.Gap > 30 || math.IsNaN(q.Gap) || math.IsInf(q.Gap, 0) {
			fail(w, errors.New("burst gap must be between 0.05 and 30 seconds"))
			return
		}
		a.op.Lock()
		defer a.op.Unlock()
		a.mu.Lock()
		initial := a.state.Folder
		if initial == "" {
			initial = a.initial
		}
		a.mu.Unlock()
		folder, err := a.picker(r.Context(), initial)
		if err != nil {
			fail(w, err)
			return
		}
		if folder == "" {
			respond(w, map[string]bool{"cancelled": true})
			return
		}
		if err = a.scan(folder, q.Gap); err != nil {
			fail(w, err)
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		respond(w, map[string]any{"cancelled": false, "state": a.state})
	})
	mux.HandleFunc("POST /api/scan", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Folder string
			Gap    float64
		}
		if !decode(w, r, &q) {
			return
		}
		a.op.Lock()
		defer a.op.Unlock()
		if q.Folder == "" {
			fail(w, errors.New("enter an absolute folder path"))
			return
		}
		if err := a.scan(q.Folder, q.Gap); err != nil {
			fail(w, err)
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		respond(w, a.state)
	})
	mux.HandleFunc("POST /api/selection", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Folder, ID string }
		if !decode(w, r, &q) {
			return
		}
		a.op.Lock()
		defer a.op.Unlock()
		a.mu.Lock()
		defer a.mu.Unlock()
		photo := a.photos[q.ID]
		if q.Folder != a.state.Folder || photo == nil {
			fail(w, errors.New("selection no longer belongs to the open folder"))
			return
		}
		if previous := a.state.SelectedPhoto; previous != photo.Name {
			a.state.SelectedPhoto = photo.Name
			if err := a.save(); err != nil {
				a.state.SelectedPhoto = previous
				fail(w, err)
				return
			}
		}
		respond(w, struct{}{})
	})
	mux.HandleFunc("POST /api/decision", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID       string
			IDs      []string
			Decision string
		}
		if !decode(w, r, &q) {
			return
		}
		a.op.Lock()
		defer a.op.Unlock()
		a.mu.Lock()
		defer a.mu.Unlock()
		if !validDecision(q.Decision) {
			fail(w, errors.New("invalid photo decision"))
			return
		}
		ids := q.IDs
		if len(ids) == 0 && q.ID != "" {
			ids = []string{q.ID}
		}
		if len(ids) == 0 {
			fail(w, errors.New("no photos selected"))
			return
		}
		targets := []*Photo{}
		seen := map[string]bool{}
		old := map[*Photo]string{}
		for _, id := range ids {
			p, ok := a.photos[id]
			if !ok || seen[id] {
				fail(w, errors.New("unknown or duplicate photo"))
				return
			}
			seen[id] = true
			targets = append(targets, p)
			old[p] = p.Decision
		}
		if len(targets) == 1 && q.Decision == DecisionKeep && targets[0].Decision != DecisionKeep && a.preferences.Settings.AutoReject {
			p := targets[0]
			for _, g := range a.state.Groups {
				found, hasDecision := false, false
				for _, photo := range g.Photos {
					if photo.ID == p.ID {
						found = true
					}
					if photo.Decision != DecisionUndecided {
						hasDecision = true
					}
				}
				if found {
					if !hasDecision {
						for _, photo := range g.Photos {
							if photo.ID != p.ID && photo.Decision == DecisionUndecided {
								old[photo] = photo.Decision
								photo.Decision = DecisionDelete
							}
						}
					}
					break
				}
			}
		}
		for _, p := range targets {
			p.Decision = q.Decision
		}
		if err := a.save(); err != nil {
			for photo, prev := range old {
				photo.Decision = prev
			}
			fail(w, err)
			return
		}
		respond(w, map[string]any{"state": a.state})
	})
	mux.HandleFunc("POST /api/trash", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ IDs []string }
		if !decode(w, r, &q) {
			return
		}
		a.op.Lock()
		defer a.op.Unlock()
		n, err := a.trash(q.IDs)
		if err != nil {
			fail(w, err)
			return
		}
		respond(w, map[string]int{"moved": n})
	})
	mux.HandleFunc("POST /api/restore", func(w http.ResponseWriter, r *http.Request) {
		a.op.Lock()
		defer a.op.Unlock()
		if err := a.restore(); err != nil {
			fail(w, err)
			return
		}
		respond(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /api/preview/{id}", a.previewHandler)
	mux.HandleFunc("POST /api/analyze/{id}", a.analysisHandler)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' blob:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil || (host != "127.0.0.1" && host != "localhost") {
			http.Error(w, "invalid host", 403)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			http.Error(w, "invalid origin", 403)
			return
		}
		if r.URL.Path == "/" && r.URL.Query().Get("token") == a.token {
			http.SetCookie(w, &http.Cookie{Name: "burstpick", Value: a.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		c, err := r.Cookie("burstpick")
		if err != nil || c.Value != a.token {
			http.Error(w, "Open the private URL printed by BurstPick in your terminal.", 403)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
func (a *App) photoCopy(id string) (Photo, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	p, ok := a.photos[id]
	if !ok {
		return Photo{}, errors.New("unknown photo")
	}
	return *p, nil
}
func (a *App) previewHandler(w http.ResponseWriter, r *http.Request) {
	p, err := a.photoCopy(r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	size := 1000
	if r.URL.Query().Get("thumb") == "1" {
		size = 160
	}
	if r.URL.Query().Get("large") == "1" {
		size = 3000
	}
	if r.URL.Query().Get("full") == "1" {
		size = max(p.Width, p.Height)
		if size <= 0 {
			size = 12000
		}
	}
	s := p.stamps[p.Name]
	key := identifier(fmt.Sprintf("%s:%d:%d:%d", p.path, s.Size, s.Mod, size))
	dest := filepath.Join(a.cache, key+".jpg")
	a.workers <- struct{}{}
	defer func() { <-a.workers }()
	if _, err = os.Stat(dest); err != nil {
		tmp, err := os.CreateTemp(a.cache, "preview-*.jpg")
		if err != nil {
			fail(w, err)
			return
		}
		temp := tmp.Name()
		tmp.Close()
		defer os.Remove(temp)
		out, err := exec.CommandContext(r.Context(), a.helper, "preview", p.path, temp, strconv.Itoa(size)).CombinedOutput()
		if err != nil {
			fail(w, fmt.Errorf("preview unavailable: %s", out))
			return
		}
		if err = os.Rename(temp, dest); err != nil {
			fail(w, err)
			return
		}
	}
	w.Header().Set("Content-Type", "image/jpeg")
	http.ServeFile(w, r, dest)
}
func (a *App) analysisHandler(w http.ResponseWriter, r *http.Request) {
	var q struct{ Region []float64 }
	if !decode(w, r, &q) {
		return
	}
	p, err := a.photoCopy(r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	args := []string{"analyze", p.path}
	if len(q.Region) > 0 {
		fail(w, errors.New("manual focus regions are no longer supported"))
		return
	}
	a.workers <- struct{}{}
	defer func() { <-a.workers }()
	cmd := exec.CommandContext(r.Context(), a.helper, args...)
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err = cmd.Run(); err != nil {
		fail(w, fmt.Errorf("analysis unavailable: %s", stderr.String()))
		return
	}
	var result Analysis
	if err = json.Unmarshal(out.Bytes(), &result); err != nil {
		fail(w, err)
		return
	}
	if !validAnalysis(&result) {
		fail(w, errors.New("invalid analysis result"))
		return
	}
	a.op.Lock()
	defer a.op.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	current, ok := a.photos[p.ID]
	if !ok || current.path != p.path || current.stamps[p.Name] != p.stamps[p.Name] {
		fail(w, errors.New("folder or file changed during analysis"))
		return
	}
	if !sameRegion(current.AnalysisRegion, p.AnalysisRegion) {
		fail(w, errors.New("analysis region changed during analysis"))
		return
	}
	info, statErr := os.Lstat(p.path)
	s := p.stamps[p.Name]
	if statErr != nil || !info.Mode().IsRegular() || info.Size() != s.Size || info.ModTime().UnixNano() != s.Mod {
		fail(w, errors.New("file changed during analysis; reload the folder"))
		return
	}
	previous, previousRegion := current.Analysis, current.AnalysisRegion
	current.Analysis = &result
	current.AnalysisRegion = q.Region
	if err := a.save(); err != nil {
		current.Analysis = previous
		current.AnalysisRegion = previousRegion
		fail(w, fmt.Errorf("save analysis: %w", err))
		return
	}
	respond(w, result)
}
func main() {
	folder := flag.String("folder", "", "initial photo folder (top level only)")
	port := flag.Int("port", 0, "localhost port; 0 selects an available port")
	noOpen := flag.Bool("no-open", false, "print the URL without opening a browser")
	flag.Parse()
	if *folder == "" && flag.NArg() > 0 {
		*folder = flag.Arg(0)
	}
	a, err := newApp(*folder)
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(a.cache)
	watchContext, stopWatching := context.WithCancel(context.Background())
	defer stopWatching()
	go a.watchFolders(watchContext)
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		log.Fatal(err)
	}
	url := "http://" + listener.Addr().String() + "/?token=" + a.token
	fmt.Printf("BurstPick — local photo culling\n%s\nFiles stay on this Mac. Ctrl+C to stop.\n", url)
	server := &http.Server{Handler: a.handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	go func() { <-signals; _ = server.Close() }()
	if !*noOpen {
		_ = exec.Command("open", url).Start()
	}
	if err = server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Print(err)
	}
}
