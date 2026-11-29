package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const latestReleaseURL = "https://api.github.com/repos/withnic/reifu/releases/latest"
const releaseLimit = 1 << 20

var githubReleaseClient = &http.Client{
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) >= 10 {
			return errors.New("Release のリダイレクト先が無効です")
		}
		return nil
	},
}

type release struct {
	Tag        string `json:"tag_name"`
	URL        string `json:"html_url"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

type versionCheck struct {
	Current         string `json:"current"`
	Latest          string `json:"latest"`
	UpdateAvailable bool   `json:"update_available"`
	URL             string `json:"url"`
	Comparable      bool   `json:"comparable"`
}

func numericVersion(value string) ([3]uint64, bool) {
	var version [3]uint64
	parts := strings.Split(strings.TrimPrefix(value, "v"), ".")
	if len(parts) != len(version) {
		return version, false
	}
	for i, part := range parts {
		for _, ch := range part {
			if ch < '0' || ch > '9' {
				return version, false
			}
		}
		number, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return version, false
		}
		version[i] = number
	}
	return version, true
}

func checkRelease(endpoint string, client *http.Client, current string, timeout time.Duration) (versionCheck, release, error) {
	var latest release
	data, err := fetchReleaseFile(endpoint, client, timeout, releaseLimit)
	if err != nil {
		return versionCheck{}, latest, err
	}
	if err := json.Unmarshal(data, &latest); err != nil {
		return versionCheck{}, latest, fmt.Errorf("Release JSON: %w", err)
	}
	next, valid := numericVersion(latest.Tag)
	if !valid || latest.Draft || latest.Prerelease || !validReleaseURL(latest.URL) {
		return versionCheck{}, latest, errors.New("有効な正式版の Release がありません")
	}
	now, comparable := numericVersion(current)
	result := versionCheck{
		Current: strings.TrimPrefix(current, "v"), Latest: strings.TrimPrefix(latest.Tag, "v"),
		URL: latest.URL, Comparable: comparable,
	}
	if comparable {
		for i := range now {
			if now[i] != next[i] {
				result.UpdateAvailable = now[i] < next[i]
				break
			}
		}
	}
	return result, latest, nil
}

func validReleaseURL(value string) bool {
	u, err := url.Parse(value)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil
}

func fetchReleaseFile(endpoint string, client *http.Client, timeout time.Duration, limit int64) ([]byte, error) {
	if !validReleaseURL(endpoint) {
		return nil, errors.New("無効な取得先 URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if client == githubReleaseClient && request.URL.Scheme != "https" {
		return nil, errors.New("Release の取得には HTTPS が必要です")
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("応答が上限の %d バイトを超えています", limit)
	}
	return data, nil
}

func (c CLI) releaseSource() (string, *http.Client) {
	if c.updates != nil && c.updates.endpoint != "" {
		return c.updates.endpoint, c.updates.client
	}
	return latestReleaseURL, githubReleaseClient
}

func (c CLI) checkVersion(current string, asJSON bool) error {
	endpoint, client := c.releaseSource()
	result, _, err := checkRelease(endpoint, client, current, 10*time.Second)
	if err != nil {
		return fmt.Errorf("確かめられませんでした（%w）", err)
	}
	if asJSON {
		return writeJSON(c.Stdout, result)
	}
	switch {
	case !result.Comparable:
		_, err = fmt.Fprintf(c.Stdout, "reifu %s（最新 %s）。比べられません\n", result.Current, result.Latest)
	case result.UpdateAvailable:
		_, err = fmt.Fprintf(c.Stdout, "reifu %s（最新 %s）。新しい版があります。reifu update で更新できます\n", result.Current, result.Latest)
	default:
		_, err = fmt.Fprintf(c.Stdout, "reifu %s は最新です\n", result.Current)
	}
	return err
}
