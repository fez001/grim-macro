// Command mkrsrc turns an .ico file into a Windows resource object (.syso)
// holding it as icon group 1, and the program's version information (the
// Details tab of its Properties: name, description, version), which the Go
// linker puts into the .exe: Explorer, the taskbar and the window's title
// bar then show the icon.
//
//	go run ./tools/mkrsrc spawn.ico rsrc_windows_amd64.syso 4.5
//
// The object is a COFF file with one .rsrc section: the resource directory
// (type -> id -> language -> data), the icon images (RT_ICON 1..n) and the
// group that lists them (RT_GROUP_ICON 1). Each data entry's address is
// relocated to an image-relative address (IMAGE_REL_AMD64_ADDR32NB) against
// the section, as the linker expects.
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
)

const (
	rtIcon      = 3
	rtGroupIcon = 14
	rtVersion   = 16
	langEnUS    = 0x0409
	groupID     = 1
)

type icoEntry struct {
	w, h, colors, reserved uint8
	planes, bitCount       uint16
	data                   []byte
}

func readICO(b []byte) ([]icoEntry, error) {
	if len(b) < 6 || binary.LittleEndian.Uint16(b[0:]) != 0 || binary.LittleEndian.Uint16(b[2:]) != 1 {
		return nil, errors.New("not an .ico file")
	}
	n := int(binary.LittleEndian.Uint16(b[4:]))
	var es []icoEntry
	for i := 0; i < n; i++ {
		p := 6 + 16*i
		if p+16 > len(b) {
			return nil, errors.New("truncated .ico directory")
		}
		size := binary.LittleEndian.Uint32(b[p+8:])
		off := binary.LittleEndian.Uint32(b[p+12:])
		if uint64(off)+uint64(size) > uint64(len(b)) {
			return nil, fmt.Errorf("image %d runs past the end of the file", i)
		}
		es = append(es, icoEntry{b[p], b[p+1], b[p+2], b[p+3],
			binary.LittleEndian.Uint16(b[p+4:]), binary.LittleEndian.Uint16(b[p+6:]), b[off : off+size]})
	}
	if len(es) == 0 {
		return nil, errors.New("no images in the .ico file")
	}
	return es, nil
}

type leaf struct { // a resource: type, id, data
	typ, id uint16
	data    []byte
}

// build lays out the .rsrc section; relocs are the offsets of the data
// entries' address fields.
func build(leaves []leaf) (sec []byte, relocs []uint32) {
	// leaves are already sorted by type, then id (one language each)
	types := []uint16{}
	byType := map[uint16][]leaf{}
	for _, l := range leaves {
		if len(byType[l.typ]) == 0 {
			types = append(types, l.typ)
		}
		byType[l.typ] = append(byType[l.typ], l)
	}
	dirSize := func(entries int) int { return 16 + 8*entries }
	// sizes: root, one dir per type, one dir per (type,id) for its language
	off := dirSize(len(types))
	typeDir := map[uint16]int{}
	for _, t := range types {
		typeDir[t] = off
		off += dirSize(len(byType[t]))
	}
	langDir := make([]int, len(leaves))
	for i := range leaves {
		langDir[i] = off
		off += dirSize(1)
	}
	dataEntry := make([]int, len(leaves))
	for i := range leaves {
		dataEntry[i] = off
		off += 16
	}
	dataOff := make([]int, len(leaves))
	for i, l := range leaves {
		off = (off + 7) &^ 7
		dataOff[i] = off
		off += len(l.data)
	}
	off = (off + 7) &^ 7
	sec = make([]byte, off)
	le := binary.LittleEndian
	dir := func(at, ids int) { le.PutUint16(sec[at+14:], uint16(ids)) } // all entries are numeric ids
	entry := func(at, i int, id uint32, target uint32) {
		le.PutUint32(sec[at+16+8*i:], id)
		le.PutUint32(sec[at+16+8*i+4:], target)
	}
	dir(0, len(types))
	k := 0
	for ti, t := range types {
		entry(0, ti, uint32(t), 0x80000000|uint32(typeDir[t]))
		dir(typeDir[t], len(byType[t]))
		for j, l := range byType[t] {
			entry(typeDir[t], j, uint32(l.id), 0x80000000|uint32(langDir[k]))
			dir(langDir[k], 1)
			entry(langDir[k], 0, langEnUS, uint32(dataEntry[k]))
			le.PutUint32(sec[dataEntry[k]:], uint32(dataOff[k])) // relocated to an RVA by the linker
			le.PutUint32(sec[dataEntry[k]+4:], uint32(len(l.data)))
			relocs = append(relocs, uint32(dataEntry[k]))
			copy(sec[dataOff[k]:], l.data)
			k++
		}
	}
	return sec, relocs
}

// coff wraps the section in an amd64 COFF object.
func coff(sec []byte, relocs []uint32) []byte {
	var b bytes.Buffer
	le := binary.LittleEndian
	const fileHdr, secHdr = 20, 40
	rawAt := fileHdr + secHdr
	relAt := rawAt + len(sec)
	symAt := relAt + 10*len(relocs)
	w := func(v any) { binary.Write(&b, le, v) }
	// IMAGE_FILE_HEADER
	w(uint16(0x8664)) // Machine: AMD64
	w(uint16(1))      // NumberOfSections
	w(uint32(0))      // TimeDateStamp
	w(uint32(symAt))  // PointerToSymbolTable
	w(uint32(1))      // NumberOfSymbols
	w(uint16(0))      // SizeOfOptionalHeader
	w(uint16(0))      // Characteristics
	// IMAGE_SECTION_HEADER
	b.WriteString(".rsrc\x00\x00\x00")
	w(uint32(0))           // VirtualSize
	w(uint32(0))           // VirtualAddress
	w(uint32(len(sec)))    // SizeOfRawData
	w(uint32(rawAt))       // PointerToRawData
	w(uint32(relAt))       // PointerToRelocations
	w(uint32(0))           // PointerToLinenumbers
	w(uint16(len(relocs))) // NumberOfRelocations
	w(uint16(0))           // NumberOfLinenumbers
	w(uint32(0x40000040))  // initialized data, readable
	b.Write(sec)
	for _, r := range relocs { // IMAGE_RELOCATION
		w(r)              // VirtualAddress (offset in the section)
		w(uint32(0))      // SymbolTableIndex: the section symbol
		w(uint16(0x0003)) // IMAGE_REL_AMD64_ADDR32NB
	}
	// the section symbol
	b.WriteString(".rsrc\x00\x00\x00")
	w(uint32(0)) // Value
	w(int16(1))  // SectionNumber
	w(uint16(0)) // Type
	w(uint8(3))  // StorageClass: IMAGE_SYM_CLASS_STATIC
	w(uint8(0))  // NumberOfAuxSymbols
	w(uint32(4)) // string table: just its size
	return b.Bytes()
}

// resources is the icon images (RT_ICON 1..n) and the group (RT_GROUP_ICON 1).
func resources(es []icoEntry) []leaf {
	var ls []leaf
	var grp bytes.Buffer
	le := binary.LittleEndian
	binary.Write(&grp, le, [3]uint16{0, 1, uint16(len(es))})
	for i, e := range es {
		ls = append(ls, leaf{rtIcon, uint16(i + 1), e.data})
		grp.Write([]byte{e.w, e.h, e.colors, e.reserved})
		binary.Write(&grp, le, e.planes)
		binary.Write(&grp, le, e.bitCount)
		binary.Write(&grp, le, uint32(len(e.data)))
		binary.Write(&grp, le, uint16(i+1))
	}
	return append(ls, leaf{rtGroupIcon, groupID, grp.Bytes()})
}

// ---- version information (VS_VERSIONINFO) ----

// utf16z is s as UTF-16LE with a terminating 0 (ASCII only here).
func utf16z(s string) []byte {
	b := make([]byte, 0, 2*len(s)+2)
	for _, c := range s {
		b = append(b, byte(c), byte(c>>8))
	}
	return append(b, 0, 0)
}

func pad4(b []byte) []byte {
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

// verBlock is one block of the version resource: wLength, wValueLength,
// wType, its key, its value and its children, each 32-bit aligned. For text
// values wValueLength counts UTF-16 characters (with the 0), else bytes.
func verBlock(key string, value []byte, text bool, children ...[]byte) []byte {
	b := make([]byte, 6)
	b = append(b, utf16z(key)...)
	b = pad4(b)
	b = append(b, value...)
	for _, c := range children {
		b = pad4(b)
		b = append(b, c...)
	}
	vl := len(value)
	if text {
		vl /= 2
	}
	le := binary.LittleEndian
	le.PutUint16(b[0:], uint16(len(b)))
	le.PutUint16(b[2:], uint16(vl))
	if text {
		le.PutUint16(b[4:], 1)
	}
	return b
}

// parseVersion reads "4.5" or "4.5.0.0" as the four numbers.
func parseVersion(s string) ([4]uint16, error) {
	var v [4]uint16
	var n [4]int
	k, err := fmt.Sscanf(s+".0.0.0", "%d.%d.%d.%d", &n[0], &n[1], &n[2], &n[3])
	if err != nil || k != 4 {
		return v, fmt.Errorf("version %q: use numbers like 4.5", s)
	}
	for i := range v {
		if n[i] < 0 || n[i] > 0xFFFF {
			return v, fmt.Errorf("version %q: numbers up to 65535", s)
		}
		v[i] = uint16(n[i])
	}
	return v, nil
}

// versionInfo is the RT_VERSION resource for version v ("4.5").
func versionInfo(v [4]uint16, short string) []byte {
	le := binary.LittleEndian
	fixed := make([]byte, 52) // VS_FIXEDFILEINFO
	ms, ls := uint32(v[0])<<16|uint32(v[1]), uint32(v[2])<<16|uint32(v[3])
	for i, x := range []uint32{0xFEEF04BD, 0x00010000, ms, ls, ms, ls, 0x3F, 0, 0x00040004, 1, 0, 0, 0} {
		le.PutUint32(fixed[4*i:], x) // signature, struct version, file and product version, flags mask, flags, NT, app
	}
	full := fmt.Sprintf("%d.%d.%d.%d", v[0], v[1], v[2], v[3])
	var strs [][]byte
	for _, kv := range [][2]string{
		{"CompanyName", "Spawn Detector"},
		{"FileDescription", "Spawn Detector - Destiny 2 add-spawn timer"},
		{"FileVersion", full},
		{"InternalName", "SpawnDetector"},
		{"OriginalFilename", "SpawnDetector.exe"},
		{"ProductName", "Spawn Detector"},
		{"ProductVersion", short},
	} {
		strs = append(strs, verBlock(kv[0], utf16z(kv[1]), true))
	}
	table := verBlock("040904B0", nil, true, strs...) // US English, Unicode
	sfi := verBlock("StringFileInfo", nil, true, table)
	tr := make([]byte, 4)
	le.PutUint16(tr, 0x0409)
	le.PutUint16(tr[2:], 0x04B0)
	vfi := verBlock("VarFileInfo", nil, true, verBlock("Translation", tr, false))
	return verBlock("VS_VERSION_INFO", fixed, false, sfi, vfi)
}

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: mkrsrc icon.ico out.syso version")
		os.Exit(2)
	}
	ver, err := parseVersion(os.Args[3])
	if err != nil {
		fmt.Fprintln(os.Stderr, "mkrsrc:", err)
		os.Exit(2)
	}
	b, err := os.ReadFile(os.Args[1])
	if err == nil {
		var es []icoEntry
		if es, err = readICO(b); err == nil {
			sec, relocs := build(append(resources(es), leaf{rtVersion, 1, versionInfo(ver, os.Args[3])}))
			err = os.WriteFile(os.Args[2], coff(sec, relocs), 0644)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "mkrsrc:", err)
		os.Exit(1)
	}
}
