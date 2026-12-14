package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

type TrashMove struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func systemTrashPath(path string) bool {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return false
	}
	for _, part := range strings.Split(path, string(filepath.Separator)) {
		if part == ".Trash" || part == ".Trashes" {
			return true
		}
	}
	return false
}
func (a *App) nativeTrash(paths []string) ([]TrashMove, error) {
	data, err := json.Marshal(paths)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(a.helper, "trash")
	cmd.Stdin = bytes.NewReader(data)
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err = cmd.Run(); err != nil {
		return nil, fmt.Errorf("move to macOS Trash: %v %s", err, stderr.String())
	}
	var moves []TrashMove
	if err = json.Unmarshal(out.Bytes(), &moves); err != nil {
		return nil, err
	}
	return moves, nil
}
