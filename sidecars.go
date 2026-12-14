package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Match exact image stems, or complete image filenames (DxO's common form).
// Extensions are case-insensitive; stems are exact so case-sensitive volumes
// cannot accidentally associate two differently named photographs.
func auxiliary(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".dop", ".xmp", ".acr", ".afphoto", ".af":
		return true
	}
	return false
}
func normalizedImageName(name string) string {
	ext := filepath.Ext(name)
	return strings.TrimSuffix(name, ext) + strings.ToLower(ext)
}
func sidecarsByStem(images []string, infos map[string]os.FileInfo) map[string][]string {
	stems := map[string]bool{}
	full := map[string]string{}
	for _, path := range images {
		name := filepath.Base(path)
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		stems[stem] = true
		full[normalizedImageName(name)] = stem
	}
	out := map[string][]string{}
	for path := range infos {
		name := filepath.Base(path)
		if !auxiliary(name) {
			continue
		}
		root := strings.TrimSuffix(name, filepath.Ext(name))
		owner, ok := full[normalizedImageName(root)]
		if !ok {
			if !stems[root] {
				continue
			}
			owner = root
		}
		out[owner] = append(out[owner], name)
	}
	for stem := range out {
		sort.Strings(out[stem])
	}
	return out
}
func readImageInventory(folder string) ([]string, map[string]os.FileInfo, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, nil, err
	}
	paths := []string{}
	infos := map[string]os.FileInfo{}
	for _, e := range entries {
		if e.Type()&os.ModeSymlink != 0 || e.IsDir() || (!supported(e.Name()) && !auxiliary(e.Name())) || strings.ContainsAny(e.Name(), "\r\n") {
			continue
		}
		inf, err := e.Info()
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		if !inf.Mode().IsRegular() {
			continue
		}
		p := filepath.Join(folder, e.Name())
		infos[p] = inf
		if supported(e.Name()) {
			paths = append(paths, p)
		}
	}
	matched := map[string]bool{}
	for _, names := range sidecarsByStem(paths, infos) {
		for _, name := range names {
			matched[name] = true
		}
	}
	for path := range infos {
		if auxiliary(path) && !matched[filepath.Base(path)] {
			delete(infos, path)
		}
	}
	return paths, infos, nil
}
