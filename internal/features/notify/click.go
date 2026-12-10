package notify

import (
	"os"
	"runtime"
	"strings"
)

// terminalApp is a macOS terminal notify_click_app can name.
type terminalApp struct {
	name, bundle, path string
}

// terminalApps are the known terminals, in the order auto picks them:
// third-party terminals first (installing one is a choice), Terminal last
// (always there).
var terminalApps = []terminalApp{
	{"ghostty", "com.mitchellh.ghostty", "/Applications/Ghostty.app"},
	{"iterm", "com.googlecode.iterm2", "/Applications/iTerm.app"},
	{"wezterm", "com.github.wez.wezterm", "/Applications/WezTerm.app"},
	{"kitty", "net.kovidgoyal.kitty", "/Applications/kitty.app"},
	{"alacritty", "org.alacritty", "/Applications/Alacritty.app"},
	{"warp", "dev.warp.Warp-Stable", "/Applications/Warp.app"},
	{"terminal", "com.apple.Terminal", "/System/Applications/Utilities/Terminal.app"},
}

// Test seams: the system and whether an app is installed.
var (
	clickGOOS = runtime.GOOS
	appExists = func(path string) bool { _, err := os.Stat(path); return err == nil }
)

// ClickApp resolves a notify_click_app value to the bundle id a click
// brings to the front, or "" for no click action: "off", any system but
// macOS, or auto with no known terminal installed. auto picks the first
// installed of terminalApps; a known name (ghostty, iterm, wezterm, kitty,
// alacritty, warp, terminal) maps to its bundle id; anything else is taken
// as a bundle id.
func ClickApp(value string) string {
	v := strings.TrimSpace(value)
	if clickGOOS != "darwin" || v == "" || strings.EqualFold(v, "off") {
		return ""
	}
	if strings.EqualFold(v, "auto") {
		for _, a := range terminalApps {
			if appExists(a.path) {
				return a.bundle
			}
		}
		return ""
	}
	for _, a := range terminalApps {
		if strings.EqualFold(v, a.name) {
			return a.bundle
		}
	}
	return v
}
