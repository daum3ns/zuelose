package update

import (
	"errors"
	"strings"
	"testing"
)

var (
	digestA = strings.Repeat("a", 64)
	digestB = strings.Repeat("b", 64)
)

func TestParseChecksums(t *testing.T) {
	input := digestA + "  zuelose_0.2.0_linux_amd64.tar.gz\n" +
		"\n" +
		digestB + " *SHA256SUMS\n"

	sums, err := ParseChecksums(strings.NewReader(input))
	if err != nil {
		t.Fatalf("ParseChecksums() error: %v", err)
	}
	if len(sums) != 2 {
		t.Fatalf("len(sums) = %d, want 2", len(sums))
	}
	if got, err := sums.For("zuelose_0.2.0_linux_amd64.tar.gz"); err != nil || got != digestA {
		t.Fatalf("For() = %q, %v", got, err)
	}
	if got, err := sums.For(ChecksumName); err != nil || got != digestB {
		t.Fatalf("For(SHA256SUMS) = %q, %v", got, err)
	}
}

func TestParseChecksumsUppercaseDigest(t *testing.T) {
	sums, err := ParseChecksums(strings.NewReader(strings.ToUpper(digestA) + "  archive.tar.gz\n"))
	if err != nil {
		t.Fatalf("ParseChecksums() error: %v", err)
	}
	if got, _ := sums.For("archive.tar.gz"); got != digestA {
		t.Fatalf("For() = %q, want lowercase %q", got, digestA)
	}
}

func TestParseChecksumsRejectsMalformedInput(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{name: "missing name", input: digestA + "\n"},
		{name: "short digest", input: "abcd  archive.tar.gz\n"},
		{name: "non-hex digest", input: strings.Repeat("z", 64) + "  archive.tar.gz\n"},
		{name: "empty file", input: "\n\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := ParseChecksums(strings.NewReader(tt.input)); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestParseChecksumsConflictingDuplicates(t *testing.T) {
	input := digestA + "  archive.tar.gz\n" + digestB + "  archive.tar.gz\n"
	if _, err := ParseChecksums(strings.NewReader(input)); err == nil {
		t.Fatal("expected an error for conflicting duplicate digests")
	}
}

func TestParseChecksumsAllowsRepeatedDuplicates(t *testing.T) {
	input := digestA + "  archive.tar.gz\n" + digestA + "  archive.tar.gz\n"
	if _, err := ParseChecksums(strings.NewReader(input)); err != nil {
		t.Fatalf("ParseChecksums() error: %v", err)
	}
}

func TestChecksumsForMissing(t *testing.T) {
	sums := Checksums{"other.tar.gz": digestA}
	if _, err := sums.For("archive.tar.gz"); !errors.Is(err, ErrChecksumNotFound) {
		t.Fatalf("For() error = %v, want ErrChecksumNotFound", err)
	}
}

func TestVerifyChecksum(t *testing.T) {
	// sha256("hello")
	const hello = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"

	if err := VerifyChecksum(strings.NewReader("hello"), hello); err != nil {
		t.Fatalf("VerifyChecksum() error: %v", err)
	}
	if err := VerifyChecksum(strings.NewReader("hello"), strings.ToUpper(hello)); err != nil {
		t.Fatalf("VerifyChecksum() error for uppercase digest: %v", err)
	}
	if err := VerifyChecksum(strings.NewReader("hello"), digestA); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("VerifyChecksum() error = %v, want ErrChecksumMismatch", err)
	}
}
