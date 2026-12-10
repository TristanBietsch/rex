package settings

import (
	"fmt"
	"slices"
	"strings"
)

// NotifyEventIDs are the events notify_events can name, in the order a
// normalized value lists them.
var NotifyEventIDs = []string{"input", "review", "done", "failed", "crashed"}

// NotifyClickApps are the notify_click_app presets: auto, off and the
// terminals notify.ClickApp knows by name (a notify test keeps the two
// lists equal).
var NotifyClickApps = []string{"auto", "off", "ghostty", "iterm", "wezterm", "kitty", "alacritty", "warp", "terminal"}

// normalizeNotifyClickApp is the Normalize func of notify_click_app: a
// preset (any case) or a bundle id, letters, digits, dots and dashes.
func normalizeNotifyClickApp(v string) (string, error) {
	v = strings.TrimSpace(v)
	if i := slices.IndexFunc(NotifyClickApps, func(p string) bool { return strings.EqualFold(p, v) }); i >= 0 {
		return NotifyClickApps[i], nil
	}
	ok := v != "" && len(v) <= 128 && strings.Contains(v, ".")
	for _, r := range v {
		ok = ok && (r == '.' || r == '-' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
	}
	if !ok {
		return "", fmt.Errorf("%q: use auto, off, a terminal (%s) or a bundle id such as com.mitchellh.ghostty",
			v, strings.Join(NotifyClickApps[2:], ", "))
	}
	return v, nil
}

// normalizeNotifyEvents is the Normalize func of notify_events: a comma
// list of NotifyEventIDs, in their order, each once. Empty means none.
func normalizeNotifyEvents(v string) (string, error) {
	want := map[string]bool{}
	for _, id := range strings.Split(v, ",") {
		id = strings.ToLower(strings.TrimSpace(id))
		if id == "" {
			continue
		}
		if !slices.Contains(NotifyEventIDs, id) {
			return "", fmt.Errorf("unknown event %q (use %s)", id, strings.Join(NotifyEventIDs, ", "))
		}
		want[id] = true
	}
	var keep []string
	for _, id := range NotifyEventIDs {
		if want[id] {
			keep = append(keep, id)
		}
	}
	return strings.Join(keep, ","), nil
}

// ParseQuietHours reads a notify_quiet_hours value, "HH:MM-HH:MM" in local
// time, as minutes after midnight. The range may cross midnight
// (22:00-07:00). ok is false for an empty value (no quiet hours).
func ParseQuietHours(v string) (from, to int, ok bool, err error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, 0, false, nil
	}
	a, b, found := strings.Cut(v, "-")
	if !found {
		return 0, 0, false, fmt.Errorf("quiet hours %q: want HH:MM-HH:MM, for example 22:00-07:00", v)
	}
	if from, err = parseClock(a); err != nil {
		return 0, 0, false, err
	}
	if to, err = parseClock(b); err != nil {
		return 0, 0, false, err
	}
	if from == to {
		return 0, 0, false, fmt.Errorf("quiet hours %q: start and end are the same", v)
	}
	return from, to, true, nil
}

// parseClock reads "H:MM" or "HH:MM" as minutes after midnight.
func parseClock(s string) (int, error) {
	var h, m int
	s = strings.TrimSpace(s)
	if n, err := fmt.Sscanf(s, "%d:%d", &h, &m); err != nil || n != 2 || h < 0 || h > 23 || m < 0 || m > 59 || len(s) > 5 {
		return 0, fmt.Errorf("%q is not a time of day (HH:MM, 00:00 to 23:59)", s)
	}
	return h*60 + m, nil
}

// normalizeQuietHours is the Normalize func of notify_quiet_hours: empty,
// or HH:MM-HH:MM written with two-digit hours.
func normalizeQuietHours(v string) (string, error) {
	from, to, ok, err := ParseQuietHours(v)
	if err != nil || !ok {
		return "", err
	}
	return fmt.Sprintf("%02d:%02d-%02d:%02d", from/60, from%60, to/60, to%60), nil
}
