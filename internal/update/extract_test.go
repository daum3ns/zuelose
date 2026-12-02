package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"testing"
)

type archiveEntry struct {
	name     string
	body     string
	typeflag byte
	linkname string
}

func makeArchive(t *testing.T, entries ...archiveEntry) []byte {
	t.Helper()

	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	writer := tar.NewWriter(gz)
	for _, entry := range entries {
		typeflag := entry.typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}
		header := &tar.Header{
			Name:     entry.name,
			Mode:     0o755,
			Typeflag: typeflag,
			Linkname: entry.linkname,
			Size:     int64(len(entry.body)),
		}
		if typeflag != tar.TypeReg {
			header.Size = 0
		}
		if err := writer.WriteHeader(header); err != nil {
			t.Fatalf("write tar header: %v", err)
		}
		if typeflag == tar.TypeReg {
			if _, err := writer.Write([]byte(entry.body)); err != nil {
				t.Fatalf("write tar body: %v", err)
			}
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	return buffer.Bytes()
}

func TestExtractBinary(t *testing.T) {
	archive := makeArchive(t, archiveEntry{name: "zuelose", body: "binary contents"})

	got, err := ExtractBinary(bytes.NewReader(archive))
	if err != nil {
		t.Fatalf("ExtractBinary() error: %v", err)
	}
	if string(got) != "binary contents" {
		t.Fatalf("ExtractBinary() = %q", got)
	}
}

func TestExtractBinaryAcceptsDotPrefix(t *testing.T) {
	archive := makeArchive(t, archiveEntry{name: "./zuelose", body: "binary contents"})

	if _, err := ExtractBinary(bytes.NewReader(archive)); err != nil {
		t.Fatalf("ExtractBinary() error: %v", err)
	}
}

func TestExtractBinaryMissing(t *testing.T) {
	archive := makeArchive(t, archiveEntry{name: "README.md", body: "docs"})

	if _, err := ExtractBinary(bytes.NewReader(archive)); !errors.Is(err, ErrUnsafeArchive) {
		t.Fatalf("ExtractBinary() error = %v, want ErrUnsafeArchive", err)
	}

	empty := makeArchive(t)
	if _, err := ExtractBinary(bytes.NewReader(empty)); !errors.Is(err, ErrBinaryNotFound) {
		t.Fatalf("ExtractBinary(empty) error = %v, want ErrBinaryNotFound", err)
	}
}

func TestExtractBinaryRejectsUnsafeEntries(t *testing.T) {
	tests := []struct {
		name    string
		entries []archiveEntry
		want    error
	}{
		{
			name:    "duplicate binary",
			entries: []archiveEntry{{name: "zuelose", body: "one"}, {name: "zuelose", body: "two"}},
			want:    ErrUnsafeArchive,
		},
		{
			name:    "path traversal",
			entries: []archiveEntry{{name: "../zuelose", body: "binary"}},
			want:    ErrUnsafeArchive,
		},
		{
			name:    "absolute path",
			entries: []archiveEntry{{name: "/zuelose", body: "binary"}},
			want:    ErrUnsafeArchive,
		},
		{
			name:    "symlink",
			entries: []archiveEntry{{name: "zuelose", typeflag: tar.TypeSymlink, linkname: "/bin/sh"}},
			want:    ErrUnsafeArchive,
		},
		{
			name:    "hardlink",
			entries: []archiveEntry{{name: "zuelose", typeflag: tar.TypeLink, linkname: "/bin/sh"}},
			want:    ErrUnsafeArchive,
		},
		{
			name:    "directory",
			entries: []archiveEntry{{name: "zuelose", typeflag: tar.TypeDir}},
			want:    ErrUnsafeArchive,
		},
		{
			name:    "empty binary",
			entries: []archiveEntry{{name: "zuelose", body: ""}},
			want:    ErrUnsafeArchive,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			archive := makeArchive(t, tt.entries...)
			if _, err := ExtractBinary(bytes.NewReader(archive)); !errors.Is(err, tt.want) {
				t.Fatalf("ExtractBinary() error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestExtractBinaryEnforcesSizeLimit(t *testing.T) {
	archive := makeArchive(t, archiveEntry{name: "zuelose", body: "12345"})

	if _, err := extractBinary(bytes.NewReader(archive), 4); !errors.Is(err, ErrBinaryTooLarge) {
		t.Fatalf("extractBinary() error = %v, want ErrBinaryTooLarge", err)
	}
	if _, err := extractBinary(bytes.NewReader(archive), 5); err != nil {
		t.Fatalf("extractBinary() error at the limit: %v", err)
	}
}

func TestExtractBinaryCorruptArchive(t *testing.T) {
	if _, err := ExtractBinary(bytes.NewReader([]byte("not a gzip stream"))); err == nil {
		t.Fatal("expected an error for a corrupt archive")
	}
}
