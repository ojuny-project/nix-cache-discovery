package proxy

import (
	"bytes"
	"encoding/binary"
)

// narString writes one NAR string: an 8-byte little-endian length, the bytes,
// and zero padding to the next 8-byte boundary.
func narString(buffer *bytes.Buffer, value string) {
	_ = binary.Write(buffer, binary.LittleEndian, uint64(len(value)))
	buffer.WriteString(value)

	for padding := (8 - len(value)%8) % 8; padding > 0; padding-- {
		buffer.WriteByte(0)
	}
}

// narFixture builds the start of a real uncompressed NAR. Tests append their
// own payload after the open paren, mirroring what nix-store --dump writes.
func narFixture(payload string) []byte {
	var buffer bytes.Buffer

	narString(&buffer, narMagic)
	narString(&buffer, "(")
	buffer.WriteString(payload)

	return buffer.Bytes()
}
