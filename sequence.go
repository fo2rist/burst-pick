package main

// Read only the small TIFF directories we need. Offsets are bounded by the file
// (and the JPEG APP1 segment); unknown/malformed notes fall back to capture time.
// Layouts: ExifTool Olympus.pm CameraSettings 0x0600 and Pentax.pm 0x0034.
import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
)

type Sequence struct {
	Source string `json:"source,omitempty"`
	Mode   string `json:"mode,omitempty"`
	Shot   int    `json:"shot,omitempty"`
}
type tiffReader struct {
	r          io.ReaderAt
	size, base int64
	order      binary.ByteOrder
}

func (t tiffReader) read(off int64, n int) []byte {
	if off < 0 || n < 0 || n > 65536 || off > t.size-int64(n) {
		return nil
	}
	b := make([]byte, n)
	if _, err := t.r.ReadAt(b, off); err != nil {
		return nil
	}
	return b
}

type tiffEntry struct {
	typ    uint16
	count  uint32
	value  []byte
	offset int64
}

func (t tiffReader) entry(ifd int64, tag uint16) (tiffEntry, bool) {
	b := t.read(ifd, 2)
	if b == nil {
		return tiffEntry{}, false
	}
	n := int(t.order.Uint16(b))
	if n > 4096 {
		return tiffEntry{}, false
	}
	b = t.read(ifd+2, n*12)
	if b == nil {
		return tiffEntry{}, false
	}
	for i := 0; i < n; i++ {
		e := b[i*12 : (i+1)*12]
		if t.order.Uint16(e) != tag {
			continue
		}
		typ := t.order.Uint16(e[2:])
		c := t.order.Uint32(e[4:])
		sz := uint64(1)
		switch typ {
		case 1, 2, 7:
		case 3:
			sz = 2
		case 4, 13:
			sz = 4
		default:
			return tiffEntry{}, false
		}
		size := uint64(c) * sz
		off := ifd + 2 + int64(i*12) + 8
		if size > 4 {
			off = t.base + int64(t.order.Uint32(e[8:]))
		}
		if size > uint64(t.size) || off < 0 || off > t.size-int64(size) {
			return tiffEntry{}, false
		}
		// MakerNotes can include large previews. Only read their header here.
		readSize := size
		if readSize > 64 {
			readSize = 64
		}
		v := t.read(off, int(readSize))
		if v == nil {
			return tiffEntry{}, false
		}
		return tiffEntry{typ, c, v, off}, true
	}
	return tiffEntry{}, false
}
func byteOrder(b []byte) binary.ByteOrder {
	if bytes.Equal(b, []byte("II")) {
		return binary.LittleEndian
	}
	if bytes.Equal(b, []byte("MM")) {
		return binary.BigEndian
	}
	return nil
}
func (t tiffReader) pointer(ifd int64, tag uint16) int64 {
	e, ok := t.entry(ifd, tag)
	if !ok || len(e.value) < 4 || (e.typ != 4 && e.typ != 13) {
		return -1
	}
	return t.base + int64(t.order.Uint32(e.value))
}
func readSequence(path string) Sequence {
	f, err := os.Open(path)
	if err != nil {
		return Sequence{}
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return Sequence{}
	}
	t := tiffReader{r: f, size: st.Size()}
	h := t.read(0, 8)
	if h == nil {
		return Sequence{}
	}
	if h[0] == 0xff && h[1] == 0xd8 {
		off := int64(2)
		found := false
		for i := 0; i < 256; i++ {
			b := t.read(off, 4)
			if b == nil || b[0] != 0xff {
				break
			}
			marker := b[1]
			if marker == 0xda || marker == 0xd9 {
				break
			}
			if marker == 0xff {
				off++
				continue
			}
			if marker == 0x01 || (marker >= 0xd0 && marker <= 0xd7) {
				off += 2
				continue
			}
			n := int64(binary.BigEndian.Uint16(b[2:]))
			if n < 2 || off+2+n > t.size {
				break
			}
			if marker == 0xe1 && bytes.Equal(t.read(off+4, 6), []byte("Exif\x00\x00")) {
				t.base = off + 10
				t.size = off + 2 + n
				found = true
				break
			}
			off += 2 + n
		}
		if !found {
			return Sequence{}
		}
		h = t.read(t.base, 8)
		if h == nil {
			return Sequence{}
		}
	}
	t.order = byteOrder(h[:2])
	if t.order == nil {
		return Sequence{}
	}
	magic := t.order.Uint16(h[2:])
	if magic != 42 && magic != 0x4f52 && magic != 0x5352 {
		return Sequence{}
	}
	root := t.base + int64(t.order.Uint32(h[4:]))
	ex := t.pointer(root, 0x8769)
	// Ricoh DNG stores its native notes directly in DNGPrivateData.
	note, ok := t.entry(root, 0xc634)
	if !ok && ex >= 0 {
		note, ok = t.entry(ex, 0x927c)
	}
	if !ok {
		return Sequence{}
	}
	b := note.value
	start := 0
	source := ""
	orderOffset := 0
	switch {
	case bytes.HasPrefix(b, []byte("OLYMPUS\x00")):
		start = 12
		orderOffset = 8
		source = "olympus"
	case bytes.HasPrefix(b, []byte("OM SYSTEM\x00")):
		start = 16
		orderOffset = 12
		source = "olympus"
	case bytes.HasPrefix(b, []byte("RICOH\x00")):
		start = 8
		orderOffset = 6
		source = "ricoh"
	case bytes.HasPrefix(b, []byte("PENTAX \x00")):
		start = 10
		orderOffset = 8
		source = "ricoh"
	case bytes.HasPrefix(b, []byte("AOC\x00")):
		start = 6
		orderOffset = 4
		source = "ricoh"
	default:
		return Sequence{}
	}
	if len(b) < orderOffset+2 {
		return Sequence{}
	}
	order := byteOrder(b[orderOffset : orderOffset+2])
	if order == nil {
		return Sequence{}
	}
	t.base = note.offset
	t.order = order
	t.size = note.offset + int64(note.count) // never follow offsets outside the MakerNote
	ifd := note.offset + int64(start)
	if source == "olympus" {
		ifd = t.pointer(ifd, 0x2020)
		if ifd < 0 {
			return Sequence{}
		}
		e, ok := t.entry(ifd, 0x0600)
		if !ok || e.typ != 3 || len(e.value) < 4 {
			return Sequence{}
		}
		mode := int(order.Uint16(e.value))
		shot := int(order.Uint16(e.value[2:]))
		s := Sequence{Source: source, Mode: "other", Shot: shot}
		if mode == 0 {
			s.Mode = "single"
		} else if mode == 1 {
			s.Mode = "continuous"
		}
		// Newer OM bodies record detailed shooting mode in value 6.
		// Bracketing (mode 5) remains distinct from a continuous burst.
		if mode != 5 && len(e.value) >= 12 {
			switch order.Uint16(e.value[10:]) {
			case 1, 0x11, 0x21:
				s.Mode = "single"
			case 2, 3, 7, 0x12, 0x13, 0x17, 0x22, 0x23, 0x27, 0x28, 0x29, 0x41, 0x42, 0x43, 0x48, 0x49:
				s.Mode = "continuous"
			}
		}
		return s
	}
	e, ok := t.entry(ifd, 0x0034)
	if !ok || e.typ != 1 || len(e.value) < 1 {
		return Sequence{}
	}
	s := Sequence{Source: source, Mode: "other"}
	if e.value[0] == 0 {
		s.Mode = "single"
	} else if e.value[0] >= 1 && e.value[0] <= 5 {
		s.Mode = "continuous"
	}
	return s
}
