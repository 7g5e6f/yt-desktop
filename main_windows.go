package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/lxn/walk"
	d "github.com/lxn/walk/declarative"
	"golang.org/x/sys/windows"
)

const title = "YT Desktop"

type prefs struct {
	Folder  string
	Quality int
}
type app struct {
	window                     *walk.MainWindow
	link, folder               *walk.LineEdit
	quality                    *walk.ComboBox
	browse, paste, start, open *walk.PushButton
	status                     *walk.Label
	bar                        *walk.ProgressBar
	cancel                     context.CancelFunc
	closing                    bool
	bin, config                string
}

func (a *app) showError(e error) {
	walk.MsgBox(a.window, title, e.Error(), walk.MsgBoxIconError)
}

func (a *app) settings() prefs {
	var p prefs
	if data, e := os.ReadFile(a.config); e == nil {
		_ = json.Unmarshal(data, &p)
	}
	if !filepath.IsAbs(p.Folder) {
		p.Folder, _ = windows.KnownFolderPath(windows.FOLDERID_Downloads, 0)
		if p.Folder == "" {
			home, _ := os.UserHomeDir()
			p.Folder = filepath.Join(home, "Downloads")
		}
	}
	if p.Quality < 0 || p.Quality >= len(formats) {
		p.Quality = 0
	}
	return p
}

func (a *app) save(p prefs) {
	if os.MkdirAll(filepath.Dir(a.config), 0700) == nil {
		data, _ := json.Marshal(p)
		_ = os.WriteFile(a.config, data, 0600)
	}
}

func (a *app) chooseFolder() {
	dlg := walk.FileDialog{Title: "Куда сохранить файл?"}
	ok, e := dlg.ShowBrowseFolder(a.window)
	if e != nil {
		a.showError(e)
	} else if ok {
		a.folder.SetText(dlg.FilePath)
	}
}

func (a *app) openFolder() {
	dir := strings.TrimSpace(a.folder.Text())
	if !filepath.IsAbs(dir) {
		a.showError(errors.New("Выберите папку для сохранения."))
		return
	}
	if e := os.MkdirAll(dir, 0755); e != nil {
		a.showError(e)
		return
	}
	target, e := windows.UTF16PtrFromString(dir)
	if e == nil {
		e = windows.ShellExecute(windows.Handle(a.window.Handle()), nil, target, nil, nil, windows.SW_SHOWNORMAL)
	}
	if e != nil {
		a.showError(e)
	}
}

func (a *app) fromClipboard() {
	value, e := walk.Clipboard().Text()
	if e != nil {
		a.showError(errors.New("Скопируйте ссылку в буфер обмена."))
		return
	}
	a.link.SetText(strings.TrimSpace(value))
	a.link.SetFocus()
}

func (a *app) busy(b bool) {
	for _, w := range []walk.Widget{a.link, a.paste, a.folder, a.browse, a.quality} {
		w.SetEnabled(!b)
	}
	a.start.SetEnabled(true)
	if b {
		a.start.SetText("Отменить")
	} else {
		a.start.SetText("Скачать")
	}
}

func (a *app) stop() {
	a.cancel()
	a.start.SetEnabled(false)
	a.status.SetText("Отмена…")
}

func (a *app) submit() {
	if a.cancel != nil {
		a.stop()
		return
	}
	link, e := videoURL(a.link.Text())
	if e != nil {
		a.status.SetText(e.Error())
		a.link.SetFocus()
		return
	}
	choice := a.quality.CurrentIndex()
	if choice < 0 || choice >= len(formats) {
		a.status.SetText("Выберите качество.")
		return
	}
	dir := strings.TrimSpace(a.folder.Text())
	if !filepath.IsAbs(dir) {
		a.status.SetText("Выберите папку для сохранения.")
		return
	}
	if e = os.MkdirAll(dir, 0755); e != nil {
		a.showError(e)
		return
	}
	a.save(prefs{dir, choice})
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.busy(true)
	a.bar.SetValue(0)
	r := request{link, dir, formats[choice]}
	report := func(s string, n int) {
		a.window.Synchronize(func() {
			if ctx.Err() == nil {
				a.status.SetText(s)
				a.bar.SetValue(n)
			}
		})
	}
	go func() {
		var path string
		err := ensureTools(ctx, a.bin, report)
		if err == nil {
			path, err = download(ctx, r, a.bin, report)
		}
		a.window.Synchronize(func() {
			stopped := ctx.Err() != nil
			cancel()
			a.cancel = nil
			if a.closing {
				a.window.Close()
				return
			}
			a.busy(false)
			switch {
			case err == nil:
				a.status.SetText("Готово  ·  " + filepath.Base(path))
				a.bar.SetValue(100)
				a.link.SetFocus()
				a.link.SetTextSelection(0, -1)
			case stopped:
				a.status.SetText("Загрузка отменена.")
				a.bar.SetValue(0)
			default:
				a.status.SetText("Не удалось скачать файл.")
				a.bar.SetValue(0)
				a.showError(err)
			}
		})
	}()
}

func (a *app) create() error {
	p := a.settings()
	var labels []string
	for _, f := range formats {
		labels = append(labels, f.label)
	}
	initial := "Готово к загрузке"
	for _, dep := range dependencies {
		if !dep.ready(a.bin) {
			initial = "При первой загрузке установятся компоненты с GitHub (около 265 МБ)."
			break
		}
	}
	row := d.HBox{MarginsZero: true, Spacing: 8}
	font := d.Font{Family: "Segoe UI", PointSize: 10}
	label := d.Font{Family: "Segoe UI", PointSize: 10, Bold: true}
	button := d.Size{Width: 106, Height: 30}
	form := d.MainWindow{
		AssignTo: &a.window, Title: title, Font: font, MinSize: d.Size{Width: 570, Height: 350}, Size: d.Size{Width: 620, Height: 370},
		Layout: d.VBox{Margins: d.Margins{Left: 22, Top: 18, Right: 22, Bottom: 18}, Spacing: 8},
		Children: []d.Widget{
			d.Label{Text: "Ссылка на видео YouTube", Font: label},
			d.Composite{Layout: row, Children: []d.Widget{
				d.LineEdit{AssignTo: &a.link, CueBanner: "https://youtu.be/…", MaxLength: 4096, StretchFactor: 1, OnKeyDown: func(key walk.Key) {
					if key == walk.KeyReturn && a.cancel == nil {
						a.submit()
					}
				}},
				d.PushButton{AssignTo: &a.paste, Text: "Вставить", MinSize: button, OnClicked: a.fromClipboard},
			}},
			d.Label{Text: "Качество", Font: label},
			d.ComboBox{AssignTo: &a.quality, Model: labels, CurrentIndex: p.Quality},
			d.Label{Text: "Папка для сохранения", Font: label},
			d.Composite{Layout: row, Children: []d.Widget{
				d.LineEdit{AssignTo: &a.folder, Text: p.Folder, ReadOnly: true, StretchFactor: 1},
				d.PushButton{AssignTo: &a.browse, Text: "Выбрать…", MinSize: button, OnClicked: a.chooseFolder},
			}},
			d.VSpacer{},
			d.Label{AssignTo: &a.status, Text: initial, NoPrefix: true, EllipsisMode: d.EllipsisEnd, TextColor: walk.RGB(53, 76, 98)},
			d.ProgressBar{AssignTo: &a.bar, MaxValue: 100, MinSize: d.Size{Height: 10}, MaxSize: d.Size{Height: 12}},
			d.Composite{Layout: row, Children: []d.Widget{
				d.PushButton{AssignTo: &a.open, Text: "Открыть папку", MinSize: d.Size{Width: 146, Height: 34}, OnClicked: a.openFolder},
				d.HSpacer{},
				d.PushButton{AssignTo: &a.start, Text: "Скачать", Font: label, MinSize: d.Size{Width: 146, Height: 34}, OnClicked: a.submit},
			}},
		},
	}
	if e := form.Create(); e != nil {
		return e
	}
	if icon, e := walk.NewIconFromResource("APP"); e == nil {
		a.window.SetIcon(icon)
	}
	a.window.Closing().Attach(func(prevent *bool, reason walk.CloseReason) {
		if a.cancel != nil {
			*prevent = true
			a.closing = true
			a.stop()
		}
	})
	a.link.SetFocus()
	return nil
}

func main() {
	runtime.LockOSThread()
	root, e := os.UserCacheDir()
	if e != nil {
		walk.MsgBox(nil, title, e.Error(), walk.MsgBoxIconError)
		return
	}
	dir := filepath.Join(root, "YTDesktop")
	a := app{bin: filepath.Join(dir, "bin"), config: filepath.Join(dir, "settings.json")}
	if e = a.create(); e != nil {
		walk.MsgBox(nil, title, e.Error(), walk.MsgBoxIconError)
		return
	}
	a.window.Run()
}
