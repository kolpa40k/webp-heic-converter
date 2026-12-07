package main

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

//go:embed portable-magick.zip
var magickArchive []byte

var portable struct {
	once sync.Once
	dir  string
	exe  string
	err  error
}

// Extract to a private directory once per application process; never use PATH
// to resolve the executable, or a shared cache left by another process.
func portableMagickPath() (string, error) {
	portable.once.Do(func() {
		dir, err := os.MkdirTemp("", "webp-heic-magick-")
		if err != nil {
			portable.err = err
			return
		}
		portable.dir = dir
		if err = extractMagickArchive(magickArchive, dir); err != nil {
			portable.err = err
			_ = os.RemoveAll(dir)
			return
		}
		portable.exe = filepath.Join(dir, "magick.exe")
		for _, path := range []string{portable.exe, filepath.Join(dir, "print-srgb.icc")} {
			info, err := os.Stat(path)
			if err != nil || !info.Mode().IsRegular() {
				portable.err = fmt.Errorf("missing portable resource: %s (%v)", filepath.Base(path), err)
				_ = os.RemoveAll(dir)
				return
			}
		}
	})
	return portable.exe, portable.err
}

func extractMagickArchive(data []byte, dir string) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	for _, entry := range zr.File {
		name := filepath.FromSlash(entry.Name)
		if strings.Contains(entry.Name, "\\") || !filepath.IsLocal(name) || strings.Contains(name, ":") {
			return fmt.Errorf("invalid archive path: %s", entry.Name)
		}
		dest := filepath.Join(dir, name)
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(dest, 0700); err != nil {
				return err
			}
			continue
		}
		if !entry.Mode().IsRegular() {
			return fmt.Errorf("unsupported archive entry: %s", entry.Name)
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			return err
		}
		if err := extractMagickFile(entry, dest); err != nil {
			return err
		}
	}
	return nil
}

func extractMagickFile(entry *zip.File, dest string) error {
	in, err := entry.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0700)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func portableMagickCommand(exe string, args ...string) *exec.Cmd {
	cmd := exec.Command(exe, args...)
	dir := filepath.Dir(exe)
	env := make([]string, 0, len(os.Environ())+3)
	for _, item := range os.Environ() {
		name, _, _ := strings.Cut(item, "=")
		upper := strings.ToUpper(name)
		if upper == "PATH" || strings.HasPrefix(upper, "MAGICK_") {
			continue
		}
		env = append(env, item)
	}
	system := os.Getenv("SystemRoot")
	searchPath := dir
	if system != "" {
		searchPath += string(os.PathListSeparator) + filepath.Join(system, "System32") + string(os.PathListSeparator) + system
	}
	cmd.Env = append(env, "PATH="+searchPath, "MAGICK_HOME="+dir, "MAGICK_CONFIGURE_PATH="+dir)
	return cmd
}

// Called when the Fyne window exits normally.
func cleanupPortableMagick() {
	if portable.dir != "" {
		_ = os.RemoveAll(portable.dir)
	}
}
