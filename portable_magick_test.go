package main

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func testArchive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, content := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestPortableArchive(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{"magick.exe": "test executable", "print-srgb.icc": "profile", "config/policy.xml": "policy"}
	if err := extractMagickArchive(testArchive(t, files), dir); err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil || string(data) != want {
			t.Fatalf("%s: %q, %v", name, data, err)
		}
	}
}

func TestPortableArchiveRejectsUnsafePaths(t *testing.T) {
	for _, name := range []string{"../outside.exe", "nested/../../outside.exe", "/outside.exe", `..\outside.exe`, "C:/outside.exe"} {
		t.Run(name, func(t *testing.T) {
			if err := extractMagickArchive(testArchive(t, map[string]string{name: "bad"}), t.TempDir()); err == nil {
				t.Fatal("unsafe path accepted")
			}
		})
	}
}
