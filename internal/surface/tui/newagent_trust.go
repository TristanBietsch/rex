package tui

import (
	"slices"
)

// The new-agent page's trust step (P2, R21): a radio list of what to do
// about the folder the agent starts in. The question names that folder;
// the "always" row names the folder it saves when that is a parent, and
// with the cursor on it a line under the list says so. space picks the
// cursor's choice, enter picks it and goes on; a launch writes
// auto_trust_dirs only for an explicitly chosen "always". The step is
// skipped when there is nothing to choose (naSkipped): the folder is
// covered, or refused.

// naShowDir is how the page names a folder (naDirName): as it is. Tests
// swap it to keep a temp folder (a different path on each OS) out of a
// golden file.
var naShowDir = func(dir string) string { return dir }

// naTrustChoices is the offer for the folder and the choices the step
// lists: none for a folder an auto_trust_dirs entry already covers, only
// "ask" for one that can never be trusted, else ask and this session, and
// always unless the folder is outside the home folder (nothing to save).
func naTrustChoices(m Model, st *NewAgentState) (trustOffer, []wizTrustMode) {
	o := trustOfferFor(m, spawnCWD(m))
	switch {
	case o.Covered != "":
		return o, nil
	case o.Refused != "":
		return o, []wizTrustMode{trustAsk}
	}
	rows := []wizTrustMode{trustAsk, trustSession}
	if o.AlwaysDir != "" {
		rows = append(rows, trustAlways)
	}
	return o, rows
}

// naClampTrust drops a trust choice the folder does not offer now: one made
// for another folder (the draft outlived a workspace or session switch), or
// one the folder cannot take (covered, refused, outside the home folder for
// "always"). The choice falls back to ask, so a stale one never reaches the
// launch.
func naClampTrust(m Model, st *NewAgentState) {
	if st.Trust == trustAsk {
		return
	}
	_, rows := naTrustChoices(m, st)
	if (st.TrustFor != "" && st.TrustFor != spawnCWD(m)) || !slices.Contains(rows, st.Trust) {
		st.Trust, st.TrustFor = trustAsk, ""
	}
}

// naSyncTrustCur puts the trust cursor on the current choice.
func naSyncTrustCur(m Model, st *NewAgentState) {
	naClampTrust(m, st)
	_, rows := naTrustChoices(m, st)
	st.TrustCur = max(slices.Index(rows, st.Trust), 0)
}

// naPickTrust is space and enter on the trust step: the cursor's choice
// becomes the choice. False when the folder offers none.
func naPickTrust(m Model) bool {
	st := m.NewAgent
	_, rows := naTrustChoices(m, st)
	if len(rows) == 0 {
		return false
	}
	st.Trust = rows[min(max(st.TrustCur, 0), len(rows)-1)]
	st.TrustFor = spawnCWD(m)
	return true
}
