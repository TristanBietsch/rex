package notify

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// ErrNoBackend is Post's error on a system with no way to post.
var ErrNoBackend = errors.New("no desktop notification backend (macOS: osascript; Linux: notify-send)")

// postTimeout bounds one backend command.
const postTimeout = 10 * time.Second

// backend is one command that posts a note.
type backend struct {
	name string
	path string
	args func(Note) []string
}

// CmdPoster posts through the first backend command that succeeds. A
// backend that fails is logged once and the next one is tried.
type CmdPoster struct {
	backends []backend
	run      func(ctx context.Context, path string, args ...string) error
	warned   sync.Map // backend name -> struct{}
}

// Detect returns the poster for this system: on macOS terminal-notifier
// when installed, then osascript; on Linux notify-send when installed;
// nothing elsewhere.
func Detect() *CmdPoster {
	return detect(runtime.GOOS, exec.LookPath, runCmd)
}

func detect(goos string, look func(string) (string, error), run func(context.Context, string, ...string) error) *CmdPoster {
	p := &CmdPoster{run: run}
	switch goos {
	case "darwin":
		// The daemon's PATH may not have Homebrew on it.
		if path := find(look, "terminal-notifier", "/opt/homebrew/bin", "/usr/local/bin"); path != "" {
			p.backends = append(p.backends, backend{"terminal-notifier", path, terminalNotifierArgs})
		}
		p.backends = append(p.backends, backend{"osascript", "/usr/bin/osascript", osascriptArgs})
	case "linux", "freebsd", "openbsd", "netbsd":
		if path := find(look, "notify-send"); path != "" {
			p.backends = append(p.backends, backend{"notify-send", path, notifySendArgs})
		}
	}
	return p
}

// find looks name up on PATH, then in dirs.
func find(look func(string) (string, error), name string, dirs ...string) string {
	if path, err := look(name); err == nil {
		return path
	}
	for _, d := range dirs {
		if path, err := look(filepath.Join(d, name)); err == nil {
			return path
		}
	}
	return ""
}

// Backends names the backends in the order they are tried.
func (p *CmdPoster) Backends() []string {
	names := make([]string, 0, len(p.backends))
	for _, b := range p.backends {
		names = append(names, b.name)
	}
	return names
}

// Post shows n through the first backend that succeeds.
func (p *CmdPoster) Post(n Note) (string, error) {
	if len(p.backends) == 0 {
		return "", ErrNoBackend
	}
	var errs []error
	for _, b := range p.backends {
		ctx, cancel := context.WithTimeout(context.Background(), postTimeout)
		err := p.run(ctx, b.path, b.args(n)...)
		cancel()
		if err == nil {
			return b.name, nil
		}
		if _, seen := p.warned.LoadOrStore(b.name, struct{}{}); !seen {
			slog.Warn("notify: backend failed; trying the next one", "backend", b.name, "err", err)
		}
		errs = append(errs, fmt.Errorf("%s: %w", b.name, err))
	}
	return "", errors.Join(errs...)
}

// runCmd runs a backend command, with its output in the error.
func runCmd(ctx context.Context, path string, args ...string) error {
	out, err := exec.CommandContext(ctx, path, args...).CombinedOutput()
	if err != nil && len(out) > 0 {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return err
}

// osascriptArgs passes the text as arguments of a run handler, never as
// script source, so no quote in it can change the script. The title comes
// first and starts with "rex", so osascript reads no argument as a flag.
func osascriptArgs(n Note) []string {
	return []string{
		"-e", "on run argv",
		"-e", "display notification (item 2 of argv) with title (item 1 of argv) subtitle (item 3 of argv)",
		"-e", "end run",
		n.Title, n.Body, n.Subtitle,
	}
}

// terminalNotifierArgs groups by fleet or session (a newer note replaces
// the older one in Notification Center) and brings Activate to the front on
// a click.
func terminalNotifierArgs(n Note) []string {
	args := []string{"-title", n.Title, "-message", n.Body, "-group", "rex-" + n.Group}
	if n.Subtitle != "" {
		args = append(args, "-subtitle", n.Subtitle)
	}
	if n.Activate != "" {
		args = append(args, "-activate", n.Activate)
	}
	return args
}

// notifySendArgs: the synchronous hint makes servers that support it
// replace the group's older note. The body may be read as markup, so it is
// escaped.
func notifySendArgs(n Note) []string {
	urgency := "normal"
	if n.Urgent {
		urgency = "critical"
	}
	body := n.Body
	if n.Subtitle != "" {
		body = n.Subtitle + "\n" + body
	}
	return []string{
		"-a", "rex", "-u", urgency,
		"-h", "string:x-canonical-private-synchronous:rex-" + n.Group,
		"--", n.Title, html.EscapeString(body),
	}
}
