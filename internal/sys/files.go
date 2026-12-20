package sys

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const MaxEditSize = 5 << 20 // 5 MiB

type FileEntry struct {
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	Type      string    `json:"type"` // file | dir | link | other
	Size      int64     `json:"size"`
	Mode      string    `json:"mode"`
	ModTime   time.Time `json:"mtime"`
	Owner     string    `json:"owner"`
	Group     string    `json:"group"`
	Target    string    `json:"target,omitempty"`
	TargetDir bool      `json:"target_dir,omitempty"`
}

type FileContent struct {
	FileEntry
	Content  string `json:"content"`
	Binary   bool   `json:"binary"`
	TooLarge bool   `json:"too_large"`
	Language string `json:"language"`
}

var (
	idCache   = map[string]string{}
	idCacheMu sync.Mutex
)

func lookupID(kind string, id uint32) string {
	k := kind + strconv.Itoa(int(id))
	idCacheMu.Lock()
	defer idCacheMu.Unlock()
	if v, ok := idCache[k]; ok {
		return v
	}
	name := strconv.Itoa(int(id))
	if kind == "u" {
		if u, err := user.LookupId(name); err == nil {
			name = u.Username
		}
	} else if g, err := user.LookupGroupId(name); err == nil {
		name = g.Name
	}
	idCache[k] = name
	return name
}

// CleanPath validates an absolute path from the client.
func CleanPath(p string) (string, error) {
	if p == "" {
		return "", errors.New("empty path")
	}
	if strings.ContainsRune(p, 0) {
		return "", errors.New("bad path")
	}
	if !filepath.IsAbs(p) {
		return "", errors.New("path must be absolute")
	}
	return filepath.Clean(p), nil
}

func entryFor(path string, fi os.FileInfo) FileEntry {
	e := FileEntry{Name: fi.Name(), Path: path, Size: fi.Size(), Mode: fmt.Sprintf("%04o", fi.Mode().Perm()), ModTime: fi.ModTime()}
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		e.Type = "link"
		e.Target, _ = os.Readlink(path)
		if st, err := os.Stat(path); err == nil && st.IsDir() {
			e.TargetDir = true
		}
	case fi.IsDir():
		e.Type = "dir"
	case fi.Mode().IsRegular():
		e.Type = "file"
	default:
		e.Type = "other"
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		e.Owner = lookupID("u", st.Uid)
		e.Group = lookupID("g", st.Gid)
	}
	return e
}

func Stat(path string) (FileEntry, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return FileEntry{}, err
	}
	return entryFor(path, fi), nil
}

func ListDir(path string) ([]FileEntry, error) {
	ents, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	out := make([]FileEntry, 0, len(ents))
	for _, d := range ents {
		fi, err := d.Info()
		if err != nil {
			continue
		}
		out = append(out, entryFor(filepath.Join(path, d.Name()), fi))
	}
	sort.Slice(out, func(i, j int) bool {
		di := out[i].Type == "dir" || out[i].TargetDir
		dj := out[j].Type == "dir" || out[j].TargetDir
		if di != dj {
			return di
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func DetectLanguage(path string) string {
	base := filepath.Base(path)
	ext := strings.ToLower(filepath.Ext(base))
	switch {
	case strings.HasPrefix(path, "/etc/nginx/") || ext == ".nginx":
		return "nginx"
	case strings.HasPrefix(path, "/etc/systemd/") || ext == ".service" || ext == ".timer" || ext == ".socket":
		return "systemd"
	case base == "Dockerfile" || strings.HasPrefix(base, "Dockerfile."):
		return "dockerfile"
	case base == ".env" || strings.HasPrefix(base, ".env.") || ext == ".env" || ext == ".ini" || ext == ".conf" || ext == ".cfg" || ext == ".properties":
		return "properties"
	}
	switch ext {
	case ".py":
		return "python"
	case ".js", ".mjs", ".cjs", ".json", ".ts":
		return "javascript"
	case ".sh", ".bash", ".zsh":
		return "shell"
	case ".yml", ".yaml":
		return "yaml"
	case ".toml":
		return "toml"
	case ".go":
		return "go"
	case ".sql":
		return "sql"
	case ".md":
		return "markdown"
	case ".css", ".scss":
		return "css"
	case ".html", ".xml", ".svg":
		return "xml"
	}
	return "text"
}

func ReadFile(path string) (FileContent, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return FileContent{}, err
	}
	if fi.IsDir() {
		return FileContent{}, errors.New("is a directory")
	}
	lfi, _ := os.Lstat(path)
	fc := FileContent{FileEntry: entryFor(path, lfi), Language: DetectLanguage(path)}
	fc.Size = fi.Size()
	if !fi.Mode().IsRegular() {
		return fc, errors.New("not a regular file")
	}
	if fi.Size() > MaxEditSize {
		fc.TooLarge = true
		return fc, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return fc, err
	}
	head := b
	if len(head) > 8000 {
		head = head[:8000]
	}
	if bytes.IndexByte(head, 0) >= 0 {
		fc.Binary = true
		return fc, nil
	}
	fc.Content = string(b)
	return fc, nil
}

// backup copies path into dir/backups/<timestamp>/<path>.
func backup(dataDir, path string) (string, error) {
	src, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	defer src.Close()
	dst := filepath.Join(dataDir, "backups", time.Now().Format("2006-01-02_150405"), path)
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return "", err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	defer out.Close()
	_, err = io.Copy(out, src)
	return dst, err
}

type SaveResult struct {
	Path   string    `json:"path"`
	Backup string    `json:"backup,omitempty"`
	Checks []Check   `json:"checks"`
	Entry  FileEntry `json:"entry"`
}

type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Output string `json:"output"`
	Hint   string `json:"hint,omitempty"`
}

var ErrConflict = errors.New("file changed on disk since it was opened")

// WriteFile atomically replaces path, keeping mode and ownership, after
// making a backup. If expectMtime is non-zero and differs, ErrConflict.
func WriteFile(dataDir, path, content string, expectMtime time.Time) (SaveResult, error) {
	res := SaveResult{Path: path, Checks: []Check{}}
	mode := os.FileMode(0o644)
	uid, gid := -1, -1
	if fi, err := os.Stat(path); err == nil {
		if fi.IsDir() {
			return res, errors.New("is a directory")
		}
		if !expectMtime.IsZero() && !fi.ModTime().Equal(expectMtime) && fi.ModTime().Unix() != expectMtime.Unix() {
			return res, ErrConflict
		}
		mode = fi.Mode().Perm()
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			uid, gid = int(st.Uid), int(st.Gid)
		}
		b, err := backup(dataDir, path)
		if err != nil {
			return res, fmt.Errorf("backup: %w", err)
		}
		res.Backup = b
	}
	// write through symlinks to the real file
	real := path
	if r, err := filepath.EvalSymlinks(path); err == nil {
		real = r
	}
	tmp, err := os.CreateTemp(filepath.Dir(real), "."+filepath.Base(real)+".rubka-*")
	if err != nil {
		return res, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.WriteString(content); err != nil {
		tmp.Close()
		return res, err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return res, err
	}
	tmp.Close()
	_ = os.Chmod(tmpName, mode)
	if uid >= 0 {
		_ = os.Lchown(tmpName, uid, gid)
	}
	if err := os.Rename(tmpName, real); err != nil {
		return res, err
	}
	res.Checks = Validate(path)
	res.Entry, _ = Stat(path)
	return res, nil
}

// Validate runs a syntax check appropriate for the file, if any.
func Validate(path string) []Check {
	var cs []Check
	switch {
	case strings.HasPrefix(path, "/etc/nginx/"):
		out, ok := NginxTest()
		cs = append(cs, Check{Name: "nginx -t", OK: ok, Output: out, Hint: "Reload nginx to apply"})
	case strings.HasPrefix(path, "/etc/systemd/system/") && (strings.HasSuffix(path, ".service") || strings.HasSuffix(path, ".timer") || strings.HasSuffix(path, ".conf")):
		target := path
		if strings.HasSuffix(path, ".conf") {
			// drop-in: verify the unit it belongs to
			dir := filepath.Base(filepath.Dir(path))
			target = strings.TrimSuffix(dir, ".d")
		}
		out, ok := Combined(20*time.Second, "systemd-analyze", "verify", target)
		if out == "" {
			out = "no problems found"
		}
		cs = append(cs, Check{Name: "systemd-analyze verify", OK: ok, Output: out, Hint: "Run daemon-reload and restart the unit to apply"})
	}
	return cs
}

func Mkdir(path string) error { return os.MkdirAll(path, 0o755) }

func Rename(from, to string) error {
	if _, err := os.Lstat(to); err == nil {
		return errors.New("target already exists")
	}
	return os.Rename(from, to)
}

// Trash moves a path into dataDir/trash instead of deleting it.
func Trash(dataDir, path string) (string, error) {
	if strings.Count(path, "/") < 2 {
		// refuse top-level system dirs like /etc, /usr
		return "", errors.New("refusing to delete a top-level directory")
	}
	dst := filepath.Join(dataDir, "trash", time.Now().Format("2006-01-02_150405"), path)
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return "", err
	}
	if err := os.Rename(path, dst); err != nil {
		// cross-device: fall back to copy is out of scope; report clearly
		return "", fmt.Errorf("move to trash failed: %w", err)
	}
	return dst, nil
}

func CreateFile(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	return f.Close()
}
