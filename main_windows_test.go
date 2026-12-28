package main

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestWindow(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dir := t.TempDir()
	a := app{bin: filepath.Join(dir, "bin"), config: filepath.Join(dir, "settings.json")}
	a.save(prefs{dir, 3})
	if err := a.create(); err != nil {
		t.Fatal(err)
	}
	defer a.window.Dispose()
	if a.quality.CurrentIndex() != 3 || a.folder.Text() != dir || a.start.Text() != "Скачать" {
		t.Fatal("initial values")
	}
	a.link.SetText("invalid")
	a.submit()
	if a.cancel != nil || a.status.Text() != badURL.Error() {
		t.Fatal("invalid URL should not trigger networking")
	}
	a.busy(true)
	if a.start.Text() != "Отменить" || a.paste.Enabled() {
		t.Fatal("busy state")
	}
	a.busy(false)
	if a.start.Text() != "Скачать" || !a.paste.Enabled() {
		t.Fatal("idle state")
	}
}
