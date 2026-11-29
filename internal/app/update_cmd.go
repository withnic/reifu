package app

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/sysenv"
)

const archiveLimit = 32 << 20
const binaryLimit = 24 << 20
const downloadTimeout = 60 * time.Second

type updateResult struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Updated bool   `json:"updated"`
	Path    string `json:"path"`
	Asset   string `json:"asset,omitempty"`
}

func (c CLI) update(args []string) error {
	f := c.flags("update", "")
	asJSON := f.Bool("json", false, "emit the update result as JSON")
	dryRun := f.Bool("dry-run", false, "preview the update without downloading assets")
	operands, err := c.parseFlags(f, "update", "", args)
	if err != nil {
		return err
	}
	if len(operands) != 0 {
		return errors.New("update command takes no positional arguments")
	}

	info := CurrentVersionInfo()
	endpoint, client := c.releaseSource()
	check, latest, err := checkRelease(endpoint, client, info.Version, 10*time.Second)
	if err != nil {
		return fmt.Errorf("確かめられませんでした（%w）", err)
	}
	executable := os.Executable
	if c.updates != nil && c.updates.executable != nil {
		executable = c.updates.executable
	}
	path, err := executable()
	if err != nil {
		return fmt.Errorf("実行ファイルを特定できません: %w", err)
	}
	resolved, err := sysenv.ResolvePath(path)
	if err != nil {
		return updateLocationError(path, "", err)
	}
	result := updateResult{From: check.Current, To: check.Latest, Path: resolved}
	if !check.UpdateAvailable {
		if *asJSON {
			return writeJSON(c.Stdout, result)
		}
		if !check.Comparable {
			_, err = fmt.Fprintf(c.Stdout, "reifu %s（最新 %s）。比べられません\n", result.From, result.To)
		} else {
			_, err = fmt.Fprintf(c.Stdout, "reifu %s は最新です\n", result.From)
		}
		return err
	}

	ext, binaryName := ".tar.gz", "reifu"
	if info.OS == "windows" {
		ext, binaryName = ".zip", "reifu.exe"
	}
	asset := fmt.Sprintf("reifu_%s_%s_%s%s", result.To, info.OS, info.Arch, ext)
	if *dryRun {
		if *asJSON {
			result.Asset = asset
			return writeJSON(c.Stdout, result)
		}
		_, err = fmt.Fprintf(c.Stdout, "%s の reifu を %s から %s に更新します（配布物 %s）\n", result.Path, result.From, result.To, asset)
		return err
	}

	manager := sysenv.ExecutableManager(path, resolved)
	if manager != "" {
		return updateLocationError(resolved, manager, nil)
	}
	original, err := os.Lstat(resolved)
	if err != nil {
		return updateLocationError(resolved, "", err)
	}
	if !original.Mode().IsRegular() || original.Mode().Perm()&0222 == 0 {
		return updateLocationError(resolved, "", nil)
	}

	var archiveURL, checksumURL string
	for _, entry := range latest.Assets {
		switch entry.Name {
		case asset:
			archiveURL = entry.URL
		case "checksums.txt":
			checksumURL = entry.URL
		}
	}
	if archiveURL == "" || checksumURL == "" {
		return fmt.Errorf("Release に %s または checksums.txt がありません", asset)
	}
	checksums, err := fetchReleaseFile(checksumURL, client, downloadTimeout, releaseLimit)
	if err != nil {
		return fmt.Errorf("checksums.txt を取得できません: %w", err)
	}
	archive, err := fetchReleaseFile(archiveURL, client, downloadTimeout, archiveLimit)
	if err != nil {
		return fmt.Errorf("%s を取得できません: %w", asset, err)
	}
	if err := verifyChecksum(checksums, archive, asset); err != nil {
		return err
	}
	binary, err := extractExecutable(archive, ext, binaryName)
	if err != nil {
		return fmt.Errorf("%s を展開できません: %w", asset, err)
	}
	err = fsx.ReplaceExecutable(resolved, original, binary, func() error {
		return verifyInstalledVersion(resolved, result.To)
	})
	if errors.Is(err, fsx.ErrExecutableLocation) {
		return updateLocationError(resolved, "", err)
	}
	if err != nil {
		return err
	}
	result.Updated = true
	if *asJSON {
		return writeJSON(c.Stdout, result)
	}
	_, err = fmt.Fprintf(c.Stdout, "reifu を %s から %s に更新しました\n", result.From, result.To)
	return err
}

func updateLocationError(path, manager string, cause error) error {
	message := fmt.Sprintf("この場所の reifu は更新できません（%s）。入れたときの方法で更新してください", path)
	if manager == "go" {
		message += "（go install github.com/withnic/reifu/cmd/reifu@latest）"
	}
	if cause != nil {
		return fmt.Errorf("%s: %w", message, cause)
	}
	return errors.New(message)
}

func verifyChecksum(checksums, archive []byte, asset string) error {
	want := fmt.Sprintf("%x", sha256.Sum256(archive))
	matches := 0
	for _, line := range strings.Split(string(checksums), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || strings.TrimPrefix(fields[1], "*") != asset {
			continue
		}
		matches++
		if !strings.EqualFold(want, fields[0]) {
			return fmt.Errorf("%s の SHA-256 が一致しません", asset)
		}
	}
	if matches != 1 {
		return fmt.Errorf("checksums.txt に %s の一意な SHA-256 がありません", asset)
	}
	return nil
}

func extractExecutable(archive []byte, ext, name string) ([]byte, error) {
	if ext == ".zip" {
		z, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
			return nil, err
		}
		for _, entry := range z.File {
			if strings.TrimPrefix(entry.Name, "./") != name || !entry.Mode().IsRegular() {
				continue
			}
			if entry.UncompressedSize64 > binaryLimit {
				return nil, errors.New("実行ファイルが展開上限を超えています")
			}
			file, err := entry.Open()
			if err != nil {
				return nil, err
			}
			defer file.Close()
			return readExecutable(file)
		}
	} else {
		gz, err := gzip.NewReader(bytes.NewReader(archive))
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		reader := tar.NewReader(io.LimitReader(gz, archiveLimit))
		for {
			header, err := reader.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			if strings.TrimPrefix(header.Name, "./") != name || header.Typeflag != tar.TypeReg {
				continue
			}
			if header.Size > binaryLimit {
				return nil, errors.New("実行ファイルが展開上限を超えています")
			}
			return readExecutable(reader)
		}
	}
	return nil, fmt.Errorf("配布物に %s がありません", name)
}

func readExecutable(reader io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, binaryLimit+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > binaryLimit {
		return nil, errors.New("実行ファイルのサイズが範囲外です")
	}
	return data, nil
}

func verifyInstalledVersion(path, expected string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "version", "--json")
	cmd.Dir = filepath.Dir(path)
	cmd.WaitDelay = time.Second
	data, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("%s の更新後の版を確認できません: %w", path, err)
	}
	var info VersionInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return fmt.Errorf("%s の更新後の版を読み取れません: %w", path, err)
	}
	actual, ok := numericVersion(info.Version)
	want, _ := numericVersion(expected)
	if !ok || actual != want {
		return fmt.Errorf("%s の更新後の版が一致しません（期待 %s、実際 %q）", path, expected, info.Version)
	}
	return nil
}
