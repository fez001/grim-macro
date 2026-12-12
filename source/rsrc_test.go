package main

// The resources (rsrc_windows_amd64.syso, made by tools/mkrsrc from
// spawn.ico) hold every image of spawn.ico and an icon group listing them,
// and the version information for this version, laid out as Windows reads
// resources.

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"os"
	"strings"
	"testing"
	"unicode/utf16"
)

// rsrcLeaf is one resource found by walking a resource directory: its type,
// id, and where its data is (as stored: an offset in the section in the
// object, an RVA in the .exe).
type rsrcLeaf struct {
	typ, id, lang uint32
	at, size      uint32
}

func walkRsrc(t *testing.T, sec []byte) []rsrcLeaf {
	t.Helper()
	le := binary.LittleEndian
	var out []rsrcLeaf
	var walk func(off uint32, depth int, path []uint32)
	walk = func(off uint32, depth int, path []uint32) {
		if int(off)+16 > len(sec) {
			t.Fatalf("directory at %d outside the section", off)
		}
		n := int(le.Uint16(sec[off+12:])) + int(le.Uint16(sec[off+14:]))
		for i := 0; i < n; i++ {
			e := off + 16 + uint32(8*i)
			id, target := le.Uint32(sec[e:]), le.Uint32(sec[e+4:])
			p := append(append([]uint32{}, path...), id)
			if target&0x80000000 != 0 {
				walk(target&0x7FFFFFFF, depth+1, p)
				continue
			}
			if depth != 2 {
				t.Fatalf("data entry at depth %d", depth)
			}
			out = append(out, rsrcLeaf{p[0], p[1], p[2], le.Uint32(sec[target:]), le.Uint32(sec[target+4:])})
		}
	}
	walk(0, 0, nil)
	return out
}

func checkIcons(t *testing.T, leaves []rsrcLeaf, data func(l rsrcLeaf) []byte) {
	t.Helper()
	ico, err := os.ReadFile("spawn.ico")
	if err != nil {
		t.Fatal(err)
	}
	es, err := readICOForTest(ico)
	if err != nil {
		t.Fatal(err)
	}
	icons := map[uint32][]byte{}
	var group, ver []byte
	for _, l := range leaves {
		switch l.typ {
		case 16:
			if l.id != 1 || ver != nil {
				t.Fatalf("unexpected version resource %d", l.id)
			}
			ver = data(l)
		case 3:
			icons[l.id] = data(l)
		case 14:
			if l.id != 1 || group != nil {
				t.Fatalf("unexpected icon group %d", l.id)
			}
			group = data(l)
		default:
			t.Fatalf("unexpected resource type %d", l.typ)
		}
	}
	checkVersion(t, ver)
	if group == nil || len(icons) != len(es) {
		t.Fatalf("group %v, %d icons for %d images", group != nil, len(icons), len(es))
	}
	le := binary.LittleEndian
	if le.Uint16(group[2:]) != 1 || int(le.Uint16(group[4:])) != len(es) || len(group) != 6+14*len(es) {
		t.Fatalf("bad group header")
	}
	for i, e := range es {
		g := group[6+14*i:]
		id := uint32(le.Uint16(g[12:]))
		if !bytes.Equal(icons[id], e) || int(le.Uint32(g[8:])) != len(e) || g[0] != ico[6+16*i] {
			t.Errorf("image %d (icon %d) doesn't match spawn.ico", i, id)
		}
	}
}

func readICOForTest(b []byte) ([][]byte, error) {
	le := binary.LittleEndian
	n := int(le.Uint16(b[4:]))
	var out [][]byte
	for i := 0; i < n; i++ {
		p := 6 + 16*i
		size, off := le.Uint32(b[p+8:]), le.Uint32(b[p+12:])
		out = append(out, b[off:off+size])
	}
	return out, nil
}

func TestIconResourceObject(t *testing.T) {
	f, err := pe.Open("rsrc_windows_amd64.syso")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || len(f.Sections) != 1 || f.Sections[0].Name != ".rsrc" {
		t.Fatalf("machine %#x, %d sections", f.Machine, len(f.Sections))
	}
	s := f.Sections[0]
	sec, err := s.Data()
	if err != nil {
		t.Fatal(err)
	}
	leaves := walkRsrc(t, sec)
	if len(s.Relocs) != len(leaves) {
		t.Fatalf("%d relocations for %d resources", len(s.Relocs), len(leaves))
	}
	for _, r := range s.Relocs {
		if r.Type != 3 || r.SymbolTableIndex != 0 { // IMAGE_REL_AMD64_ADDR32NB against the section
			t.Errorf("relocation %+v", r)
		}
	}
	if len(f.Symbols) != 1 || f.Symbols[0].Name != ".rsrc" || f.Symbols[0].SectionNumber != 1 || f.Symbols[0].StorageClass != 3 {
		t.Fatalf("symbols %+v", f.Symbols)
	}
	checkIcons(t, leaves, func(l rsrcLeaf) []byte { return sec[l.at : l.at+l.size] })
}

// verNode is one block of the version resource.
type verNode struct {
	key      string
	value    []byte
	text     bool
	children []verNode
}

func parseVer(t *testing.T, b []byte) (verNode, int) {
	t.Helper()
	le := binary.LittleEndian
	if len(b) < 6 {
		t.Fatalf("version block too short")
	}
	n, vl, typ := int(le.Uint16(b)), int(le.Uint16(b[2:])), le.Uint16(b[4:])
	if n > len(b) || n < 6 {
		t.Fatalf("version block length %d of %d", n, len(b))
	}
	var key []uint16
	p := 6
	for ; p+1 < n && le.Uint16(b[p:]) != 0; p += 2 {
		key = append(key, le.Uint16(b[p:]))
	}
	p = (p + 2 + 3) &^ 3
	node := verNode{key: string(utf16.Decode(key)), text: typ == 1}
	if typ == 1 {
		vl *= 2
	}
	node.value = b[p : p+vl]
	p = (p + vl + 3) &^ 3
	for p < n {
		c, cl := parseVer(t, b[p:n])
		node.children = append(node.children, c)
		p = (p + cl + 3) &^ 3
	}
	return node, n
}

func checkVersion(t *testing.T, b []byte) {
	t.Helper()
	if b == nil {
		t.Fatal("no version resource")
	}
	root, _ := parseVer(t, b)
	le := binary.LittleEndian
	if root.key != "VS_VERSION_INFO" || len(root.value) != 52 || le.Uint32(root.value) != 0xFEEF04BD {
		t.Fatalf("version root %q, %d bytes", root.key, len(root.value))
	}
	var major, minor int
	fmt.Sscanf(version, "v%d.%d", &major, &minor)
	if ms := le.Uint32(root.value[8:]); ms != uint32(major<<16|minor) || le.Uint32(root.value[16:]) != ms {
		t.Errorf("version resource says %d.%d, the program is %s: run go run ./tools/mkrsrc spawn.ico rsrc_windows_amd64.syso %d.%d",
			ms>>16, ms&0xFFFF, version, major, minor)
	}
	strs := map[string]string{}
	var tr []byte
	for _, c := range root.children {
		switch c.key {
		case "StringFileInfo":
			for _, tab := range c.children {
				if tab.key != "040904B0" {
					t.Errorf("string table %q", tab.key)
				}
				for _, s := range tab.children {
					u := make([]uint16, len(s.value)/2)
					for i := range u {
						u[i] = le.Uint16(s.value[2*i:])
					}
					strs[s.key] = strings.TrimRight(string(utf16.Decode(u)), "\x00")
				}
			}
		case "VarFileInfo":
			if len(c.children) == 1 && c.children[0].key == "Translation" {
				tr = c.children[0].value
			}
		}
	}
	if strs["ProductName"] != "Spawn Detector" || strs["OriginalFilename"] != "SpawnDetector.exe" || strs["FileDescription"] == "" ||
		strs["ProductVersion"] != strings.TrimPrefix(version, "v") {
		t.Errorf("strings %q", strs)
	}
	if len(tr) != 4 || le.Uint16(tr) != 0x0409 || le.Uint16(tr[2:]) != 0x04B0 {
		t.Errorf("translation % x", tr)
	}
}
