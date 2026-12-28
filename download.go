package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type format struct {
	label  string
	height int
	audio  bool
}

var formats = []format{
	{"Лучшее качество", 0, false},
	{"Видео до 2160p (4K)", 2160, false},
	{"Видео до 1440p", 1440, false},
	{"Видео до 1080p", 1080, false},
	{"Видео до 720p", 720, false},
	{"Видео до 480p", 480, false},
	{"Аудио MP3", 0, true},
}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
var badURL = errors.New("Вставьте ссылку на отдельное видео YouTube или Shorts.")

func videoURL(input string) (string, error) {
	s := strings.TrimSpace(input)
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, e := url.Parse(s)
	if e != nil || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", badURL
	}
	p := strings.Split(strings.Trim(u.Path, "/"), "/")
	var id string
	switch strings.ToLower(u.Host) {
	case "youtu.be", "www.youtu.be":
		if len(p) == 1 {
			id = p[0]
		}
	case "youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com", "www.youtube-nocookie.com":
		if len(p) == 1 && p[0] == "watch" {
			id = u.Query().Get("v")
		}
		if len(p) == 2 && (p[0] == "shorts" || p[0] == "embed" || p[0] == "live") {
			id = p[1]
		}
	}
	if !idPattern.MatchString(id) {
		return "", badURL
	}
	return "https://www.youtube.com/watch?v=" + id, nil
}

type progress func(string, int)
type request struct {
	link, folder string
	choice       format
}

func (r request) arguments(bin string) []string {
	a := []string{"--ignore-config", "--no-plugin-dirs", "--no-remote-components", "--no-playlist",
		"--encoding", "utf-8", "--no-colors", "--no-simulate", "--newline", "--progress", "--progress-delta", "0.3",
		"--progress-template", "download:PROG:%(progress._percent_str)s",
		"--progress-template", "postprocess:POST", "--print", "after_move:FILE:%(filepath)s",
		"--no-overwrites", "--windows-filenames", "--socket-timeout", "25", "--abort-on-unavailable-fragments",
		"--ffmpeg-location", bin, "--js-runtimes", "deno:" + filepath.Join(bin, "deno.exe"),
		"-o", "%(title).85s [%(id)s].%(ext)s"}
	if r.choice.audio {
		a = append(a, "-f", "ba/b", "-x", "--audio-format", "mp3", "--audio-quality", "0")
	} else {
		filter := ""
		if r.choice.height > 0 {
			filter = fmt.Sprintf("[height<=%d]", r.choice.height)
		}
		a = append(a, "-f", "bv"+filter+"+ba/b"+filter, "-S", "res,fps,vcodec:h264,acodec:aac", "--merge-output-format", "mp4/mkv")
	}
	return append(a, "--", r.link)
}

type output struct {
	report            progress
	filename, problem string
}

func (o *output) read(src io.Reader) error {
	s := bufio.NewScanner(src)
	s.Buffer(make([]byte, 4096), 1024*1024)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		switch {
		case strings.HasPrefix(line, "PROG:"):
			amount := strings.TrimSpace(strings.TrimPrefix(line, "PROG:"))
			if n, e := strconv.ParseFloat(strings.TrimSuffix(amount, "%"), 64); e == nil && n >= 0 && n <= 100 {
				o.report("Скачивание дорожки  ·  "+amount, int(n))
			} else {
				o.report("Скачивание…", 0)
			}
		case line == "POST":
			o.report("Обработка файла…", 100)
		case strings.HasPrefix(line, "FILE:"):
			o.filename = filepath.Base(strings.TrimPrefix(line, "FILE:"))
		case strings.HasPrefix(line, "ERROR:"):
			o.problem = strings.TrimSpace(strings.TrimPrefix(line, "ERROR:"))
		}
	}
	return s.Err()
}

func (o *output) failure(e error) error {
	p := strings.ToLower(o.problem)
	switch {
	case strings.Contains(p, "requested format"):
		return errors.New("Это качество недоступно. Выберите «Лучшее качество».")
	case strings.Contains(p, "confirm you") && strings.Contains(p, "bot"):
		return errors.New("YouTube запросил подтверждение, что вы не робот. Программа не поддерживает вход в аккаунт.")
	case strings.Contains(p, "private video"), strings.Contains(p, "unavailable"), strings.Contains(p, "sign in"):
		return errors.New("Видео недоступно или требует входа в аккаунт.")
	case strings.Contains(p, "no space"):
		return errors.New("На диске недостаточно места.")
	case o.problem != "":
		return errors.New(o.problem)
	}
	return fmt.Errorf("Не удалось скачать видео. Проверьте подключение и компоненты. %w", e)
}

// Download to an isolated directory on the destination volume. Publish only a
// complete media file, without replacing an earlier download.
func download(ctx context.Context, r request, bin string, report progress) (string, error) {
	canonical, e := videoURL(r.link)
	if e != nil {
		return "", e
	}
	r.link = canonical
	if !filepath.IsAbs(r.folder) {
		return "", errors.New("Укажите полный путь к папке.")
	}
	if e = os.MkdirAll(r.folder, 0755); e != nil {
		return "", e
	}
	work, e := os.MkdirTemp(r.folder, ".yt-")
	if e != nil {
		return "", e
	}
	defer os.RemoveAll(work)
	report("Получение сведений о видео…", 0)
	cmd := exec.CommandContext(ctx, filepath.Join(bin, "yt-dlp.exe"), r.arguments(bin)...)
	cmd.Dir = work
	prepare(cmd)
	stdout, e := cmd.StdoutPipe()
	if e != nil {
		return "", e
	}
	cmd.Stderr = cmd.Stdout
	if e = cmd.Start(); e != nil {
		return "", e
	}
	out := output{report: report}
	scanErr := out.read(stdout)
	if scanErr != nil {
		_ = cmd.Cancel()
	}
	err := cmd.Wait()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if scanErr != nil {
		return "", scanErr
	}
	if err != nil {
		return "", out.failure(err)
	}
	return publish(work, r.folder, out.filename)
}

func publish(work, folder, name string) (string, error) {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".mp4", ".mkv", ".webm", ".mp3", ".mov", ".avi", ".m4v", ".3gp":
	default:
		return "", errors.New("Готовый медиафайл не найден.")
	}
	if !filepath.IsLocal(name) || filepath.Base(name) != name || strings.Contains(name, ":") {
		return "", errors.New("Некорректное имя файла.")
	}
	src := filepath.Join(work, name)
	info, e := os.Lstat(src)
	if e != nil {
		return "", e
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return "", errors.New("Файл повреждён или пуст.")
	}
	for n := 1; ; n++ {
		candidate := name
		if n > 1 {
			candidate = fmt.Sprintf("%s (%d)%s", name[:len(name)-len(ext)], n, ext)
		}
		dst := filepath.Join(folder, candidate)
		if e = moveNew(src, dst); !errors.Is(e, os.ErrExist) {
			return dst, e
		}
	}
}
