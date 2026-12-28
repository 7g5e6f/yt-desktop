package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestURL(t *testing.T) {
	for _, s := range []string{"https://youtu.be/AbC_123-456?t=30", "youtube.com/shorts/AbC_123-456", " https://www.youtube.com/watch?v=AbC_123-456&list=abc ", "http://m.youtube.com/watch?v=AbC_123-456", "https://www.youtube-nocookie.com/embed/AbC_123-456"} {
		if u, e := videoURL(s); e != nil || u != "https://www.youtube.com/watch?v=AbC_123-456" {
			t.Error(s, u, e)
		}
	}
	for _, s := range []string{"", "--exec something", "https://youtube.com@evil.org/watch?v=AbC_123-456", "https://youtube.com.evil.org/watch?v=AbC_123-456", "https://evil.org@youtube.com/watch?v=AbC_123-456", "file:///tmp/x", "youtu.be/invalid", "youtube.com/playlist?list=123", "youtube.com/watch?v=AbC_123-456%0A"} {
		if _, e := videoURL(s); e == nil {
			t.Error(s)
		}
	}
}
func TestParser(t *testing.T) {
	var got []int
	o := output{report: func(s string, n int) { got = append(got, n) }}
	e := o.read(strings.NewReader("PROG:  42.8%\r\nPROG: 100.0%\nPOST\nFILE:C:\\Downloads\\Видео.mp4\n"))
	if e != nil || len(got) != 3 || got[0] != 42 || got[1] != 100 || !strings.HasSuffix(o.filename, "Видео.mp4") {
		t.Fatal(got, o.filename, e)
	}
}
func TestPublish(t *testing.T) {
	dir := t.TempDir()
	work := t.TempDir()
	for _, s := range []string{"../out.mp4", "program.exe", "bad.mp3", ""} {
		if _, e := publish(work, dir, s); e == nil {
			t.Fatal(s)
		}
	}
	for _, folder := range []string{work, dir} {
		if e := os.WriteFile(filepath.Join(folder, "А.mp4"), []byte(folder), 0600); e != nil {
			t.Fatal(e)
		}
	}
	p, e := publish(work, dir, "А.mp4")
	if e != nil || filepath.Base(p) != "А (2).mp4" {
		t.Fatal(p, e)
	}
	data, e := os.ReadFile(filepath.Join(dir, "А.mp4"))
	if e != nil || string(data) != dir {
		t.Fatal("overwritten")
	}
}
func TestCancelBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dir := t.TempDir()
	_, e := download(ctx, request{"youtu.be/AbC_123-456", dir, formats[0]}, t.TempDir(), func(string, int) {})
	if e != context.Canceled {
		t.Fatal(e)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatal(entries)
	}
}
