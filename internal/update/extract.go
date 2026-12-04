package update

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"path"
)

const binaryName = "zuelose"

// Errors reported while unpacking release archives.
var (
	ErrBinaryNotFound = errors.New("archive does not contain the zuelose binary")
	ErrUnsafeArchive  = errors.New("unsafe archive")
	ErrBinaryTooLarge = errors.New("archive binary exceeds the size limit")
)

// ExtractBinary returns the zuelose executable from a gzip-compressed tar
// stream. The archive must contain exactly one regular file named zuelose.
func ExtractBinary(r io.Reader) ([]byte, error) {
	return extractBinary(r, maxBinaryBytes)
}

func extractBinary(r io.Reader, limit int64) ([]byte, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("open archive: %w", err)
	}
	defer gz.Close()

	reader := tar.NewReader(gz)
	var binary []byte
	found := false

	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read archive: %w", err)
		}

		// path.Clean also rejects absolute paths and traversal, which stay
		// absolute or keep their ".." segments.
		if name := path.Clean(header.Name); name != binaryName {
			return nil, fmt.Errorf("%w: unexpected entry %q", ErrUnsafeArchive, header.Name)
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
			return nil, fmt.Errorf("%w: entry %q is not a regular file", ErrUnsafeArchive, header.Name)
		}
		if found {
			return nil, fmt.Errorf("%w: duplicate entry %q", ErrUnsafeArchive, binaryName)
		}
		if header.Size <= 0 {
			return nil, fmt.Errorf("%w: entry %q is empty", ErrUnsafeArchive, binaryName)
		}
		if header.Size > limit {
			return nil, fmt.Errorf("%w: %d bytes", ErrBinaryTooLarge, header.Size)
		}

		found = true
		binary = make([]byte, header.Size)
		if _, err := io.ReadFull(reader, binary); err != nil {
			return nil, fmt.Errorf("read %q: %w", binaryName, err)
		}
	}

	if !found {
		return nil, ErrBinaryNotFound
	}
	return binary, nil
}
