package tui

// naTrackRows is the progress bar's height: the step names, then the bar.
const naTrackRows = 2

// naTrackSpan is the progress bar's span on a w-column page (rw in the
// spec's Layout), centered. The task box shares its edges.
func naTrackSpan(w int) int { return min(w-8, 96) }

// naTall reports whether an h-row page gets the tall spacing: three blank
// rows under the progress bar and two under a question, else one and one.
func naTall(h int) bool { return h >= 30 }
