package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/gen2brain/webp"
	"github.com/wierdling/gofiledialog"

	_ "image/png"

	_ "github.com/gen2brain/heic"
)

func uriToPath(u fyne.URI) string {
	path := u.Path()
	if strings.HasPrefix(path, "file:///") {
		path = strings.TrimPrefix(path, "file:///")
	}
	if len(path) >= 3 && path[0] == '/' && path[2] == ':' {
		path = path[1:]
	}
	if len(path) > 1 && path[1] == ':' {
		path = strings.ReplaceAll(path, "/", "\\")
	}
	return path
}

func flattenAlpha(img image.Image) image.Image {
	bounds := img.Bounds()
	dst := image.NewRGBA(bounds)

	draw.Draw(
		dst,
		bounds,
		image.NewUniform(color.White),
		image.Point{},
		draw.Src,
	)

	draw.Draw(
		dst,
		bounds,
		img,
		bounds.Min,
		draw.Over,
	)

	return dst
}

func main() {
	myApp := app.New()
	myWindow := myApp.NewWindow("WebP / HEIC → JPEG Конвертер")
	myWindow.Resize(fyne.NewSize(750, 550))

	var loadedFiles []string
	var decodedImgs []image.Image

	statusLabel := widget.NewLabel("Перетащите файлы WebP/HEIC в окно или нажмите «Открыть файлы...»")
	statusLabel.Wrapping = fyne.TextWrapWord

	fileListBox := container.NewVBox()
	scroll := container.NewVScroll(fileListBox)

	updateStatus := func() {
		if len(loadedFiles) == 0 {
			statusLabel.SetText("Файлы не загружены")
			return
		}
		statusLabel.SetText(fmt.Sprintf("Загружено файлов: %d", len(loadedFiles)))
	}

	var deleteFile func(int)
	var rebuildList func()

	deleteFile = func(i int) {
		if i < 0 || i >= len(loadedFiles) {
			return
		}
		loadedFiles = append(loadedFiles[:i], loadedFiles[i+1:]...)
		decodedImgs = append(decodedImgs[:i], decodedImgs[i+1:]...)
		rebuildList()
	}

	rebuildList = func() {
		fileListBox.Objects = fileListBox.Objects[:0]
		for i := range loadedFiles {
			idx := i

			thumb := canvas.NewImageFromImage(decodedImgs[i])
			thumb.FillMode = canvas.ImageFillContain
			thumb.SetMinSize(fyne.NewSize(56, 56))

			name := widget.NewLabel(filepath.Base(loadedFiles[i]))
			name.Wrapping = fyne.TextWrapBreak
			size := widget.NewLabel(fmt.Sprintf("%d × %d",
				decodedImgs[i].Bounds().Dx(), decodedImgs[i].Bounds().Dy()))
			size.TextStyle = fyne.TextStyle{Italic: true}
			nameCol := container.NewVBox(name, size)

			del := widget.NewButton("Удалить", func() {
				deleteFile(idx)
			})

			row := container.NewBorder(nil, widget.NewSeparator(), thumb, del, nameCol)
			fileListBox.Add(row)
		}
		fileListBox.Refresh()
		updateStatus()
	}

	loadFile := func(path string) error {
		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".webp" && ext != ".heic" {
			return fmt.Errorf("пропущен неподдерживаемый формат: %s", ext)
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()

		var img image.Image

		if ext == ".webp" {
			decoded, decodeErr := webp.DecodeAll(f)

			if decodeErr != nil {
				return fmt.Errorf("ошибка декодирования: %w", decodeErr)
			}

			if len(decoded.Image) == 0 {
				return fmt.Errorf("WebP не содержит изображений")
			}

			img = decoded.Image[0]
		} else {
			img, _, err = image.Decode(f)
		}
		if err != nil {
			return fmt.Errorf("ошибка декодирования %s: %v", filepath.Base(path), err)
		}

		loadedFiles = append(loadedFiles, path)
		decodedImgs = append(decodedImgs, img)
		return nil
	}

	// ----- Кнопка «Открыть файлы...» -----
	openBtn := widget.NewButton("Открыть файлы...", func() {
		err := gofiledialog.ShowOpen(func(paths []string, err error) {
			if err != nil {
				dialog.ShowError(err, myWindow)
				return
			}
			if len(paths) == 0 {
				return
			}
			loadedFiles = nil
			decodedImgs = nil
			var loadErrors []string
			for _, p := range paths {
				if err := loadFile(p); err != nil {
					loadErrors = append(loadErrors, err.Error())
				}
			}
			rebuildList()
			if len(loadErrors) > 0 {
				dialog.ShowInformation("Некоторые файлы пропущены",
					strings.Join(loadErrors, "\n"), myWindow)
			}
		}, myWindow,
			gofiledialog.WithTitle("Выберите изображения WebP или HEIC"),
			gofiledialog.WithFilters(
				gofiledialog.Filter{Name: "WebP / HEIC", Extensions: []string{".webp", ".heic"}},
				gofiledialog.Filter{Name: "Все файлы"},
			),
			gofiledialog.WithMultiSelect(true),
		)
		if err != nil {
			dialog.ShowError(fmt.Errorf("не удалось открыть диалог: %v", err), myWindow)
		}
	})

	// ----- Кнопка «Сохранить как JPEG» (без диалога, в папку исходника) -----
	saveBtn := widget.NewButton("Сохранить как JPEG", func() {
		if len(decodedImgs) == 0 {
			dialog.ShowInformation("Нет изображений", "Сначала загрузите хотя бы один файл WebP или HEIC.", myWindow)
			return
		}

		var saveErrors []string
		var remainingFiles []string
		var remainingImgs []image.Image
		savedCount := 0

		for i, img := range decodedImgs {
			srcDir := filepath.Dir(loadedFiles[i])
			base := strings.TrimSuffix(filepath.Base(loadedFiles[i]), filepath.Ext(loadedFiles[i]))
			outPath := filepath.Join(srcDir, base+".jpg")

			if strings.EqualFold(outPath, loadedFiles[i]) {
				saveErrors = append(saveErrors, fmt.Sprintf("%s: совпадает с исходником", base))
				remainingFiles = append(remainingFiles, loadedFiles[i])
				remainingImgs = append(remainingImgs, img)
				continue
			}

			out, err := os.Create(outPath)
			if err != nil {
				saveErrors = append(saveErrors, fmt.Sprintf("%s: %v", base, err))
				remainingFiles = append(remainingFiles, loadedFiles[i])
				remainingImgs = append(remainingImgs, img)
				continue
			}
			if err := jpeg.Encode(out, flattenAlpha(img), &jpeg.Options{Quality: 90}); err != nil {
				out.Close()
				saveErrors = append(saveErrors, fmt.Sprintf("%s: %v", base, err))
				remainingFiles = append(remainingFiles, loadedFiles[i])
				remainingImgs = append(remainingImgs, img)
				continue
			}
			out.Close()
			savedCount++
		}

		loadedFiles = remainingFiles
		decodedImgs = remainingImgs
		rebuildList()

		if len(saveErrors) > 0 {
			dialog.ShowInformation(
				fmt.Sprintf("Сохранено %d, ошибок %d", savedCount, len(saveErrors)),
				strings.Join(saveErrors, "\n"), myWindow)
			statusLabel.SetText(fmt.Sprintf("Сохранено %d, осталось %d (ошибки)", savedCount, len(loadedFiles)))
		} else {
			statusLabel.SetText(fmt.Sprintf("Все %d файлов сохранены рядом с исходниками", savedCount))
		}
	})
	// ----- Drag-and-Drop -----
	myWindow.SetOnDropped(func(pos fyne.Position, uris []fyne.URI) {
		if len(uris) == 0 {
			return
		}
		loadedFiles = nil
		decodedImgs = nil
		var loadErrors []string
		for _, u := range uris {
			path := uriToPath(u)
			if err := loadFile(path); err != nil {
				loadErrors = append(loadErrors, err.Error())
			}
		}
		rebuildList()
		if len(loadErrors) > 0 {
			dialog.ShowInformation("Некоторые файлы пропущены",
				strings.Join(loadErrors, "\n"), myWindow)
		}
	})

	// ----- Компоновка -----
	top := container.NewHBox(openBtn, saveBtn)
	content := container.NewBorder(top, statusLabel, nil, nil, scroll)
	myWindow.SetContent(content)
	myWindow.ShowAndRun()
}
