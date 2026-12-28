package app

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/vt"
	"github.com/diiyw/xiterm/internal/config"
	"github.com/diiyw/xiterm/internal/terminal"
	"github.com/diiyw/xiterm/internal/workspace"
	"github.com/onix-engine/onix/window"
)

func TestPollSanitizesWindowTitle(t *testing.T) {
	term := vt.NewEmulator(80, 24)
	defer term.Close()
	session := &terminal.Session{Term: term}
	pane := &workspace.Pane{Session: session}
	a := &App{win: &window.Context{}, tabs: []*workspace.Tab{{Root: workspace.Leaf(pane), Active: pane}}}
	for _, tc := range []struct {
		name, title, want string
	}{
		{"invalid UTF-8", "shell \xff你好", "shell \uFFFD你好"},
		{"embedded NUL", "a\x00b", "a\uFFFDb"},
		{"long Unicode title", strings.Repeat("界", 81), strings.Repeat("界", 79) + "…"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			session.Title = tc.title
			a.poll()
			if want := "XiTerm — " + tc.want; a.lastTitle != want {
				t.Fatalf("window title = %q, want %q", a.lastTitle, want)
			}
		})
	}
}

func TestAnimatedTabDefersOnlyNativeWindowTitle(t *testing.T) {
	a := tabDragApp(t, 2, 1000)
	a.win = &window.Context{}
	a.windowTitleDelay = macWindowTitleDelay
	a.menu = true // No cursor blink to wake the idle loop.
	p := a.pane()
	p.Session.Title = "shell"
	now := time.Now()
	a.updateWindowTitle(p, now)
	for _, title := range []string{"⠋ build", "⠙ build", "⠹ build", "⠸ build", "done"} {
		now = now.Add(100 * time.Millisecond)
		p.Session.Title = title
		a.updateWindowTitle(p, now)
		if a.lastTitle != "XiTerm — shell" || p.Session.Title != title {
			t.Fatalf("native title = %q, tab = %q during %q", a.lastTitle, p.Session.Title, title)
		}
	}
	due := now.Add(macWindowTitleDelay)
	if deadline, idle := a.idleDeadline(); !idle || !deadline.Equal(due) {
		t.Fatalf("idle deadline = %v, idle = %v, want %v", deadline, idle, due)
	}
	a.updateWindowTitle(p, due.Add(-time.Millisecond))
	if a.lastTitle != "XiTerm — shell" {
		t.Fatal("published title before it settled")
	}
	a.updateWindowTitle(p, due)
	if a.lastTitle != "XiTerm — done" || !a.windowTitleAt.IsZero() {
		t.Fatal("stable title did not replace the pending animation")
	}

	p.Session.Title = "pending"
	a.updateWindowTitle(p, due.Add(time.Second))
	a.switchTab(1)
	a.pane().Session.Title = "other"
	a.poll()
	if a.lastTitle != "XiTerm — other" || !a.windowTitleAt.IsZero() {
		t.Fatal("tab switch did not immediately supersede the pending title")
	}
}

func TestPollRemovesSimultaneouslyExitedPanesAcrossTabs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires /bin/sh")
	}
	a := &App{win: &window.Context{}}
	for range 3 {
		tab := &workspace.Tab{}
		for i := range 3 {
			s, err := terminal.Start(config.Profile{Name: fmt.Sprint(i), Shell: "/bin/sh", Args: []string{"-c", "exit"}}, 80, 24, 0, nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(s.Close)
			pane := &workspace.Pane{Session: s}
			if tab.Root == nil {
				tab.Root = workspace.Leaf(pane)
			} else {
				tab.Root.Split(tab.Active, pane, workspace.Columns)
			}
			tab.Active = pane
		}
		a.tabs = append(a.tabs, tab)
	}
	deadline := time.Now().Add(3 * time.Second)
	for len(a.tabs) > 0 && time.Now().Before(deadline) {
		a.poll()
		time.Sleep(time.Millisecond)
	}
	if len(a.tabs) != 0 {
		t.Fatal("poll skipped an exited pane after tab removal")
	}
	for _, entry := range a.pollPanes[:cap(a.pollPanes)] {
		if entry.pane != nil {
			t.Fatal("poll scratch retained a closed session")
		}
	}
}

func TestIdleScheduling(t *testing.T) {
	term := vt.NewEmulator(80, 24)
	defer term.Close()
	pane := &workspace.Pane{Session: &terminal.Session{Term: term}}
	a := &App{win: &window.Context{}, tabs: []*workspace.Tab{{Root: workspace.Leaf(pane), Active: pane}}}
	now := time.Now()
	a.advanceTimers(now)
	if !a.dirty || a.blinkAt != now.Add(550*time.Millisecond) {
		t.Fatal("visible cursor did not schedule its next blink")
	}
	a.dirty = false
	if deadline, idle := a.idleDeadline(); !idle || deadline != a.blinkAt {
		t.Fatal("idle loop did not wait for the cursor blink")
	}
	for _, state := range []string{"hidden cursor", "search", "menu", "overlay", "scrollback", "exited"} {
		t.Run(state, func(t *testing.T) {
			switch state {
			case "hidden cursor":
				_, _ = term.Write([]byte("\x1b[?25l"))
				defer term.Write([]byte("\x1b[?25h"))
			case "search":
				a.search = true
				defer func() { a.search = false }()
			case "menu":
				a.menu = true
				defer func() { a.menu = false }()
			case "overlay":
				a.overlay = "settings"
				defer func() { a.overlay = "" }()
			case "scrollback":
				pane.Scroll = 1
				defer func() { pane.Scroll = 0 }()
			case "exited":
				pane.Session.Exited = true
				defer func() { pane.Session.Exited = false }()
			}
			a.dirty = false
			a.advanceTimers(now.Add(time.Second))
			if a.dirty {
				t.Fatal("invisible cursor triggered a redraw")
			}
			if deadline, idle := a.idleDeadline(); !idle || !deadline.IsZero() {
				t.Fatal("invisible cursor did not allow indefinite idle")
			}
		})
	}
	a.overlay = "settings"
	a.noticeUntil = now.Add(time.Second)
	a.smokeDeadline = now.Add(2 * time.Second)
	if deadline, idle := a.idleDeadline(); !idle || deadline != a.noticeUntil {
		t.Fatal("notice expiry was not scheduled while the cursor was invisible")
	}
	a.advanceTimers(now.Add(time.Second))
	if !a.noticeUntil.IsZero() || !a.dirty {
		t.Fatal("notice expiry did not request a redraw")
	}
	a.dirty = false
	if deadline, idle := a.idleDeadline(); !idle || deadline != a.smokeDeadline {
		t.Fatal("smoke deadline was not scheduled while the cursor was invisible")
	}
	a.win.RequestFrame()
	if _, idle := a.idleDeadline(); idle {
		t.Fatal("explicit frame request was put to sleep")
	}
}

func TestPendingOutputPreventsIdle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires /bin/sh")
	}
	s, err := terminal.Start(config.Profile{Name: "Idle", Shell: "/bin/sh", Args: []string{"-c", "printf ready; read value"}, Directory: t.TempDir()}, 80, 24, 100, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	pane := &workspace.Pane{Session: s}
	a := &App{win: &window.Context{}, overlay: "settings", tabs: []*workspace.Tab{{Root: workspace.Leaf(pane), Active: pane}}}
	deadline := time.Now().Add(3 * time.Second)
	for !s.PendingOutput() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !s.PendingOutput() {
		t.Fatal("shell produced no output")
	}
	if _, idle := a.idleDeadline(); idle {
		t.Fatal("queued output was put to sleep without a wake notification")
	}
}

func TestReturningToLiveScreenWakesBeforeNextPaint(t *testing.T) {
	term := vt.NewEmulator(80, 24)
	defer term.Close()
	pane := &workspace.Pane{Session: &terminal.Session{Term: term}, Scroll: 1}
	a := &App{win: &window.Context{}, tabs: []*workspace.Tab{{Root: workspace.Leaf(pane), Active: pane}}}
	now := time.Now().Add(time.Minute)
	a.advanceTimers(now)
	pane.Scroll = 0
	a.dirty = true
	a.paintAt = now.Add(time.Second / 60)
	a.scheduleMemoryTrim(now)
	if _, idle := a.idleDeadline(); idle {
		t.Fatal("return to live screen slept before restarting the cursor timer")
	}
	a.advanceTimers(now)
	if deadline, idle := a.idleDeadline(); !idle || deadline != a.paintAt {
		t.Fatal("return to live screen lost its pending paint deadline")
	}
}

func TestHiddenSessionRepaintsOnlyForVisibleChanges(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires /bin/sh")
	}
	term := vt.NewEmulator(80, 24)
	defer term.Close()
	visible := &workspace.Pane{Session: &terminal.Session{Term: term, Title: "visible"}}
	a := &App{win: &window.Context{}, cfg: config.Default()}
	hidden, err := a.newPane(config.Profile{Name: "hidden", Shell: "/bin/sh", Args: []string{"-c",
		"printf ready; read first; printf '\\033]2;renamed\\007'; read second; printf '\\r\\nvisible output'; read last"}})
	if err != nil {
		t.Fatal(err)
	}
	defer hidden.Session.Close()
	for _, p := range []*workspace.Pane{visible, hidden} {
		a.tabs = append(a.tabs, &workspace.Tab{Root: workspace.Leaf(p), Active: p})
	}
	pollUntil := func(ready func() bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for !ready() && time.Now().Before(deadline) {
			a.poll()
			time.Sleep(time.Millisecond)
		}
		if !ready() {
			t.Fatal("timed out waiting for shell output")
		}
	}
	pollUntil(func() bool { return hidden.Session.Line(0) == "ready" })
	if a.dirty || a.win.FrameRequested() {
		t.Fatal("ordinary hidden output repainted the foreground")
	}
	hidden.Session.SendText("\r")
	pollUntil(func() bool { return hidden.Session.Title == "renamed" })
	if !a.dirty {
		t.Fatal("hidden tab title did not repaint")
	}
	a.switchTab(1)
	a.dirty = false
	hidden.Session.SendText("\r")
	pollUntil(func() bool { return strings.Contains(hidden.Session.Term.String(), "visible output") })
	if !a.dirty {
		t.Fatal("visible output did not repaint after switching tabs")
	}
}

func TestNativeMouseBatchesPreserveWindowRefresh(t *testing.T) {
	a := &App{win: &window.Context{}}
	now := time.Now()
	a.win.RequestFrame()
	a.nativeMouseMove = true
	a.advanceTimers(now)
	first, idle := a.idleDeadline()
	if a.dirty || !idle || !first.After(now) || first.After(now.Add(100*time.Millisecond)) {
		t.Fatal("pointer batch did not schedule a bounded surface refresh")
	}
	a.win.RequestFrame()
	a.nativeMouseMove = true
	a.advanceTimers(now.Add(time.Millisecond))
	if next, _ := a.idleDeadline(); a.dirty || next != first {
		t.Fatal("repeated mouse motion postponed or forced a frame")
	}
	a.advanceTimers(first)
	if !a.frameReady(first) || !a.pointerRefreshAt.IsZero() {
		t.Fatal("coalesced window refresh was lost")
	}
	a.dirty = false
	a.win.RequestFrame()
	a.advanceTimers(first.Add(time.Millisecond))
	if !a.dirty {
		t.Fatal("standalone window refresh was deferred")
	}
}

func TestPaintPacingSchedulesSleepWithoutBlockingEvents(t *testing.T) {
	a := &App{win: &window.Context{}, dirty: true}
	now := time.Now()
	if !a.frameReady(now) {
		t.Fatal("initial dirty frame was delayed")
	}
	if a.frameReady(now.Add(time.Millisecond)) {
		t.Fatal("painting exceeded the frame rate limit")
	}
	if deadline, idle := a.idleDeadline(); !idle || deadline != a.paintAt {
		t.Fatal("dirty frame did not schedule a native wait until painting is due")
	}
	// Output may request another frame between paints. It must retain the
	// deadline so frequent wakeups cannot cause unbounded drawing.
	a.win.RequestFrame()
	if deadline, idle := a.idleDeadline(); !idle || deadline != a.paintAt {
		t.Fatal("frame request bypassed paint pacing")
	}
	if !a.frameReady(a.paintAt) {
		t.Fatal("pending frame was not painted at its deadline")
	}
	a.dirty = false
	a.win.TakeFrameRequest()
	if deadline, idle := a.idleDeadline(); !idle || !deadline.IsZero() {
		t.Fatal("clean window did not allow indefinite idle")
	}
}
