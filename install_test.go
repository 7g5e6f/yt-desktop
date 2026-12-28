package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackages(t *testing.T) {
	dir := os.Getenv("YT_TEST_BIN")
	if dir == "" {
		t.Skip("Set YT_TEST_BIN to an empty directory for the live GitHub test")
	}
	if e := ensureTools(context.Background(), dir, func(s string, n int) {
		if n%25 == 0 {
			t.Log(s)
		}
	}); e != nil {
		t.Fatal(e)
	}
	for _, c := range dependencies {
		if !c.ready(dir) {
			t.Fatal(c.label)
		}
	}
}
func TestVerify(t *testing.T) {
	a := asset{Size: 3, Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("abc")))}
	for _, s := range []string{"abc", "bad", "a", "abcd"} {
		e := a.save(strings.NewReader(s), filepath.Join(t.TempDir(), "tool"), func(string, int) {}, "tool")
		if (e == nil) != (s == "abc") {
			t.Fatal(s, e)
		}
	}
}
func TestArchive(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "pkg.zip")
	f, e := os.Create(file)
	if e != nil {
		t.Fatal(e)
	}
	z := zip.NewWriter(f)
	for _, name := range []string{"pkg/bin/ffmpeg.exe", "pkg/bin/ffprobe.exe", "pkg/other.exe"} {
		w, e := z.Create(name)
		if e != nil {
			t.Fatal(e)
		}
		w.Write([]byte("tool"))
	}
	z.Close()
	f.Close()
	if e = unpack(context.Background(), file, dir, dependencies[2].files); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(dir, "other.exe")); !os.IsNotExist(e) {
		t.Fatal("unexpected file")
	}
	if e = unpack(context.Background(), file, dir, []string{"missing.exe"}); e == nil {
		t.Fatal("missing tool accepted")
	}
}
