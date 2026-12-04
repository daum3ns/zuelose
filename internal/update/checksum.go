package update

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Errors reported while verifying downloads.
var (
	ErrChecksumNotFound = errors.New("checksum not found")
	ErrChecksumMismatch = errors.New("checksum mismatch")
)

// Checksums maps release asset names to lowercase hex SHA-256 digests.
type Checksums map[string]string

// ParseChecksums reads sha256sum output. Both the GNU two-space form and the
// binary marker form are accepted.
func ParseChecksums(r io.Reader) (Checksums, error) {
	sums := make(Checksums)
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)

	line := 0
	for scanner.Scan() {
		line++
		text := strings.TrimSpace(scanner.Text())
		if text == "" {
			continue
		}
		digest, name, err := parseChecksumLine(text)
		if err != nil {
			return nil, fmt.Errorf("checksum line %d: %w", line, err)
		}
		if existing, ok := sums[name]; ok && existing != digest {
			return nil, fmt.Errorf("checksum line %d: conflicting digests for %q", line, name)
		}
		sums[name] = digest
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read checksums: %w", err)
	}
	if len(sums) == 0 {
		return nil, errors.New("checksums: file is empty")
	}
	return sums, nil
}

func parseChecksumLine(text string) (string, string, error) {
	index := strings.IndexAny(text, " \t")
	if index < 0 {
		return "", "", errors.New("missing file name")
	}
	digest := strings.ToLower(text[:index])
	if len(digest) != sha256.Size*2 {
		return "", "", fmt.Errorf("invalid SHA-256 digest %q", digest)
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return "", "", fmt.Errorf("invalid SHA-256 digest %q", digest)
	}

	name := strings.TrimSpace(text[index:])
	name = strings.TrimPrefix(name, "*")
	if name == "" {
		return "", "", errors.New("missing file name")
	}
	return digest, name, nil
}

// For returns the checksum for a release asset.
func (c Checksums) For(name string) (string, error) {
	digest, ok := c[name]
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrChecksumNotFound, name)
	}
	return digest, nil
}

// VerifyChecksum hashes r and compares it with want.
func VerifyChecksum(r io.Reader, want string) error {
	want = strings.ToLower(strings.TrimSpace(want))
	hash := sha256.New()
	if _, err := io.Copy(hash, r); err != nil {
		return fmt.Errorf("hash download: %w", err)
	}
	got := hex.EncodeToString(hash.Sum(nil))
	if got != want {
		return fmt.Errorf("%w: got %s, want %s", ErrChecksumMismatch, got, want)
	}
	return nil
}
