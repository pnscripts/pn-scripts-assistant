//go:build ignore

/*
 * manifest_gen.go puts windows.manifest into rsrc_windows_amd64.syso, which
 * the Go linker adds to the Windows program by its name alone:
 *
 *	go generate ./cmd/pn-scripts-assistant
 *
 * The manifest says that the program draws for the scale of each screen and
 * asks for no administrator. The window said the first to Windows when it
 * opened, and the Windows App Certification Kit looks for it in the file.
 *
 * What it writes is an object file with one section, .rsrc: the folder of
 * resources (type 24, manifest; name 1, the program's own; US English), the
 * place and length of the text, and the text. One relocation turns the place
 * into an address in the finished program.
 */
package main

import (
	"bytes"
	"encoding/binary"
	"log"
	"os"
)

func main() {
	text, err := os.ReadFile("windows.manifest")
	if err != nil {
		log.Fatal(err)
	}

	const (
		folder = 24 // each of three: 16 bytes and one entry of 8
		entry  = 3 * folder
		data   = entry + 16
		header = 20 + 40
		deeper = 1 << 31
	)

	var section bytes.Buffer

	put := func(to *bytes.Buffer, values ...any) {
		for _, v := range values {
			if err := binary.Write(to, binary.LittleEndian, v); err != nil {
				log.Fatal(err)
			}
		}
	}

	for _, level := range [][2]uint32{{24, folder | deeper}, {1, 2*folder | deeper}, {1033, entry}} {
		put(&section, uint32(0), uint32(0), uint16(0), uint16(0), uint16(0), uint16(1), level[0], level[1])
	}

	put(&section, uint32(data), uint32(len(text)), uint32(0), uint32(0))
	section.Write(text)

	for section.Len()%4 != 0 {
		section.WriteByte(0)
	}

	size := uint32(section.Len())

	var out bytes.Buffer

	// The file: amd64, one section, no date, where the symbols are, one.
	put(&out, uint16(0x8664), uint16(1), uint32(0), header+size+10, uint32(1), uint16(0), uint16(0))

	// The section: its name, its size and place, its one relocation, what it
	// is (initialised data, read only).
	put(&out, [8]byte{'.', 'r', 's', 'r', 'c'}, uint32(0), uint32(0), size, uint32(header), header+size,
		uint32(0), uint16(1), uint16(0), uint32(0x40000040))
	out.Write(section.Bytes())

	// The relocation: the place of the text, against the section's symbol, as
	// an address in the program (IMAGE_REL_AMD64_ADDR32NB).
	put(&out, uint32(entry), uint32(0), uint16(3))

	// The symbol, and an empty list of long names.
	put(&out, [8]byte{'.', 'r', 's', 'r', 'c'}, uint32(0), uint16(1), uint16(0), uint8(3), uint8(0), uint32(4))

	if err := os.WriteFile("rsrc_windows_amd64.syso", out.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
}
