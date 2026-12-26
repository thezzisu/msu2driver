package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const RepoSlug = "thezzisu/msu2driver"

type releaseInfo struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

// Update downloads the latest GitHub Release for this OS/Arch, verifies SHA256, and replaces the current binary.
func Update(currentVersion string, checkOnly bool) (string, bool, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	url := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", RepoSlug)
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("User-Agent", "msu2driver/"+currentVersion)
	resp, err := client.Do(req)
	if err != nil {
		return "", false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("release lookup failed: HTTP %d", resp.StatusCode)
	}
	var rel releaseInfo
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return "", false, err
	}
	if rel.TagName == "" {
		return "", false, fmt.Errorf("no release tag found")
	}
	if currentVersion != "dev" && strings.TrimPrefix(rel.TagName, "v") == strings.TrimPrefix(currentVersion, "v") {
		return rel.TagName, false, nil
	}
	if checkOnly {
		return rel.TagName, true, nil
	}

	verNoV := strings.TrimPrefix(rel.TagName, "v")
	ext := "tar.gz"
	binName := "msu2driver"
	if runtime.GOOS == "windows" {
		ext = "zip"
		binName = "msu2driver.exe"
	}
	wantAsset := fmt.Sprintf("msu2driver_%s_%s_%s.%s", verNoV, runtime.GOOS, runtime.GOARCH, ext)
	var assetURL, checksumURL string
	for _, a := range rel.Assets {
		if a.Name == wantAsset {
			assetURL = a.BrowserDownloadURL
		}
		if a.Name == "checksums.txt" {
			checksumURL = a.BrowserDownloadURL
		}
	}
	if assetURL == "" || checksumURL == "" {
		return rel.TagName, false, fmt.Errorf("release %s missing %s or checksums.txt", rel.TagName, wantAsset)
	}

	sumData, err := fetchBytes(client, checksumURL)
	if err != nil {
		return rel.TagName, false, err
	}
	wantHash, err := parseChecksum(sumData, wantAsset)
	if err != nil {
		return rel.TagName, false, err
	}
	archiveData, err := fetchBytes(client, assetURL)
	if err != nil {
		return rel.TagName, false, err
	}
	gotHashSum := sha256.Sum256(archiveData)
	gotHash := hex.EncodeToString(gotHashSum[:])
	if !strings.EqualFold(gotHash, wantHash) {
		return rel.TagName, false, fmt.Errorf("checksum mismatch for %s: got %s want %s", wantAsset, gotHash, wantHash)
	}

	var binData []byte
	if ext == "zip" {
		binData, err = extractFromZip(archiveData, binName)
	} else {
		binData, err = extractFromTarGz(archiveData, binName)
	}
	if err != nil {
		return rel.TagName, false, err
	}
	exePath, err := os.Executable()
	if err != nil {
		return rel.TagName, false, err
	}
	exePath, err = filepath.EvalSymlinks(exePath)
	if err != nil {
		return rel.TagName, false, err
	}
	if err := replaceFile(exePath, binData); err != nil {
		return rel.TagName, false, err
	}
	return rel.TagName, true, nil
}

func fetchBytes(c *http.Client, url string) ([]byte, error) {
	resp, err := c.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %d", url, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func parseChecksum(data []byte, assetName string) (string, error) {
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && strings.TrimPrefix(fields[1], "*") == assetName {
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("checksum for %s not found", assetName)
}

func extractFromTarGz(data []byte, wantName string) ([]byte, error) {
	gr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer gr.Close()
	tr := tar.NewReader(gr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if filepath.Base(hdr.Name) == wantName {
			return io.ReadAll(tr)
		}
	}
	return nil, fmt.Errorf("%s not found in archive", wantName)
}

func extractFromZip(data []byte, wantName string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if filepath.Base(f.Name) == wantName {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(rc)
		}
	}
	return nil, fmt.Errorf("%s not found in zip archive", wantName)
}

func replaceFile(dst string, data []byte) error {
	dir := filepath.Dir(dst)
	tmp := filepath.Join(dir, "."+filepath.Base(dst)+".new")
	if err := os.WriteFile(tmp, data, 0o755); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		bak := dst + ".old"
		_ = os.Remove(bak)
		if err := os.Rename(dst, bak); err != nil {
			_ = os.Remove(tmp)
			return err
		}
		if err := os.Rename(tmp, dst); err != nil {
			_ = os.Rename(bak, dst)
			return err
		}
		return nil
	}
	return os.Rename(tmp, dst)
}
