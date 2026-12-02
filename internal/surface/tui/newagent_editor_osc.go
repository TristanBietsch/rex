package tui

import (
	"bytes"
	"strconv"
	"strings"
)

// The task editor reports its mode and cursor on a private OSC sequence that
// naVimScript makes vim write; naOSCScan reads it from the PTY output.

// naEditReport is the editor's last OSC 7502 report: Mode is vim's raw
// mode() value (draw it only through a fixed mapping), Line and Col the
// cursor.
type naEditReport struct {
	Mode      string
	Line, Col int
}

const (
	// naOSCIntro starts a mode report.
	naOSCIntro = "\x1b]7502;"
	// naOSCMax bounds a report (introducer, payload and terminator) and so
	// the bytes carried between reads. Longer sequences are dropped.
	naOSCMax = 256
)

// naOSCScan reads mode reports from the editor's output, which arrives in
// chunks that can split a sequence. Modelled on the daemon's OSC 7501
// reader (internal/daemon/adapter/osc_status.go).
type naOSCScan struct {
	carry []byte // an unfinished sequence from earlier reads, <= naOSCMax
}

// Feed scans the next chunk and returns the last complete report in it,
// counting a sequence started in an earlier chunk.
func (s *naOSCScan) Feed(b []byte) (naEditReport, bool) {
	data := b
	if len(s.carry) > 0 {
		data = append(append(make([]byte, 0, len(s.carry)+len(b)), s.carry...), b...)
	}
	s.carry = s.carry[:0]
	var last naEditReport
	found := false
	for {
		i := bytes.Index(data, []byte(naOSCIntro))
		if i < 0 {
			s.carry = append(s.carry, naIntroTail(data)...)
			return last, found
		}
		rest := data[i+len(naOSCIntro):]
		payload, n, status := naScanPayload(rest)
		switch status {
		case naOSCComplete:
			if r, ok := naParseReport(string(payload)); ok {
				last, found = r, true
			}
			data = rest[n:]
		case naOSCNeedMore:
			s.carry = append(s.carry, data[i:]...)
			return last, found
		case naOSCDrop: // resume after the introducer
			data = rest
		}
	}
}

// naOSCStatus is how far naScanPayload got.
type naOSCStatus int

const (
	naOSCComplete naOSCStatus = iota
	naOSCNeedMore
	naOSCDrop
)

// naScanPayload reads one report body from s, the bytes after the
// introducer, ended by BEL or ST. It returns the payload and the bytes used
// with the terminator; naOSCNeedMore when s ends inside a sequence that
// still fits naOSCMax; naOSCDrop when it is too long or another escape cuts
// in.
func naScanPayload(s []byte) (payload []byte, consumed int, status naOSCStatus) {
	limit := naOSCMax - len(naOSCIntro)
	for i, b := range s {
		if i >= limit {
			return nil, 0, naOSCDrop
		}
		switch b {
		case 0x07:
			return s[:i], i + 1, naOSCComplete
		case 0x1b:
			if i+1 == len(s) {
				return nil, 0, naOSCNeedMore // maybe the first byte of ST
			}
			if s[i+1] == '\\' {
				return s[:i], i + 2, naOSCComplete
			}
			return nil, 0, naOSCDrop
		}
	}
	if len(s) >= limit {
		return nil, 0, naOSCDrop
	}
	return nil, 0, naOSCNeedMore
}

// naIntroTail is the longest suffix of data that begins the introducer: the
// only bytes worth carrying when no sequence started.
func naIntroTail(data []byte) []byte {
	for n := min(len(naOSCIntro)-1, len(data)); n > 0; n-- {
		if string(data[len(data)-n:]) == naOSCIntro[:n] {
			return data[len(data)-n:]
		}
	}
	return nil
}

// naParseReport reads "mode=<m>:pos=<line>,<col>". A payload without a
// mode is no report.
func naParseReport(p string) (naEditReport, bool) {
	var r naEditReport
	for _, f := range strings.Split(p, ":") {
		k, v, _ := strings.Cut(f, "=")
		switch k {
		case "mode":
			r.Mode = v
		case "pos":
			l, c, _ := strings.Cut(v, ",")
			r.Line, _ = strconv.Atoi(l)
			r.Col, _ = strconv.Atoi(c)
		}
	}
	return r, r.Mode != ""
}
