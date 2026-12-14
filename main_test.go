package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGroupBoundaries(t *testing.T) {
	base := time.Date(2026, 12, 12, 15, 0, 0, 0, time.Local)
	photos := map[string]*Photo{}
	for i, offset := range []float64{0, .1, .3, 3, 10, 10.2} {
		id := fmt.Sprint(i)
		photos[id] = &Photo{ID: id, Name: id, Time: base.Add(time.Duration(offset * 1e9)), TimeSource: "capture time"}
	}
	gs := groupsFor(photos, .8)
	if len(gs) != 3 || len(gs[0].Photos) != 3 || gs[1].Burst || len(gs[2].Photos) != 2 {
		t.Fatalf("unexpected grouping: %+v", gs)
	}
	// Exactly the threshold stays together, and equal-time filenames are deterministic.
	photos = map[string]*Photo{"b": {ID: "b", Name: "b", Time: base, TimeSource: "capture time"}, "a": {ID: "a", Name: "a", Time: base, TimeSource: "capture time"}, "c": {ID: "c", Name: "c", Time: base.Add(time.Second), TimeSource: "capture time"}}
	gs = groupsFor(photos, 1)
	if len(gs) != 1 || gs[0].Photos[0].Name != "a" {
		t.Fatal(gs)
	}
	photos["c"].TimeSource = "file modification time"
	if len(groupsFor(photos, 1)) != 2 {
		t.Fatal("must not mix capture time and fallback time")
	}
}
func TestCaptureTime(t *testing.T) {
	fallback := time.Now()
	got, source := parseTime(meta{Date: "2026:12:12 15:00:00", Subsecond: "125"}, fallback)
	if got.Nanosecond() != 125000000 || source != "capture time" {
		t.Fatal(got, source)
	}
	got, source = parseTime(meta{}, fallback)
	if !got.Equal(fallback) || source == "capture time" {
		t.Fatal(got, source)
	}
}
func TestExtensions(t *testing.T) {
	for _, s := range []string{"A.ORF", "A.DNG", "A.PEF", "a.jpeg", "a.HEIC"} {
		if !supported(s) {
			t.Fatal(s)
		}
	}
	if supported("a.txt") {
		t.Fatal("text supported")
	}
}

// Generate a real JPEG with EXIF capture time using only the Go standard library.
func makeJPEG(t *testing.T, path, date string, blur bool) {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, 640, 480))
	for y := 0; y < 480; y++ {
		for x := 0; x < 640; x++ {
			v := uint8(110)
			if !blur {
				v = uint8(((x/8 + y/8) % 2) * 230)
			}
			im.Set(x, y, color.RGBA{v, v, v, 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, im, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	data := b.Bytes()
	if date != "" {
		// TIFF root IFD points to an EXIF IFD containing DateTimeOriginal.
		value := append([]byte(date), 0)
		var ti bytes.Buffer
		ti.Write([]byte{'I', 'I', 42, 0, 8, 0, 0, 0})
		_ = binary.Write(&ti, binary.LittleEndian, uint16(1))
		_ = binary.Write(&ti, binary.LittleEndian, uint16(0x8769))
		_ = binary.Write(&ti, binary.LittleEndian, uint16(4))
		_ = binary.Write(&ti, binary.LittleEndian, uint32(1))
		_ = binary.Write(&ti, binary.LittleEndian, uint32(26))
		_ = binary.Write(&ti, binary.LittleEndian, uint32(0))
		_ = binary.Write(&ti, binary.LittleEndian, uint16(1))
		_ = binary.Write(&ti, binary.LittleEndian, uint16(0x9003))
		_ = binary.Write(&ti, binary.LittleEndian, uint16(2))
		_ = binary.Write(&ti, binary.LittleEndian, uint32(len(value)))
		_ = binary.Write(&ti, binary.LittleEndian, uint32(44))
		_ = binary.Write(&ti, binary.LittleEndian, uint32(0))
		ti.Write(value)
		payload := append([]byte{'E', 'x', 'i', 'f', 0, 0}, ti.Bytes()...)
		var out bytes.Buffer
		out.Write(data[:2])
		out.Write([]byte{255, 225})
		_ = binary.Write(&out, binary.BigEndian, uint16(len(payload)+2))
		out.Write(payload)
		out.Write(data[2:])
		data = out.Bytes()
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}
func testApp(t *testing.T) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	dir, _ = filepath.EvalSymlinks(dir)
	t.Setenv("BURSTPICK_CONFIG_DIR", t.TempDir())
	a, err := newApp("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(a.cache) })
	trashDir := filepath.Join(t.TempDir(), ".Trash")
	os.Mkdir(trashDir, 0700)
	a.trashMover = func(paths []string) ([]TrashMove, error) {
		moves := []TrashMove{}
		for _, path := range paths {
			target := filepath.Join(trashDir, identifier(path)+"-"+filepath.Base(path))
			if err := os.Rename(path, target); err != nil {
				return nil, err
			}
			moves = append(moves, TrashMove{From: path, To: target})
		}
		return moves, nil
	}
	return a, dir
}
func addPhoto(t *testing.T, a *App, dir, name string, keep bool) *Photo {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("original "+name), 0600); err != nil {
		t.Fatal(err)
	}
	inf, _ := os.Stat(path)
	p := &Photo{ID: identifier(path), Name: name, Files: []string{name}, path: path, Decision: DecisionDelete, Time: time.Now(), TimeSource: "capture time", stamps: map[string]stamp{name: {inf.Size(), inf.ModTime().UnixNano()}}}
	if keep {
		p.Decision = DecisionKeep
	}
	a.photos[p.ID] = p
	a.state.Folder = dir
	a.state.Gap = 1.2
	a.state.FileCount++
	a.state.Groups = groupsFor(a.photos, 1.2)
	if err := a.save(); err != nil {
		t.Fatal(err)
	}
	return p
}
func TestScanAndPersistence(t *testing.T) {
	a, dir := testApp(t)
	makeJPEG(t, filepath.Join(dir, "a.jpg"), "2026:12:12 15:00:00", false)
	makeJPEG(t, filepath.Join(dir, "b.jpg"), "2026:12:12 15:00:01", false)
	makeJPEG(t, filepath.Join(dir, "single.jpg"), "2026:12:12 15:01:00", false)
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("ignore"), 0600)
	os.Symlink(filepath.Join(dir, "a.jpg"), filepath.Join(dir, "link.jpg"))
	os.Mkdir(filepath.Join(dir, "nested"), 0700)
	makeJPEG(t, filepath.Join(dir, "nested", "ignored.jpg"), "", false)
	if err := a.scan(dir, 1.2); err != nil {
		t.Fatal(err)
	}
	if a.state.FileCount != 3 || len(a.state.Groups) != 2 || !a.state.Groups[0].Burst {
		t.Fatalf("bad scan: %+v", a.state)
	}
	p := a.state.Groups[0].Photos[0]
	p.Decision = DecisionKeep
	if err := a.save(); err != nil {
		t.Fatal(err)
	}
	if err := a.scan(dir, 1.2); err != nil {
		t.Fatal(err)
	}
	if a.photos[p.ID].Decision != DecisionKeep {
		t.Fatal("keeper not persisted")
	}
	if err := a.scan(dir, 0); err == nil {
		t.Fatal("invalid gap accepted")
	}
}
func TestRawJPEGPairing(t *testing.T) {
	a, dir := testApp(t)
	makeJPEG(t, filepath.Join(dir, "pair.ORF"), "2026:12:12 15:00:00", false)
	makeJPEG(t, filepath.Join(dir, "pair.JPG"), "2026:12:12 15:00:00", false)
	if err := a.scan(dir, 1.2); err != nil {
		t.Fatal(err)
	}
	if len(a.photos) != 1 || a.state.FileCount != 2 {
		t.Fatal(a.state)
	}
	p := a.state.Groups[0].Photos[0]
	if p.Name != "pair.ORF" || len(p.Files) != 2 || a.state.Groups[0].Burst {
		t.Fatal("pair counted as burst")
	}
	p.Decision = DecisionDelete
	if _, err := a.trash([]string{p.ID}); err != nil {
		t.Fatal(err)
	}
	if trashCount(dir) != 2 {
		t.Fatal("pair not trashed together")
	}
	if err := a.restore(); err != nil {
		t.Fatal(err)
	}
	if len(a.photos) != 1 {
		t.Fatal("restore pair")
	}
}
func TestDeleteRestoreAndEmpty(t *testing.T) {
	a, dir := testApp(t)
	p := addPhoto(t, a, dir, "reject.ORF", false)
	kept := addPhoto(t, a, dir, "keep.DNG", true)
	if _, err := a.trash([]string{kept.ID}); err == nil {
		t.Fatal("deleted keeper")
	}
	if _, err := a.trash([]string{p.ID, p.ID}); err == nil {
		t.Fatal("duplicate accepted")
	}
	if _, err := a.trash([]string{p.ID, "unknown"}); err == nil {
		t.Fatal("unknown accepted")
	}
	if _, err := os.Stat(p.path); err != nil {
		t.Fatal("partial validation deleted a file")
	}
	if n, err := a.trash([]string{p.ID}); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if _, err := os.Stat(p.path); !os.IsNotExist(err) {
		t.Fatal("reject not moved")
	}
	if trashCount(dir) != 1 {
		t.Fatal("missing batch")
	}
	// Collision must not overwrite any original.
	os.WriteFile(p.path, []byte("replacement"), 0600)
	if err := a.restore(); err == nil {
		t.Fatal("overwrite permitted")
	}
	os.Remove(p.path)
	if err := a.restore(); err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(p.path)
	if string(content) != "original reject.ORF" {
		t.Fatal("restore changed bytes")
	}
	if trashCount(dir) != 0 {
		t.Fatal("trash count")
	}
	// Scan restored the fixtures, which are intentionally not real RAW images.
	p = a.photos[p.ID]
	if p == nil {
		t.Fatal("missing restored item")
	}
	if _, err := a.trash([]string{p.ID}); err != nil {
		t.Fatal(err)
	}
	if err := a.restore(); err != nil {
		t.Fatal(err)
	}
	if trashCount(dir) != 0 {
		t.Fatal("not emptied")
	}
	if _, err := os.Stat(kept.path); err != nil {
		t.Fatal("kept original missing")
	}
}
func TestTrashSafety(t *testing.T) {
	t.Run("changed file", func(t *testing.T) {
		a, dir := testApp(t)
		p := addPhoto(t, a, dir, "a.ORF", false)
		os.WriteFile(p.path, []byte("changed"), 0600)
		if _, err := a.trash([]string{p.ID}); err == nil {
			t.Fatal("changed file deleted")
		}
	})
	t.Run("symlink trash", func(t *testing.T) {
		a, dir := testApp(t)
		p := addPhoto(t, a, dir, "a.DNG", false)
		other := t.TempDir()
		os.Symlink(other, trashRoot(dir))
		if _, err := a.trash([]string{p.ID}); err == nil {
			t.Fatal("symlink trash accepted")
		}
		if err := a.restore(); err == nil {
			t.Fatal("symlink empty accepted")
		}
	})
	t.Run("malicious manifest", func(t *testing.T) {
		_, dir := testApp(t)
		batch := filepath.Join(trashRoot(dir), "batch-test")
		os.MkdirAll(batch, 0700)
		os.WriteFile(filepath.Join(batch, "manifest.json"), []byte(`{"names":["../victim.ORF"]}`), 0600)
		if _, err := readBatch(dir, "batch-test"); err == nil {
			t.Fatal("traversal accepted")
		}
	})
}
func request(a *App, method, path, body, cookie, origin, host string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:8765"+path, strings.NewReader(body))
	r.Host = host
	if cookie != "" {
		r.Header.Set("Cookie", "burstpick="+cookie)
	}
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	w := httptest.NewRecorder()
	a.handler().ServeHTTP(w, r)
	return w
}
func TestHTTPBoundaries(t *testing.T) {
	a, dir := testApp(t)
	for _, v := range []struct{ cookie, origin, host string }{{"", "", "127.0.0.1:8765"}, {a.token, "https://evil.example", "127.0.0.1:8765"}, {a.token, "", "evil.example:8765"}} {
		if got := request(a, "GET", "/api/state", "", v.cookie, v.origin, v.host).Code; got != 403 {
			t.Fatal(got)
		}
	}
	if w := request(a, "GET", "/?token="+a.token, "", "", "", "127.0.0.1:8765"); w.Code != 303 || len(w.Result().Cookies()) != 1 {
		t.Fatal("login", w.Code)
	}
	if w := request(a, "GET", "/api/state", "", a.token, "", "127.0.0.1:8765"); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w := request(a, "POST", "/api/scan", `{"folder":`+fmt.Sprintf("%q", dir)+`,"gap":1.2}`, a.token, "", "127.0.0.1:8765"); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := request(a, "POST", "/api/empty-trash", `{"confirm":"yes"}`, a.token, "", "127.0.0.1:8765"); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := request(a, "POST", "/api/decision", `{"id":"unknown","decision":"keep"}`, a.token, "", "127.0.0.1:8765"); w.Code != 400 {
		t.Fatal(w.Code)
	}
}
func TestOpenFolder(t *testing.T) {
	a, dir := testApp(t)
	makeJPEG(t, filepath.Join(dir, "photo.jpg"), "2026:12:12 15:00:00", false)
	a.initial = dir
	calls := 0
	a.picker = func(ctx context.Context, initial string) (string, error) {
		calls++
		if initial != dir {
			t.Fatalf("wrong initial directory: %s", initial)
		}
		return dir, nil
	}
	w := request(a, "POST", "/api/open-folder", `{"gap":1.2}`, "", "", "127.0.0.1:8765")
	if w.Code != 403 || calls != 0 {
		t.Fatal("unauthenticated picker opened")
	}
	w = request(a, "POST", "/api/open-folder", `{"gap":0}`, a.token, "", "127.0.0.1:8765")
	if w.Code != 400 || calls != 0 {
		t.Fatal("invalid gap opened picker")
	}
	w = request(a, "POST", "/api/open-folder", `{"gap":1.2}`, a.token, "", "127.0.0.1:8765")
	var result struct {
		Cancelled bool
		State     State
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Cancelled || result.State.FileCount != 1 || calls != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
	p := a.state.Groups[0].Photos[0]
	p.Decision = DecisionKeep
	// Cancel must preserve the open folder, grouping, and keeper choices.
	a.picker = func(ctx context.Context, initial string) (string, error) {
		if initial != dir {
			t.Fatalf("picker did not reopen current folder: %s", initial)
		}
		return "", nil
	}
	w = request(a, "POST", "/api/open-folder", `{"gap":2}`, a.token, "", "127.0.0.1:8765")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"cancelled":true`) || a.state.Gap != 1.2 || a.photos[p.ID].Decision != DecisionKeep {
		t.Fatal("cancel changed state", w.Body.String())
	}
	a.picker = func(context.Context, string) (string, error) { return "", errors.New("test picker failure") }
	w = request(a, "POST", "/api/open-folder", `{"gap":1.2}`, a.token, "", "127.0.0.1:8765")
	if w.Code != 400 || a.photos[p.ID].Decision != DecisionKeep {
		t.Fatal("picker failure changed state")
	}
}
func TestAnalysisRegionValidation(t *testing.T) {
	a, dir := testApp(t)
	p := addPhoto(t, a, dir, "photo.jpg", false)
	for _, region := range []string{"[0,0,0,1]", "[-1,0,1,1]", "[0.9,0,0.5,1]", "[1,2]"} {
		w := request(a, "POST", "/api/analyze/"+p.ID, `{"region":`+region+`}`, a.token, "", "127.0.0.1:8765")
		if w.Code != 400 {
			t.Fatal(region, w.Code)
		}
	}
}
func runNative(a *App, args ...string) ([]byte, error) {
	return exec.Command(a.helper, args...).CombinedOutput()
}
func TestNativeFocus(t *testing.T) {
	if os.Getenv("BURSTPICK_NATIVE_TESTS") == "" {
		t.Skip("set BURSTPICK_NATIVE_TESTS=1 for native rendering tests")
	}
	a, dir := testApp(t)
	makeJPEG(t, filepath.Join(dir, "sharp.jpg"), "", false)
	makeJPEG(t, filepath.Join(dir, "soft.jpg"), "", true)
	scores := []float64{}
	for _, name := range []string{"sharp.jpg", "soft.jpg"} {
		out, err := runNative(a, "analyze", filepath.Join(dir, name), "0.1", "0.1", "0.8", "0.8")
		if err != nil {
			t.Fatal(err, string(out))
		}
		var r struct{ Sharpness float64 }
		if err = json.Unmarshal(out, &r); err != nil {
			t.Fatal(err)
		}
		scores = append(scores, r.Sharpness)
	}
	if scores[0] <= scores[1]*5 || scores[0] < 10 {
		t.Fatal("focus ranking", scores)
	}
}
