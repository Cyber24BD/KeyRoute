package sync

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

func parseInt(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0, fmt.Errorf("invalid number %q: %w", s, err)
	}
	return n, nil
}

func parseInt64(s string) (int64, error) {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid number %q: %w", s, err)
	}
	return n, nil
}

var timeLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02T15:04:05.999999999Z07:00",
	"2006-01-02T15:04:05.999999-07:00",
	"2006-01-02T15:04:05.999999999-07",
	"2006-01-02T15:04:05.999999-07",
	"2006-01-02T15:04:05Z07:00",
	"2006-01-02T15:04:05-07:00",
	"2006-01-02 15:04:05.999999999-07",
	"2006-01-02 15:04:05.999999-07",
	"2006-01-02 15:04:05-07",
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999Z07:00",
}

func parseTime(s string) (time.Time, error) {
	v := strings.TrimSpace(s)
	if v == "" {
		return time.Time{}, fmt.Errorf("empty timestamp")
	}
	for _, layout := range timeLayouts {
		if t, err := time.Parse(layout, v); err == nil {
			return t.UTC(), nil
		}
	}
	// Postgres may emit offsets like +00 (already covered) or offsets without a
	// colon in fractional variants. Try a final normalization of trailing Z.
	if strings.HasSuffix(v, "z") {
		if t, err := time.Parse(time.RFC3339Nano, strings.TrimSuffix(v, "z")+"Z"); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid timestamp %q", s)
}

func normalizeTime(s string) string {
	t, err := parseTime(s)
	if err != nil {
		return strings.TrimSpace(s)
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// remoteNewer reports whether remote is strictly newer than local.
func remoteNewer(remote, local string) bool {
	rt, rerr := parseTime(remote)
	lt, lerr := parseTime(local)
	if rerr != nil {
		if local == "" {
			return true
		}
		return remote > local
	}
	if lerr != nil {
		return true
	}
	return rt.After(lt)
}

// remoteNewerOrEqual reports whether remote is at least as new as local.
func remoteNewerOrEqual(remote, local string) bool {
	rt, rerr := parseTime(remote)
	lt, lerr := parseTime(local)
	if rerr != nil {
		if local == "" {
			return true
		}
		return remote >= local
	}
	if lerr != nil {
		return true
	}
	return !rt.Before(lt)
}

func nowStored() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}
