package proxy

import (
	"compress/bzip2"
	"fmt"
	"io"
	"strings"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
	"github.com/ulikunitz/xz"
)

// narMagic is the first string in an uncompressed NAR. It is preceded by its
// 8-byte little-endian length and followed by zero padding to the next 8-byte
// boundary. Every nar NCD serves is uncompressed, so this is checked before
// the response headers are written.
const (
	narMagic       = "nix-archive-1"
	narMagicOffset = 8
)

// decompressor wraps an upstream stream and the optional closer of the
// decompressor. The closer is nil for stdlib readers that have no Close.
type decompressor struct {
	reader io.Reader
	closer io.Closer
}

func (decompression decompressor) Close() error {
	if decompression.closer == nil {
		return nil
	}

	return decompression.closer.Close()
}

// openDecompressor maps a narinfo compression name to a reader. An empty name
// is treated as none, matching Nix's narinfo default.
func openDecompressor(compression string, source io.Reader) (decompressor, error) {
	switch compression {
	case "", "none":
		return decompressor{reader: source}, nil
	case "zstd":
		decoder, err := zstd.NewReader(source)
		if err != nil {
			return decompressor{}, fmt.Errorf("cannot open zstd stream: %w", err)
		}

		readCloser := decoder.IOReadCloser()
		return decompressor{reader: readCloser, closer: readCloser}, nil
	case "xz":
		reader, err := xz.NewReader(source)
		if err != nil {
			return decompressor{}, fmt.Errorf("cannot open xz stream: %w", err)
		}

		return decompressor{reader: reader}, nil
	case "bzip2":
		return decompressor{reader: bzip2.NewReader(source)}, nil
	case "br", "brotli":
		return decompressor{reader: brotli.NewReader(source)}, nil
	default:
		return decompressor{}, fmt.Errorf("unsupported compression %q", compression)
	}
}

// compressionFromPath derives the compression from a nar URL suffix. It is
// used when a narinfo has no Compression field.
func compressionFromPath(path string) string {
	switch {
	case strings.HasSuffix(path, ".nar.zst"):
		return "zstd"
	case strings.HasSuffix(path, ".nar.xz"):
		return "xz"
	case strings.HasSuffix(path, ".nar.bz2"):
		return "bzip2"
	case strings.HasSuffix(path, ".nar.br"):
		return "br"
	default:
		return "none"
	}
}
