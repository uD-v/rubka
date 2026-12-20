package main

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type ghRelease struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

func httpGet(url string) (*http.Response, error) {
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("User-Agent", "rubka/"+version)
	c := &http.Client{Timeout: 5 * time.Minute}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return resp, nil
}

func latestRelease() (*ghRelease, error) {
	resp, err := httpGet("https://api.github.com/repos/" + repo + "/releases/latest")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var r ghRelease
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return nil, err
	}
	return &r, nil
}

func cmdUpdate(args []string) error {
	fs := flag.NewFlagSet("update", flag.ExitOnError)
	check := fs.Bool("check", false, "only check for a new version")
	force := fs.Bool("force", false, "reinstall even if up to date")
	_ = fs.Parse(args)

	rel, err := latestRelease()
	if err != nil {
		return err
	}
	fmt.Printf("current: %s, latest: %s\n", version, rel.TagName)
	if rel.TagName == version && !*force {
		fmt.Println("already up to date")
		return nil
	}
	if *check {
		return nil
	}
	if os.Geteuid() != 0 {
		return errors.New("run as root")
	}
	asset := fmt.Sprintf("rubka_linux_%s.tar.gz", runtime.GOARCH)
	var assetURL, sumsURL string
	for _, a := range rel.Assets {
		switch a.Name {
		case asset:
			assetURL = a.URL
		case "checksums.txt":
			sumsURL = a.URL
		}
	}
	if assetURL == "" || sumsURL == "" {
		return fmt.Errorf("release %s has no %s or checksums.txt", rel.TagName, asset)
	}
	want, err := expectedSum(sumsURL, asset)
	if err != nil {
		return err
	}
	tmpDir, err := os.MkdirTemp("", "rubka-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)
	archive := filepath.Join(tmpDir, asset)
	if err := download(assetURL, archive); err != nil {
		return err
	}
	got, err := fileSHA256(archive)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("checksum mismatch: got %s want %s", got, want)
	}
	newBin := filepath.Join(tmpDir, "rubka")
	if err := extractBinary(archive, newBin); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, _ = filepath.EvalSymlinks(exe)
	staged := exe + ".new"
	if err := copyFile(newBin, staged, 0o755); err != nil {
		return err
	}
	backupPath := exe + ".old"
	_ = os.Remove(backupPath)
	if err := os.Rename(exe, backupPath); err != nil {
		return err
	}
	if err := os.Rename(staged, exe); err != nil {
		_ = os.Rename(backupPath, exe)
		return err
	}
	fmt.Println("installed", rel.TagName, "— restarting rubka.service")
	if err := restartAndCheck(); err != nil {
		fmt.Println("new version failed to start, rolling back:", err)
		_ = os.Rename(backupPath, exe)
		_ = exec.Command("systemctl", "restart", "rubka").Run()
		return errors.New("update rolled back")
	}
	fmt.Println("rubka", rel.TagName, "is running")
	return nil
}

func expectedSum(url, name string) (string, error) {
	resp, err := httpGet(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("no checksum for %s", name)
}

func download(url, dst string) error {
	resp, err := httpGet(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, resp.Body)
	return err
}

func fileSHA256(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func extractBinary(archive, dst string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return errors.New("binary not found in archive")
		}
		if err != nil {
			return err
		}
		if filepath.Base(h.Name) == "rubka" && h.Typeflag == tar.TypeReg {
			out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, io.LimitReader(tr, 200<<20)); err != nil {
				out.Close()
				return err
			}
			return out.Close()
		}
	}
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func restartAndCheck() error {
	if err := exec.Command("systemctl", "restart", "rubka").Run(); err != nil {
		return err
	}
	time.Sleep(3 * time.Second)
	out, _ := exec.Command("systemctl", "is-active", "rubka").Output()
	if strings.TrimSpace(string(out)) != "active" {
		return fmt.Errorf("rubka.service is %s", strings.TrimSpace(string(out)))
	}
	return nil
}
