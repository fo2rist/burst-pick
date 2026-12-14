package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func sequenceTIFF(order binary.ByteOrder, ricoh bool) []byte {
	b := make([]byte, 256)
	marker := "II"
	if order == binary.BigEndian {
		marker = "MM"
	}
	copy(b, marker)
	order.PutUint16(b[2:], 42)
	order.PutUint32(b[4:], 8)
	put := func(at int, tag, typ uint16, count, val uint32) {
		order.PutUint16(b[at:], tag)
		order.PutUint16(b[at+2:], typ)
		order.PutUint32(b[at+4:], count)
		order.PutUint32(b[at+8:], val)
	}
	order.PutUint16(b[8:], 1)
	if ricoh {
		put(10, 0xc634, 1, 192, 64)
		copy(b[64:], "RICOH\x00"+marker)
		order.PutUint16(b[72:], 1)
		put(74, 0x34, 1, 4, 0)
		b[82] = 1
	} else {
		put(10, 0x8769, 4, 1, 26)
		order.PutUint16(b[26:], 1)
		put(28, 0x927c, 7, 192, 64)
		copy(b[64:], "OLYMPUS\x00"+marker)
		order.PutUint16(b[76:], 1)
		put(78, 0x2020, 13, 1, 40)
		order.PutUint16(b[104:], 1)
		put(106, 0x600, 3, 5, 80)
		order.PutUint16(b[144:], 1)
		order.PutUint16(b[146:], 3)
	}
	return b
}
func TestSequenceTIFFAndJPEG(t *testing.T) {
	for _, order := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		for _, ricoh := range []bool{false, true} {
			for _, jpeg := range []bool{false, true} {
				b := sequenceTIFF(order, ricoh)
				if jpeg {
					n := len(b) + 8
					b = append([]byte{0xff, 0xd8, 0xff, 0xe1, byte(n >> 8), byte(n), 'E', 'x', 'i', 'f', 0, 0}, b...)
					b = append(b, 0xff, 0xd9)
				}
				p := filepath.Join(t.TempDir(), "test")
				os.WriteFile(p, b, 0600)
				s := readSequence(p)
				if s.Mode != "continuous" || (!ricoh && s.Shot != 3) || (ricoh && s.Source != "ricoh") {
					t.Fatalf("%v ricoh=%v jpeg=%v: %+v", order, ricoh, jpeg, s)
				}
			}
		}
	}
}
func TestSequenceMalformed(t *testing.T) {
	b := sequenceTIFF(binary.LittleEndian, false)
	p := filepath.Join(t.TempDir(), "broken")
	for i := 0; i < len(b); i++ {
		os.WriteFile(p, b[:i], 0600)
		if s := readSequence(p); s.Source != "" {
			t.Fatal("accepted truncated MakerNote", i, s)
		}
	}
	for _, off := range []int{4, 8, 18, 36, 86, 114} {
		c := append([]byte{}, b...)
		for j := 0; j < 4; j++ {
			c[off+j] = 255
		}
		os.WriteFile(p, c, 0600)
		_ = readSequence(p)
	}
	if s := readSequence(p + "missing"); s.Source != "" {
		t.Fatal(s)
	}
}
func groupingPhotos(times []float64) map[string]*Photo {
	ps := map[string]*Photo{}
	base := time.Date(2026, 12, 12, 15, 0, 0, 0, time.UTC)
	for i, x := range times {
		id := fmt.Sprintf("%03d", i)
		ps[id] = &Photo{ID: id, Name: id, Time: base.Add(time.Duration(x * 1e9)), TimeSource: "capture time", Model: "test"}
	}
	return ps
}
func TestGroupingSpanAndSecondaryGap(t *testing.T) {
	ps := groupingPhotos([]float64{0, .4, .8, 1.2, 1.6})
	g := groupsFor(ps, 1, 1)
	if len(g) != 2 || len(g[0].Photos) != 3 {
		t.Fatal("duration chained beyond first photo", g)
	}
	ps = groupingPhotos([]float64{0, .1, .8, .9})
	if len(groupsFor(ps, 2, .5)) != 2 {
		t.Fatal("adjacent gap ignored")
	}
	ps = groupingPhotos([]float64{0, .05, .10, .4})
	if len(groupsFor(ps, 2, 1)) != 2 {
		t.Fatal("cadence slowdown ignored")
	}
	ps = groupingPhotos([]float64{0, 0, 0, 1})
	if len(groupsFor(ps, 2, 1)) != 1 {
		t.Fatal("whole-second quantization treated as cadence")
	}
}
func TestSequenceOverridesTimeAndResets(t *testing.T) {
	ps := groupingPhotos([]float64{0, .1, 3, 3})
	for i := 0; i < 4; i++ {
		p := ps[fmt.Sprintf("%03d", i)]
		p.Sequence = Sequence{Source: "olympus", Mode: "continuous", Shot: []int{1, 2, 4, 1}[i]}
	}
	g := groupsFor(ps, 1, .5)
	if len(g) != 2 || len(g[0].Photos) != 3 {
		t.Fatal("metadata not authoritative or reset ignored", g)
	}
	ps["002"].Sequence.Mode = "single"
	if len(groupsFor(ps, 5, 5)) != 3 {
		t.Fatal("single-frame joined burst")
	}
	ps = groupingPhotos([]float64{0, .1})
	ps["001"].Model = "another camera"
	if len(groupsFor(ps, 1)) != 2 {
		t.Fatal("mixed cameras")
	}
	ps = groupingPhotos([]float64{0, .1, .2})
	for _, p := range ps {
		p.Sequence = Sequence{Source: "ricoh", Mode: "single"}
	}
	if len(groupsFor(ps, 1)) != 3 {
		t.Fatal("Ricoh singles grouped")
	}
	for _, p := range ps {
		p.Sequence.Mode = "continuous"
	}
	if len(groupsFor(ps, 1)) != 1 {
		t.Fatal("Ricoh continuous fallback failed")
	}
}

// Optional read-only comparison against independently decoded real-file metadata.
func TestRealSequenceMetadata(t *testing.T) {
	ref := os.Getenv("BURSTPICK_METADATA_REFERENCE")
	if ref == "" {
		t.Skip("set BURSTPICK_METADATA_REFERENCE for real-file validation")
	}
	data, err := os.ReadFile(ref)
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct{ SourceFile, DriveMode, DateTimeOriginal, FileName, Model string }
	if err = json.Unmarshal(data, &rows); err != nil {
		t.Fatal(err)
	}
	ps := map[string]*Photo{}
	counts := map[string]int{}
	for _, row := range rows {
		p := row.SourceFile
		if !filepath.IsAbs(p) {
			p = filepath.Join(os.Getenv("BURSTPICK_METADATA_FOLDER"), p)
		}
		got := readSequence(p)
		parts := strings.Fields(row.DriveMode)
		if len(parts) == 0 {
			continue
		}
		mode, _ := strconv.Atoi(parts[0])
		want := "other"
		if mode == 0 {
			want = "single"
		} else if (got.Source == "olympus" && mode == 1) || (got.Source == "ricoh" && mode >= 1 && mode <= 5) {
			want = "continuous"
		}
		if got.Source == "" || got.Mode != want {
			t.Fatalf("%s %+v expected %s from %s", p, got, want, row.DriveMode)
		}
		if got.Source == "olympus" && len(parts) > 1 {
			shot, _ := strconv.Atoi(parts[1])
			if got.Shot != shot {
				t.Fatal(p, got, shot)
			}
		}
		counts[got.Source]++
		tm, _ := time.Parse("2006:01:02 15:04:05", row.DateTimeOriginal)
		ps[p] = &Photo{ID: p, Name: row.FileName, Time: tm, TimeSource: "capture time", Model: row.Model, Sequence: got}
	}
	if _, ok := ps[filepath.Join(os.Getenv("BURSTPICK_METADATA_FOLDER"), "EM520051.ORF")]; ok {
		found := false
		for _, g := range groupsFor(ps, 1, 1) {
			if g.Photos[0].Name == "EM520051.ORF" {
				found = true
				if len(g.Photos) != 3 || g.Photos[2].Name != "EM520053.ORF" {
					t.Fatal("example burst incorrectly grouped", g)
				}
			}
		}
		if !found {
			t.Fatal("example burst missing")
		}
	}
	t.Log("verified native MakerNote decoder against ExifTool", counts)
}

func TestNewOMDetailedDriveMode(t *testing.T) {
	b := sequenceTIFF(binary.LittleEndian, false)
	binary.LittleEndian.PutUint32(b[110:], 6)
	binary.LittleEndian.PutUint16(b[144:], 0)
	binary.LittleEndian.PutUint16(b[154:], 0x49)
	p := filepath.Join(t.TempDir(), "new-om.orf")
	os.WriteFile(p, b, 0600)
	if s := readSequence(p); s.Mode != "continuous" || s.Shot != 3 {
		t.Fatal(s)
	}
}
