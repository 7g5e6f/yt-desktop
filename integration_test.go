//go:build unix

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Exercise the actual command line, download, merge, conversion and final move
// with generated media. Only the test wrapper replaces YouTube with local data.
func TestLocalMedia(t *testing.T) {
	if os.Getenv("YT_TEST_MEDIA") != "1" {
		t.Skip("Set YT_TEST_MEDIA=1 to run FFmpeg + yt-dlp")
	}
	bin := t.TempDir()
	folder := filepath.Join(t.TempDir(), "Тест 100%")
	for _, name := range []string{"ffmpeg", "ffprobe", "yt-dlp"} {
		tool, e := exec.LookPath(name)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.Symlink(tool, filepath.Join(bin, name)); e != nil {
			t.Fatal(e)
		}
	}
	t.Setenv("TEST_TOOLS", bin)
	run := func(tool string, args ...string) string {
		b, e := exec.Command(tool, args...).CombinedOutput()
		if e != nil {
			t.Fatalf("%v: %s", e, b)
		}
		return string(b)
	}
	v := filepath.Join(bin, "video.mp4")
	a := filepath.Join(bin, "audio.m4a")
	run("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25", "-t", "2", "-c:v", "libx264", v)
	run("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "anullsrc", "-t", "2", "-c:a", "aac", a)
	info := fmt.Sprintf(`{"id":"AbC_123-456","title":"Тест","extractor":"test","extractor_key":"Test","webpage_url":"https://example.invalid/","formats":[{"format_id":"video","vcodec":"avc1","acodec":"none","height":240,"width":320,"url":"file://%s","ext":"mp4"},{"format_id":"audio","vcodec":"none","acodec":"mp4a","url":"file://%s","ext":"m4a"}]}`, v, a)
	if e := os.WriteFile(filepath.Join(bin, "info.json"), []byte(info), 0600); e != nil {
		t.Fatal(e)
	}
	writeScript := func(script string) {
		if e := os.WriteFile(filepath.Join(bin, "yt-dlp.exe"), []byte("#!/bin/sh\n"+script), 0700); e != nil {
			t.Fatal(e)
		}
	}
	writeScript(`exec "$TEST_TOOLS/yt-dlp" --enable-file-urls --load-info-json "$TEST_TOOLS/info.json" "$@"`)
	for _, i := range []int{0, 3, len(formats) - 1} {
		progressSeen := false
		file, e := download(context.Background(), request{"youtu.be/AbC_123-456", folder, formats[i]}, bin, func(s string, n int) {
			t.Log(s)
			if strings.HasPrefix(s, "Скачивание") {
				progressSeen = true
			}
		})
		if e != nil || !progressSeen {
			t.Fatal(file, e, progressSeen)
		}
		var result struct {
			Streams []struct {
				Type  string `json:"codec_type"`
				Codec string `json:"codec_name"`
			}
		}
		s := run("ffprobe", "-v", "error", "-show_entries", "stream=codec_name,codec_type", "-of", "json", file)
		if e := json.Unmarshal([]byte(s), &result); e != nil {
			t.Fatal(e)
		}
		if formats[i].audio {
			if len(result.Streams) != 1 || result.Streams[0].Codec != "mp3" {
				t.Fatal(s)
			}
		} else if len(result.Streams) != 2 || result.Streams[0].Type != "video" || result.Streams[1].Type != "audio" {
			t.Fatal(s)
		}
		t.Log(filepath.Base(file))
	}
	writeScript("touch unfinished.part\nexec sleep 20\n")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, e := download(ctx, request{"youtu.be/AbC_123-456", folder, formats[0]}, bin, func(string, int) {})
	if e != context.DeadlineExceeded {
		t.Fatal(e)
	}
	entries, _ := os.ReadDir(folder)
	if len(entries) != 3 {
		t.Fatal("temporary files", entries)
	}
}
