package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/sysenv"
)

type updateOptions struct {
	endpoint   string
	client     *http.Client
	executable func() (string, error)
	cacheDir   func() (string, error)
	now        func() time.Time
	isTerminal func() bool
}

type updateCache struct {
	CheckedAt time.Time     `json:"checked_at"`
	Result    *versionCheck `json:"result"`
}

const updateCacheName = "update-check.json"

func (c CLI) updateNotice(machineOutput bool) {
	if machineOutput || os.Getenv("REIFU_NO_UPDATE_CHECK") == "1" || os.Getenv("CI") != "" {
		return
	}
	version := CurrentVersionInfo().Version
	if _, comparable := numericVersion(version); !comparable {
		return
	}
	cacheDir, clock := os.UserCacheDir, time.Now
	isTerminal := func() bool {
		file, ok := c.Stderr.(*os.File)
		return ok && sysenv.IsTerminal(file)
	}
	if options := c.updates; options != nil {
		if options.cacheDir != nil {
			cacheDir = options.cacheDir
		}
		if options.now != nil {
			clock = options.now
		}
		if options.isTerminal != nil {
			isTerminal = options.isTerminal
		}
	}
	if !isTerminal() {
		return
	}

	check := func(dir string) {
		now := clock()
		if dir != "" && recentlyChecked(dir, now) {
			return
		}
		endpoint, client := c.releaseSource()
		result, _, err := checkRelease(endpoint, client, version, 3*time.Second)
		cache := updateCache{CheckedAt: now.UTC()}
		if err == nil {
			cache.Result = &result
		}
		if dir != "" {
			data, _ := json.Marshal(cache)
			_ = fsx.WriteFileAtomic(dir, updateCacheName, append(data, '\n'))
		}
		if err == nil && result.UpdateAvailable {
			fmt.Fprintf(c.Stderr, "新しい版 v%s があります（今 v%s）。`reifu update` で更新できます\n", result.Latest, result.Current)
		}
	}

	base, err := cacheDir()
	if err != nil || base == "" {
		check("")
		return
	}
	dir := filepath.Join(base, "reifu")
	if recentlyChecked(dir, clock()) {
		return
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		check("")
		return
	}
	entered := false
	err = fsx.WithNamedFileLockTimeout(dir, "update-check.lock", 0, func() error {
		entered = true
		check(dir)
		return nil
	})
	if !entered && err != nil && !errors.Is(err, fsx.ErrLockTimeout) {
		check("")
	}
}

func recentlyChecked(dir string, now time.Time) bool {
	data, err := readRegular(dir, updateCacheName)
	var cache updateCache
	return err == nil && json.Unmarshal(data, &cache) == nil && !cache.CheckedAt.IsZero() &&
		!now.Before(cache.CheckedAt) && now.Sub(cache.CheckedAt) < 24*time.Hour
}
