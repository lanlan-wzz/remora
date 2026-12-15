package remora

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileLimits(t *testing.T) {
	dir := t.TempDir()
	if _, err := readUploads([]string{dir}); err == nil {
		t.Fatal("A directory was accepted as a file")
	}
	path := filepath.Join(dir, "large.bin")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, maxFileBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err := readUploads([]string{path}); err == nil {
		t.Fatal("Oversized upload was accepted")
	}
	part := filepath.Join(dir, "partial")
	if _, err := saveBinary(object{"data": "YWJj!bad"}, part); err == nil {
		t.Fatal("Accepted invalid file bytes")
	}
	if _, err := os.Stat(part); !os.IsNotExist(err) {
		t.Fatal("Partial file left behind", err)
	}
}
