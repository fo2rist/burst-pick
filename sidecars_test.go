package main

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestSidecarMatchingAndSafeInventory(t *testing.T) {
	dir := t.TempDir()
	images := []string{"IMG.ORF", "IMG.JPG", "IMG.other.ORF"}
	for _, n := range images {
		os.WriteFile(filepath.Join(dir, n), []byte("image"), 0600)
	}
	want := []string{"IMG.ORF.dop", "IMG.xmp", "IMG.acr", "IMG.afphoto", "IMG.af", "IMG.orf.XMP"}
	unrelated := []string{"IMG2.xmp", "IMG-edited.afphoto", "img.xmp", "IMG.lrcat", "IMG.txt", "orphan.dop", "IMG.ORF.more.dop"}
	for _, n := range append(append([]string{}, want...), unrelated...) {
		os.WriteFile(filepath.Join(dir, n), []byte(n), 0600)
	}
	os.Mkdir(filepath.Join(dir, "IMG.JPG.dop"), 0700)
	outside := filepath.Join(t.TempDir(), "outside")
	os.WriteFile(outside, []byte("outside"), 0600)
	os.Symlink(outside, filepath.Join(dir, "IMG.JPG.xmp"))
	paths, infos, err := readImageInventory(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 3 {
		t.Fatal(paths)
	}
	actual := sidecarsByStem(paths, infos)["IMG"]
	sort.Strings(want)
	if !reflect.DeepEqual(actual, want) {
		t.Fatal(actual, want)
	}
	for _, n := range unrelated {
		if _, ok := infos[filepath.Join(dir, n)]; ok {
			t.Fatal("unrelated file indexed", n)
		}
	}
	if _, ok := infos[filepath.Join(dir, "IMG.JPG.xmp")]; ok {
		t.Fatal("symlink indexed")
	}
	// A fully qualified image filename takes precedence over an ambiguous stem.
	os.WriteFile(filepath.Join(dir, "IMG.ORF.JPG"), []byte("image"), 0600)
	paths, infos, _ = readImageInventory(dir)
	groups := sidecarsByStem(paths, infos)
	if len(groups["IMG.ORF"]) != 0 {
		t.Fatal("sidecar assigned twice", groups)
	}
}
func TestTrashAndUndoIncludeFreshSidecars(t *testing.T) {
	a, dir := testApp(t)
	makeJPEG(t, filepath.Join(dir, "a.jpg"), "2026:12:12 12:00:00", false)
	makeJPEG(t, filepath.Join(dir, "b.jpg"), "2026:12:12 12:00:02", false)
	os.WriteFile(filepath.Join(dir, "a.xmp"), []byte("original"), 0600)
	os.WriteFile(filepath.Join(dir, "b.xmp"), []byte("keep"), 0600)
	if err := a.scan(dir, 1); err != nil {
		t.Fatal(err)
	}
	var p *Photo
	for _, photo := range a.photos {
		if photo.Name == "a.jpg" {
			p = photo
		}
	}
	if len(p.Sidecars) != 1 || len(p.Files) != 1 || a.state.FileCount != 2 {
		t.Fatal(p, a.state.FileCount)
	}
	// Sidecars may be created or edited after scanning; match them at deletion.
	os.WriteFile(filepath.Join(dir, "a.xmp"), []byte("new edits"), 0600)
	os.WriteFile(filepath.Join(dir, "a.jpg.dop"), []byte("DxO"), 0600)
	os.WriteFile(filepath.Join(dir, "a.afphoto"), []byte("Affinity"), 0600)
	choose(t, a, p.ID, DecisionDelete)
	n, err := a.trash([]string{p.ID})
	if err != nil || n != 4 || a.state.FileCount != 1 {
		t.Fatal(n, err, a.state.FileCount)
	}
	for _, name := range []string{"a.jpg", "a.xmp", "a.jpg.dop", "a.afphoto"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatal("file not trashed", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "b.xmp")); err != nil {
		t.Fatal("another photo's sidecar changed", err)
	}
	if err := a.restore(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "a.xmp"))
	if string(data) != "new edits" || a.state.FileCount != 2 {
		t.Fatal("restore lost sidecar edits/count", string(data), a.state.FileCount)
	}
	for _, name := range []string{"a.jpg", "a.xmp", "a.jpg.dop", "a.afphoto"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatal("not restored", name, err)
		}
	}
}
