// Package limits recognizes agent usage limits in agent output and keeps the
// latest limit for each agent in a per-user file.
package limits

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
	"time"
	// Windows has no system zone database; Claude names an IANA zone.
	_ "time/tzdata"
)

// MaxScanBytes is how much of the end of an attempt's output is examined.
const MaxScanBytes = 64 << 10

// MaxMessageRunes bounds the recorded message line.
const MaxMessageRunes = 500

// Detection is a recognized usage limit. Until is nil when the reset time
// could not be read.
type Detection struct {
	Until   *time.Time
	Message string
}

var (
	codexLimit   = regexp.MustCompile(`(?i)you've hit your usage limit`)
	codexReset   = regexp.MustCompile(`(?i)try again at\s+(.+?)\.?\s*$`)
	claudeLimit  = regexp.MustCompile(`(?i)you've hit your\b.*\blimit`)
	claudeReset  = regexp.MustCompile(`(?i)resets\s+([^()·]+?)\s*(?:\(([^)]+)\))?\s*$`)
	googleLimit  = regexp.MustCompile(`(?i)quota reached|resource_exhausted`)
	googleReset  = regexp.MustCompile(`(?i)resets in\s+((?:\d+h)?(?:\d+m)?(?:\d+s)?)`)
	clockPattern = regexp.MustCompile(`(?i)^(\d{1,2})(?::(\d{2}))?\s*([ap])\.?m\.?$|^(\d{1,2}):(\d{2})$`)
)

// Detect looks for the usage limit message of a built-in agent in the output
// of one attempt. failedAt is when the attempt ended; clock times without a
// date mean their next occurrence after it.
func Detect(agent string, output []byte, failedAt time.Time) (Detection, bool) {
	if len(output) > MaxScanBytes {
		output = output[len(output)-MaxScanBytes:]
	}
	text := strings.ReplaceAll(string(bytes.ToValidUTF8(output, nil)), "’", "'")
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var limit *regexp.Regexp
	switch agent {
	case "codex":
		limit = codexLimit
	case "claude":
		limit = claudeLimit
	case "agy", "gemini":
		limit = googleLimit
	default:
		return Detection{}, false
	}
	// Prefer the latest limit line that says when it resets; agents print
	// several lines for one limit (agy ends with AGY_ERROR without a time).
	var found *Detection
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if !limit.MatchString(line) {
			continue
		}
		d := Detection{Message: truncate(line), Until: resetTime(agent, line, failedAt)}
		if d.Until != nil {
			return d, true
		}
		if found == nil {
			found = &d
		}
	}
	if found == nil {
		return Detection{}, false
	}
	return *found, true
}

func resetTime(agent, line string, failedAt time.Time) *time.Time {
	switch agent {
	case "codex":
		if m := codexReset.FindStringSubmatch(line); m != nil {
			return nextClock(m[1], time.Local, failedAt)
		}
	case "claude":
		if m := claudeReset.FindStringSubmatch(line); m != nil {
			loc := time.Local
			if m[2] != "" {
				if l, err := time.LoadLocation(strings.TrimSpace(m[2])); err == nil {
					loc = l
				}
			}
			return nextClock(m[1], loc, failedAt)
		}
	default:
		if m := googleReset.FindStringSubmatch(line); m != nil && m[1] != "" {
			d, err := time.ParseDuration(m[1])
			if err == nil && d > 0 {
				t := failedAt.Add(d).UTC().Truncate(time.Second)
				return &t
			}
		}
	}
	return nil
}

// nextClock reads "11:30 PM", "4:50am" or "23:30" and returns its first
// occurrence after failedAt in loc. Other forms (with a date) are not read.
func nextClock(value string, loc *time.Location, failedAt time.Time) *time.Time {
	m := clockPattern.FindStringSubmatch(strings.TrimSpace(value))
	if m == nil {
		return nil
	}
	var hour, minute int
	if m[1] != "" {
		hour, _ = strconv.Atoi(m[1])
		if m[2] != "" {
			minute, _ = strconv.Atoi(m[2])
		}
		if hour < 1 || hour > 12 {
			return nil
		}
		hour %= 12
		if strings.EqualFold(m[3], "p") {
			hour += 12
		}
	} else {
		hour, _ = strconv.Atoi(m[4])
		minute, _ = strconv.Atoi(m[5])
		if hour > 23 {
			return nil
		}
	}
	if minute > 59 {
		return nil
	}
	local := failedAt.In(loc)
	t := time.Date(local.Year(), local.Month(), local.Day(), hour, minute, 0, 0, loc)
	if !t.After(failedAt) {
		t = time.Date(local.Year(), local.Month(), local.Day()+1, hour, minute, 0, 0, loc)
	}
	t = t.UTC()
	return &t
}

func truncate(line string) string {
	runes := []rune(line)
	if len(runes) > MaxMessageRunes {
		return string(runes[:MaxMessageRunes])
	}
	return line
}
