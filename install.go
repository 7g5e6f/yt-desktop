package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

type component struct {
	label, repo, asset string
	files              []string
}

var dependencies = []component{
	{"yt-dlp", "yt-dlp/yt-dlp", "yt-dlp.exe", []string{"yt-dlp.exe"}},
	{"Deno", "denoland/deno", "deno-x86_64-pc-windows-msvc.zip", []string{"deno.exe"}},
	{"FFmpeg", "yt-dlp/FFmpeg-Builds", "ffmpeg-master-latest-win64-gpl.zip", []string{"ffmpeg.exe", "ffprobe.exe"}},
}

type asset struct {
	Name   string
	URL    string `json:"browser_download_url"`
	Digest string
	Size   int64
}

func (c component) ready(dir string) bool {
	for _, file := range c.files {
		st, e := os.Lstat(filepath.Join(dir, file))
		if e != nil || !st.Mode().IsRegular() || st.Size() == 0 {
			return false
		}
	}
	return true
}

var githubClient = &http.Client{Timeout: 30 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
	h := req.URL.Hostname()
	if len(via) > 8 || req.URL.Scheme != "https" || !(h == "github.com" || h == "api.github.com" || strings.HasSuffix(h, ".githubusercontent.com")) {
		return errors.New("Недопустимый адрес загрузки.")
	}
	return nil
}}

func fetch(ctx context.Context, url string) (io.ReadCloser, error) {
	req, e := http.NewRequestWithContext(ctx, "GET", url, nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("User-Agent", "YT-Desktop/0.1")
	res, e := githubClient.Do(req)
	if e != nil {
		return nil, e
	}
	if res.StatusCode != 200 {
		res.Body.Close()
		return nil, fmt.Errorf("GitHub: %s", res.Status)
	}
	return res.Body, nil
}

func (c component) latest(ctx context.Context) (asset, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	body, e := fetch(ctx, "https://api.github.com/repos/"+c.repo+"/releases/latest")
	if e != nil {
		return asset{}, e
	}
	defer body.Close()
	var rel struct{ Assets []asset }
	if e = json.NewDecoder(io.LimitReader(body, 4<<20)).Decode(&rel); e != nil {
		return asset{}, e
	}
	for _, a := range rel.Assets {
		if a.Name == c.asset && strings.HasPrefix(a.URL, "https://github.com/"+c.repo+"/releases/download/") && strings.HasPrefix(a.Digest, "sha256:") && len(a.Digest) == 71 && a.Size > 0 && a.Size <= 512<<20 {
			return a, nil
		}
	}
	return asset{}, errors.New("Не удалось найти выпуск с контрольной суммой SHA-256.")
}

func (a asset) save(r io.Reader, dst string, report progress, label string) error {
	f, e := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if e != nil {
		return e
	}
	hash := sha256.New()
	w := io.MultiWriter(hash, f)
	buf := make([]byte, 128*1024)
	var total int64
	last := -1
	for {
		n, readErr := r.Read(buf)
		if n > 0 {
			total += int64(n)
			if total > a.Size {
				f.Close()
				return errors.New("Превышен размер пакета.")
			}
			if _, e = w.Write(buf[:n]); e != nil {
				f.Close()
				return e
			}
			if pct := int(100 * total / a.Size); pct != last {
				report(fmt.Sprintf("Установка %s  ·  %d%%", label, pct), pct)
				last = pct
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			f.Close()
			return readErr
		}
	}
	if e = f.Close(); e != nil {
		return e
	}
	if total != a.Size || fmt.Sprintf("sha256:%x", hash.Sum(nil)) != a.Digest {
		return errors.New("Контрольная сумма пакета не совпала. Повторите попытку.")
	}
	return nil
}

// Extract only known filenames. Archive paths are never used as destinations.
func unpack(ctx context.Context, archive, dir string, files []string) error {
	z, e := zip.OpenReader(archive)
	if e != nil {
		return e
	}
	defer z.Close()
	for _, wanted := range files {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var entry *zip.File
		for _, item := range z.File {
			if path.Base(item.Name) != wanted {
				continue
			}
			if entry != nil || !item.Mode().IsRegular() || item.UncompressedSize64 > 512<<20 || item.UncompressedSize64 == 0 {
				return errors.New("Повреждённый архив.")
			}
			entry = item
		}
		if entry == nil {
			return fmt.Errorf("В архиве отсутствует %s", wanted)
		}
		in, e := entry.Open()
		if e != nil {
			return e
		}
		out, e := os.OpenFile(filepath.Join(dir, wanted), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
		if e != nil {
			in.Close()
			return e
		}
		_, e = io.Copy(out, in)
		in.Close()
		closeErr := out.Close()
		if e != nil {
			return e
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

func (c component) install(ctx context.Context, dir string, report progress) error {
	report("Проверка выпуска "+c.label+"…", 0)
	a, e := c.latest(ctx)
	if e != nil {
		return e
	}
	temp, e := os.MkdirTemp(dir, "setup-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(temp)
	body, e := fetch(ctx, a.URL)
	if e != nil {
		return e
	}
	target := filepath.Join(temp, c.asset)
	e = a.save(body, target, report, c.label)
	body.Close()
	if e != nil {
		return e
	}
	if strings.HasSuffix(c.asset, ".zip") {
		report("Распаковка "+c.label+"…", 100)
		if e = unpack(ctx, target, temp, c.files); e != nil {
			return e
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	for _, file := range c.files {
		if e = os.Rename(filepath.Join(temp, file), filepath.Join(dir, file)); e != nil {
			return e
		}
	}
	return nil
}

func ensureTools(ctx context.Context, bin string, report progress) error {
	if e := os.MkdirAll(bin, 0700); e != nil {
		return e
	}
	for _, c := range dependencies {
		if !c.ready(bin) {
			if e := c.install(ctx, bin, report); e != nil {
				return fmt.Errorf("Установка %s: %w", c.label, e)
			}
		}
	}
	return nil
}
