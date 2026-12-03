package main

import (
	"bytes"
	"fmt"
	"image"
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

func normalizeForPrint(src, dst string) error {
	magick, err := exec.LookPath("magick")
	if err != nil {
		return fmt.Errorf("ImageMagick не установлен")
	}

	profile := filepath.Join(
		os.Getenv("SystemRoot"),
		"System32",
		"spool",
		"drivers",
		"color",
		"sRGB Color Space Profile.icm",
	)

	if _, err := os.Stat(profile); err != nil {
		return fmt.Errorf("профиль sRGB не найден: %w", err)
	}

	// Определяем наличие встроенного цветового профиля.
	identifyCmd := exec.Command(
		magick, "identify",
		"-format", "%[profiles]",
		src+"[0]",
	)

	identifyCmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}

	info, err := identifyCmd.Output()
	if err != nil {
		return fmt.Errorf("не удалось прочитать изображение: %w", err)
	}

	args := []string{
		src + "[0]",
		"-auto-orient",
	}

	if hasICCProfile(string(info)) {
		args = append(args, "-profile", profile)
	} else {
		args = append(args, "-colorspace", "sRGB")
	}

	args = append(args,
		"-background", "white",
		"-alpha", "remove",
		"-alpha", "off",
		"-type", "TrueColor",
		"-depth", "8",
		"-strip",
		"-profile", profile,
		"-interlace", "none",
		"-sampling-factor", "4:4:4",
		"-quality", "100",
	)

	// Сначала записываем во временный файл.
	tmp, err := os.CreateTemp(
		filepath.Dir(dst), ".print-*.jpg",
	)
	if err != nil {
		return err
	}

	tmpPath := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpPath)

	args = append(args, "JPEG:"+tmpPath)

	cmd := exec.Command(magick, args...)

	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}

	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf(
			"ошибка обработки: %w\n%s",
			err, string(output),
		)
	}

	return os.Rename(tmpPath, dst)
}

func hasICCProfile(profiles string) bool {
	profiles = strings.ToLower(profiles)

	return strings.Contains(profiles, "icc") ||
		strings.Contains(profiles, "icm")
}

func decodeWithMagick(path string) (image.Image, error) {
	magick, err := exec.LookPath("magick")
	if err != nil {
		return nil, fmt.Errorf("ImageMagick не установлен")
	}

	var stderr bytes.Buffer

	cmd := exec.Command(
		magick,
		path+"[0]",
		"-auto-orient",
		"-colorspace", "sRGB",
		"-depth", "8",
		"PNG:-",
	)

	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}

	cmd.Stderr = &stderr

	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf(
			"не удалось прочитать изображение: %w\n%s",
			err,
			stderr.String(),
		)
	}

	img, _, err := image.Decode(bytes.NewReader(output))
	return img, err
}
