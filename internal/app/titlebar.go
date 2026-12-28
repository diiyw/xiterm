package app

import (
	"runtime"
	"strings"
	"time"

	"github.com/diiyw/xiterm/internal/workspace"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/window"
)

const (
	titleBarInset  float32 = 8
	titleDragWidth float32 = 40
	windowButtonW  float32 = 44
	newTabWidth    float32 = 38
)

const (
	titleDoubleClickInterval = 500 * time.Millisecond
	titleClickDistance       = 5
	macWindowTitleDelay      = 300 * time.Millisecond
)

func (a *App) updateWindowTitle(p *workspace.Pane, now time.Time) {
	// Tabs render the live session title. Updating NSWindow.title for every
	// spinner frame can make AppKit reposition the traffic lights.
	samePane := p == a.titlePane
	if samePane && p.Session.Title == a.lastSessionTitle {
		if a.windowTitleAt.IsZero() || now.Before(a.windowTitleAt) {
			return
		}
	} else {
		a.titlePane, a.lastSessionTitle = p, p.Session.Title
		// A focus change immediately supersedes any pending title.
		if samePane && a.windowTitleDelay > 0 {
			a.windowTitleAt = now.Add(a.windowTitleDelay)
			return
		}
	}

	a.windowTitleAt = time.Time{}
	// Terminal output can supply arbitrary bytes, but native titles require valid text.
	sessionTitle := strings.ToValidUTF8(shorten(p.Session.Title, 80), "\uFFFD")
	title := "XiTerm — " + strings.ReplaceAll(sessionTitle, "\x00", "\uFFFD")
	if title != a.lastTitle {
		a.setNativeWindowTitle(title)
		a.lastTitle = title
	}
}

type titleBarClick struct {
	at   time.Time
	x, y float32
}

func (c titleBarClick) near(x, y float32) bool {
	return abs(x-c.x) < titleClickDistance && abs(y-c.y) < titleClickDistance
}

func (a *App) pressTitleBar(x, y float32, previous titleBarClick) {
	now := time.Now()
	moved := a.windowMoved != nil && a.windowMoved()
	if !moved && !previous.at.IsZero() && now.Sub(previous.at) <= titleDoubleClickInterval && previous.near(x, y) {
		if a.win != nil {
			a.activateButton(actionMaximizeWindow, 0)
		}
		return
	}
	a.titleBarClick = titleBarClick{at: now, x: x, y: y}
	if runtime.GOOS == "darwin" {
		// AppKit needs the original press, which Onix holds during this callback.
		if a.win != nil {
			a.win.StartWindowDrag()
		}
		return
	}
	// Wait for motion before letting the window manager grab the pointer.
	a.titleBarPressed = true
}

var windowButtons = [...]struct {
	icon   string
	action buttonAction
}{
	{"minus", actionMinimizeWindow},
	{"square", actionMaximizeWindow},
	{"close", actionCloseWindow},
}

func windowOptions(goos string) window.Options {
	options := window.DefaultOptions()
	options.Decorations = window.DecorationNone
	switch goos {
	case "darwin":
		// Onix centers the native buttons in the full-height tab strip.
		options.TitleBarHeight = float64(tabsH)
	case "linux":
		options.Border = false
	}
	return options
}

func tabStart() float32 {
	if runtime.GOOS == "darwin" {
		// Leave room for AppKit's window buttons.
		return 90
	}
	return titleBarInset
}

func titleBarRight(width float32) float32 {
	right := width - titleBarInset
	if runtime.GOOS != "darwin" {
		right -= float32(len(windowButtons)) * windowButtonW
	}
	return right
}

func windowButtonRect(right float32, index int) workspace.Rect {
	return workspace.Rect{X: right + float32(index)*windowButtonW, Y: 5, W: windowButtonW, H: tabsH - 10}
}

func (a *App) windowButtonAt(x, y float32) button {
	if runtime.GOOS != "darwin" && y >= 5 && y < tabsH-5 {
		right := titleBarRight(a.width)
		for index, control := range windowButtons {
			if r := windowButtonRect(right, index); r.Contains(x, y) {
				return button{rect: r, action: control.action}
			}
		}
	}
	return button{}
}

func (a *App) drawWindowButtons() {
	if runtime.GOOS == "darwin" {
		return
	}
	right := titleBarRight(a.width)
	for index, control := range windowButtons {
		r := windowButtonRect(right, index)
		a.hoverRects = append(a.hoverRects, r)
		ink := a.theme.muted
		if r.Contains(a.mouseX, a.mouseY) {
			fill := a.theme.border
			ink = a.theme.foreground
			if a.windowPress.rect == r {
				fill = a.theme.selection
			}
			if control.action == actionCloseWindow {
				fill = rgb(0xc42b1c)
				ink = graphics.White
			}
			a.paint.rounded(r, 5, fill, fill, 0)
		}
		a.drawIcon(control.icon, workspace.Rect{X: r.X + (r.W-16)/2, Y: r.Y + (r.H-16)/2, W: 16, H: 16}, ink)
	}
}
