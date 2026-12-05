package app

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/diiyw/xiterm/internal/terminal"
	"github.com/diiyw/xiterm/internal/workspace"
	"github.com/onix-engine/onix/input"
)

func directoryFromURL(value string) string {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "file" {
		return ""
	}
	host, _ := os.Hostname()
	if u.Host != "" && u.Host != "localhost" && u.Host != host {
		return ""
	}
	path := u.Path
	if runtime.GOOS == "windows" && len(path) > 2 && path[0] == '/' && path[2] == ':' {
		path = path[1:]
	}
	return localDirectory(filepath.FromSlash(path))
}
func (a *App) ctrl() bool  { return a.keys[input.KeyLeftControl] || a.keys[input.KeyRightControl] }
func (a *App) shift() bool { return a.keys[input.KeyLeftShift] || a.keys[input.KeyRightShift] }
func (a *App) alt() bool   { return a.keys[input.KeyLeftAlt] || a.keys[input.KeyRightAlt] }
func (a *App) super() bool { return a.keys[input.KeyLeftSuper] || a.keys[input.KeyRightSuper] }

// Reconcile both sides from a native event snapshot; key-up can be lost when
// the window loses focus or macOS consumes a Command shortcut.
func (a *App) syncModifiers(mods uv.KeyMod) {
	for _, pair := range []struct {
		left, right input.KeyCode
		mod         uv.KeyMod
	}{
		{input.KeyLeftShift, input.KeyRightShift, uv.ModShift},
		{input.KeyLeftControl, input.KeyRightControl, uv.ModCtrl},
		{input.KeyLeftAlt, input.KeyRightAlt, uv.ModAlt},
		{input.KeyLeftSuper, input.KeyRightSuper, uv.ModSuper},
	} {
		delete(a.keys, pair.right)
		a.keys[pair.left] = mods&pair.mod != 0
	}
}
func (a *App) shortcut() bool {
	if runtime.GOOS == "darwin" {
		return a.super()
	}
	return a.ctrl() && a.shift()
}
func (a *App) mods() uv.KeyMod {
	var m uv.KeyMod
	if a.ctrl() {
		m |= uv.ModCtrl
	}
	if a.shift() {
		m |= uv.ModShift
	}
	if a.alt() {
		m |= uv.ModAlt
	}
	return m
}

func (a *App) bindInput() {
	a.win.OnTextComposition(a.textComposition)
	a.win.OnKeydown(func(key input.KeyCode) {
		a.scheduleMemoryTrim(time.Now())
		if a.keyModifiers != nil && key != input.KeyCapsLock && (key < input.KeyLeftShift || key > input.KeyRightSuper) {
			if mods, ok := a.keyModifiers(key); ok {
				a.syncModifiers(mods)
			}
		}
		a.keys[key] = true
		a.keydown(key)
		a.dirty = true
		a.blink = false
	})
	a.win.OnKeyup(func(key input.KeyCode) {
		delete(a.keys, key)
		if a.updateLinkHover() {
			a.dirty = true
		}
	})
	a.win.OnTextInput(func(value string) {
		a.scheduleMemoryTrim(time.Now())
		a.textComposition(input.TextComposition{})
		if a.ctrl() || a.super() || a.overlay != "" {
			return
		}
		a.menu = false
		if a.search {
			a.query += value
			a.matchIndex = -1
			a.updateSearch(true)
		} else if p := a.pane(); p != nil {
			if a.alt() {
				value = "\x1b" + value
			}
			p.Session.SendText(value)
			p.Scroll = 0
			p.Selected = false
		}
		a.dirty = true
		a.blink = false
	})
	a.win.OnTextCommand(func(command input.TextCommand) {
		a.scheduleMemoryTrim(time.Now())
		if a.menu {
			if command == input.TextCommandEnter {
				a.activateMenu(a.menuIndex)
			}
			return
		}
		if a.overlay != "" || a.textInput.composition.Active {
			return
		}
		if a.search {
			if command == input.TextCommandBackspace && len(a.query) > 0 {
				_, size := utf8.DecodeLastRuneInString(a.query)
				a.query = a.query[:len(a.query)-size]
				a.matchIndex = -1
				a.updateSearch(true)
			}
			if command == input.TextCommandEnter {
				delta := 1
				if a.shift() {
					delta = -1
				}
				a.nextMatch(delta)
			}
		} else if p := a.pane(); p != nil {
			var code rune
			switch command {
			case input.TextCommandEnter:
				code = uv.KeyEnter
			case input.TextCommandBackspace:
				code = uv.KeyBackspace
			default:
				return
			}
			if code == uv.KeyBackspace && a.ctrl() {
				p.Session.SendText("\x17")
			} else if code == uv.KeyBackspace && a.alt() {
				p.Session.SendText("\x1b\x7f")
			} else {
				p.Session.SendKey(uv.KeyPressEvent{Code: code})
			}
			p.Scroll = 0
			p.Selected = false
		}
		a.dirty = true
	})
	a.win.OnMouseDown(func(x, y float64, b input.MouseButton) {
		a.scheduleMemoryTrim(time.Now())
		a.mouseDown(float32(x), float32(y), b)
	})
	a.win.OnMouseMove(func(x, y float64) {
		a.nativeMouseMove = (runtime.GOOS == "linux" || runtime.GOOS == "darwin") && a.win.FrameRequested()
		a.mouseMove(float32(x), float32(y))
	})
	a.win.OnMouseUp(func(x, y float64, b input.MouseButton) { a.mouseUp(float32(x), float32(y), b) })
	a.win.OnMouseWheel(func(_, dy float64) {
		a.scheduleMemoryTrim(time.Now())
		if a.overlay != "" {
			a.scrollOverlay(-float32(dy) * 36)
			return
		}
		if a.search || a.menu || a.tabDrag.tab != nil {
			return
		}
		if p := a.pane(); p != nil {
			if p.Session.MouseTracking && !a.shift() {
				button := uv.MouseWheelUp
				if dy < 0 {
					button = uv.MouseWheelDown
				}
				for range max(1, int(abs(float32(dy))*3)) {
					p.Session.SendMouse(uv.MouseWheelEvent(a.mouseEvent(p, a.mouseX, a.mouseY, button)))
				}
			} else if p.Session.Term.IsAltScreen() {
				code := uv.KeyUp
				if dy < 0 {
					code = uv.KeyDown
				}
				for range max(1, int(abs(float32(dy))*3)) {
					p.Session.SendKey(uv.KeyPressEvent{Code: code})
				}
			} else {
				p.Scroll = max(0, min(p.Session.HistoryLen(), p.Scroll+int(dy*3)))
			}
			a.dirty = true
		}
	})
	a.win.OnFilesDropped(func(_, _ float64, files []string) {
		if a.search || a.overlay != "" {
			return
		}
		if p := a.pane(); p != nil {
			var paths []string
			for _, path := range files {
				paths = append(paths, quotePastedPath(path))
			}
			p.Session.Paste(strings.Join(paths, " ") + " ")
		}
	})
}

func (a *App) keydown(key input.KeyCode) {
	if a.textInput.composition.Active && !a.ctrl() && !a.alt() && !a.super() {
		switch key {
		case input.KeyEscape, input.KeyLeft, input.KeyRight, input.KeyUp, input.KeyDown,
			input.KeyHome, input.KeyEnd, input.KeyPageUp, input.KeyPageDown, input.KeyTab, input.KeyDelete:
			// Some backends also forward keys that the IME uses to edit preedit or select candidates.
			return
		}
	}
	if key == input.KeyEscape {
		dismissing := a.search || a.overlay != "" || a.menu || a.tabDrag.tab != nil
		a.endTabDrag()
		a.menu = false
		a.search = false
		a.resetSearch()
		a.overlay = ""
		a.dragPane = nil
		a.dragSplit = nil
		a.mousePane = nil
		a.linkClick = linkClick{}
		a.windowPress = button{}
		a.titleBarClick = titleBarClick{}
		a.titleBarPressed = false
		if p := a.pane(); p != nil {
			p.Selected = false
			if !dismissing {
				p.Session.SendKey(uv.KeyPressEvent{Code: uv.KeyEscape})
			}
		}
		return
	}
	if a.menu {
		switch key {
		case input.KeyUp:
			if a.menuIndex < 0 {
				a.menuIndex = len(menuItems) - 1
			} else {
				a.menuIndex = (a.menuIndex - 1 + len(menuItems)) % len(menuItems)
			}
		case input.KeyDown:
			a.menuIndex = (a.menuIndex + 1) % len(menuItems)
		case input.KeyEnter:
			a.activateMenu(a.menuIndex)
		}
		return
	}
	if key == input.KeyF11 {
		a.win.ToggleFullscreen()
		return
	}
	if a.shortcut() {
		switch key {
		case input.KeyT:
			a.runAction(func() error { return a.newTab(a.currentProfile()) })
			return
		case input.KeyW:
			if a.shift() && runtime.GOOS == "darwin" {
				a.closeTab(a.active)
			} else {
				a.closePane()
			}
			return
		case input.KeyD:
			axis := workspace.Columns
			if runtime.GOOS == "darwin" && a.shift() {
				axis = workspace.Rows
			}
			a.split(axis)
			return
		case input.KeyE:
			a.split(workspace.Rows)
			return
		case input.KeyF:
			a.toggleSearch()
			return
		case input.KeyC:
			a.copySelection()
			return
		case input.KeyV:
			a.paste()
			return
		case input.KeyP:
			a.openOverlay("profiles")
			return
		case input.KeyComma:
			a.openOverlay("settings")
			return
		case input.KeyEqual:
			a.setFontSize(a.cfg.FontSize + 1)
			return
		case input.KeyMinus:
			a.setFontSize(a.cfg.FontSize - 1)
			return
		case input.KeyNum0:
			a.setFontSize(15)
			return
		case input.KeyS:
			a.saveConfig()
			return
		case input.KeyK:
			if p := a.pane(); p != nil {
				p.Session.ClearHistory()
				p.Scroll = 0
				p.Selected = false
				p.Session.SendText("\x0c")
			}
			return
		}
	}
	if a.ctrl() && key == input.KeyTab {
		delta := 1
		if a.shift() {
			delta = -1
		}
		a.switchTab((a.active + delta + len(a.tabs)) % len(a.tabs))
		return
	}
	if a.alt() && key >= input.KeyNum1 && key <= input.KeyNum9 {
		a.switchTab(int(key - input.KeyNum1))
		return
	}
	if a.alt() && (key == input.KeyLeft || key == input.KeyRight) {
		delta := 1
		if key == input.KeyLeft {
			delta = -1
		}
		a.tab().FocusNext(delta)
		a.resetSearch()
		return
	}
	if key == input.KeyF1 {
		if a.overlay == "help" {
			a.overlay = ""
		} else {
			a.openOverlay("help")
		}
		return
	}
	if a.search && a.overlay == "" {
		if key == input.KeyUp {
			a.nextMatch(-1)
		} else if key == input.KeyDown {
			a.nextMatch(1)
		}
		return
	}
	if a.overlay != "" {
		_, body, _ := a.dialogLayout()
		switch key {
		case input.KeyUp:
			a.scrollOverlay(-30)
		case input.KeyDown:
			a.scrollOverlay(30)
		case input.KeyPageUp:
			a.scrollOverlay(-body.H)
		case input.KeyPageDown:
			a.scrollOverlay(body.H)
		}
		return
	}
	p := a.pane()
	if p == nil {
		return
	}
	if a.scrollHistory(p, key) {
		return
	}
	if key == input.KeyEnter || key == input.KeyBackspace {
		return
	} // text commands include IME commits
	if a.ctrl() && key >= input.KeyA && key <= input.KeyZ {
		p.Session.SendKey(uv.KeyPressEvent{Code: rune('a' + key - input.KeyA), Mod: uv.ModCtrl})
		p.Scroll = 0
		return
	}
	if a.ctrl() && key == input.KeySpace {
		p.Session.SendText("\x00")
		return
	}
	code, ok := specialKey(key)
	if ok {
		mods := a.mods()
		if sequence := modifiedSequence(key, mods); sequence != "" {
			p.Session.SendText(sequence)
		} else if key == input.KeyTab && a.shift() {
			p.Session.SendText("\x1b[Z")
		} else {
			p.Session.SendKey(uv.KeyPressEvent{Code: code, Mod: mods})
		}
		p.Scroll = 0
		p.Selected = false
	}
}

func (a *App) scrollHistory(p *workspace.Pane, key input.KeyCode) bool {
	if p.Session.Term.IsAltScreen() || a.ctrl() || a.alt() || a.super() {
		return false
	}
	switch key {
	case input.KeyPageUp:
		p.Scroll += max(1, p.Session.Term.Height()-1)
	case input.KeyPageDown:
		p.Scroll -= max(1, p.Session.Term.Height()-1)
	case input.KeyHome:
		if !a.shift() {
			return false
		}
		p.Scroll = p.Session.HistoryLen()
	case input.KeyEnd:
		if !a.shift() {
			return false
		}
		p.Scroll = 0
	default:
		return false
	}
	p.Scroll = max(0, min(p.Session.HistoryLen(), p.Scroll))
	p.Selected = false
	return true
}

func specialKey(key input.KeyCode) (rune, bool) {
	switch key {
	case input.KeyTab:
		return uv.KeyTab, true
	case input.KeyEscape:
		return uv.KeyEscape, true
	case input.KeyLeft:
		return uv.KeyLeft, true
	case input.KeyRight:
		return uv.KeyRight, true
	case input.KeyUp:
		return uv.KeyUp, true
	case input.KeyDown:
		return uv.KeyDown, true
	case input.KeyHome:
		return uv.KeyHome, true
	case input.KeyEnd:
		return uv.KeyEnd, true
	case input.KeyInsert:
		return uv.KeyInsert, true
	case input.KeyDelete:
		return uv.KeyDelete, true
	case input.KeyPageUp:
		return uv.KeyPgUp, true
	case input.KeyPageDown:
		return uv.KeyPgDown, true
	}
	if key >= input.KeyF2 && key <= input.KeyF10 {
		return uv.KeyF2 + rune(key-input.KeyF2), true
	}
	if key == input.KeyF12 {
		return uv.KeyF12, true
	}
	return 0, false
}
func (a *App) copySelection() {
	p := a.pane()
	if p == nil || !p.Selected {
		a.notify("Drag to select terminal text first")
		return
	}
	a.setClipboardText(p.Session.Selection(p.SelectionStart, p.SelectionEnd), "Selection copied")
}

func (a *App) setClipboardText(value, successMessage string) {
	a.win.SetClipboardText(value, func(ok bool) {
		if !ok {
			a.notify("Could not copy to clipboard")
		} else if successMessage != "" {
			a.notify(successMessage)
		}
	})
}

func (a *App) position(p *workspace.Pane, x, y float32) terminal.Position {
	col := max(0, min(p.Session.Term.Width()-1, int((x-p.Bounds.X-12)/a.paint.cellW)))
	row := max(0, min(p.Session.Term.Height()-1, int((y-p.Bounds.Y-a.paneHeaderHeight(p)-8)/a.paint.lineH)))
	return terminal.Position{Row: p.Session.HistoryLen() - p.Scroll + row, Col: col}
}
func (a *App) mouseDown(x, y float32, b input.MouseButton) {
	previousTitleClick := a.titleBarClick
	if a.titleBarPressed {
		previousTitleClick = titleBarClick{}
	}
	a.titleBarClick = titleBarClick{}
	a.titleBarPressed = false
	a.mouseX, a.mouseY = x, y
	a.linkClick = linkClick{}
	a.windowPress = button{}
	a.dirty = true
	a.endTabDrag()
	if b == input.MouseRight {
		if a.overlay != "" {
			return
		}
		if t := a.tab(); t != nil {
			if p := t.Root.PaneAt(x, y); p != nil && t.Active != p {
				t.Active = p
				a.resetSearch()
			}
		}
		a.dragPane, a.dragSplit, a.mousePane = nil, nil, nil
		a.menu, a.menuX, a.menuY, a.menuIndex = true, x, y, -1
		return
	}
	if a.menu {
		if b == input.MouseLeft {
			a.activateMenu(a.menuItemAt(x, y))
		}
		return
	}
	if b == input.MouseMiddle {
		a.paste()
		return
	}
	if b != input.MouseLeft {
		return
	}
	if control := a.windowButtonAt(x, y); control.rect.W > 0 {
		a.windowPress = control
		return
	}
	for i := len(a.buttons) - 1; i >= 0; i-- {
		if a.buttons[i].rect.Contains(x, y) {
			button := a.buttons[i]
			a.activateButton(button.action, button.value)
			if button.action == actionSwitchTab {
				a.beginTabDrag(button.value, x)
			}
			return
		}
	}
	if a.overlay != "" {
		frame, _, _ := a.dialogLayout()
		if !frame.Contains(x, y) {
			a.overlay = ""
		}
		return
	}
	if y >= 0 && y < tabsH {
		if x >= 0 && x < a.width {
			a.pressTitleBar(x, y, previousTitleClick)
		}
		return
	}
	if t := a.tab(); t != nil {
		if divider := t.Root.DividerAt(x, y); divider != nil {
			a.dragSplit = divider
			return
		}
		if p := t.Root.PaneAt(x, y); p != nil {
			t.Active = p
			a.resetSearch()
			p.Selected = false
			hit := a.linkAt(x, y)
			if hit.link.URL != "" {
				a.linkClick = linkClick{hit: hit, x: x, y: y}
			}
			if p.Session.MouseTracking && !a.shift() && !(a.browserModifier() && hit.link.URL != "") && y >= p.Bounds.Y+a.paneHeaderHeight(p) {
				a.mousePane = p
				p.Session.SendMouse(uv.MouseClickEvent(a.mouseEvent(p, x, y, uv.MouseLeft)))
				return
			}
			p.SelectionStart = a.position(p, x, y)
			p.SelectionEnd = p.SelectionStart
			a.dragPane = p
			return
		}
	}
}
func abs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func (a *App) mouseEvent(p *workspace.Pane, x, y float32, button uv.MouseButton) uv.Mouse {
	pos := a.position(p, x, y)
	return uv.Mouse{X: pos.Col, Y: pos.Row - p.Session.HistoryLen() + p.Scroll, Button: button, Mod: a.mods()}
}

// Modified navigation uses xterm's CSI modifier parameter. Unmodified keys
// still pass through the VT emulator to honor application cursor/keypad modes.
var modifiedSequences = func() [8][10]string {
	var sequences [8][10]string
	for i := range sequences {
		for j, final := range "ABCDHF" {
			sequences[i][j] = fmt.Sprintf("\x1b[1;%d%c", i+1, final)
		}
		for j, code := range [...]int{2, 3, 5, 6} {
			sequences[i][6+j] = fmt.Sprintf("\x1b[%d;%d~", code, i+1)
		}
	}
	return sequences
}()

func modifiedSequence(key input.KeyCode, mods uv.KeyMod) string {
	if mods == 0 {
		return ""
	}
	parameter := 1
	if mods&uv.ModShift != 0 {
		parameter++
	}
	if mods&uv.ModAlt != 0 {
		parameter += 2
	}
	if mods&uv.ModCtrl != 0 {
		parameter += 4
	}
	index := 0
	switch key {
	case input.KeyUp:
		index = 0
	case input.KeyDown:
		index = 1
	case input.KeyRight:
		index = 2
	case input.KeyLeft:
		index = 3
	case input.KeyHome:
		index = 4
	case input.KeyEnd:
		index = 5
	case input.KeyInsert:
		index = 6
	case input.KeyDelete:
		index = 7
	case input.KeyPageUp:
		index = 8
	case input.KeyPageDown:
		index = 9
	default:
		return ""
	}
	return modifiedSequences[parameter-1][index]
}

func (a *App) setPointerPosition(x, y float32) {
	for _, r := range a.hoverRects {
		if r.Contains(a.mouseX, a.mouseY) != r.Contains(x, y) {
			a.dirty = true
			break
		}
	}
	a.mouseX, a.mouseY = x, y
}

func (a *App) mouseMove(x, y float32) {
	a.setPointerPosition(x, y)
	if a.updateLinkHover() {
		a.dirty = true
	}
	if !a.titleBarClick.at.IsZero() && !a.titleBarClick.near(x, y) {
		a.titleBarClick = titleBarClick{}
		if a.titleBarPressed {
			a.titleBarPressed = false
			if a.win != nil {
				a.win.StartWindowDrag()
			}
			return
		}
	}
	if abs(x-a.linkClick.x) > 4 || abs(y-a.linkClick.y) > 4 {
		a.linkClick = linkClick{}
	}
	if a.tabDrag.tab != nil {
		a.moveTabDrag(x)
		return
	}
	if a.menu {
		if index := a.menuItemAt(x, y); index != a.menuIndex {
			a.menuIndex = index
			a.dirty = true
		}
		return
	}
	if a.dragSplit != nil {
		ratio := a.dragSplit.Ratio
		a.dragSplit.DragDivider(x, y)
		if a.dragSplit.Ratio != ratio {
			a.dirty = true
		}
		return
	}
	if a.mousePane != nil {
		event := a.mouseEvent(a.mousePane, x, y, uv.MouseLeft)
		a.mousePane.Session.SendMouse(uv.MouseMotionEvent(event))
		return
	}
	if pane := a.pane(); pane != nil && a.dragPane == nil && a.overlay == "" && !a.search && pane.Session.MouseTracking && !a.shift() && pane.Bounds.Contains(x, y) {
		pane.Session.SendMouse(uv.MouseMotionEvent(a.mouseEvent(pane, x, y, uv.MouseNone)))
		return
	}
	if a.dragPane != nil {
		if end := a.position(a.dragPane, x, y); end != a.dragPane.SelectionEnd {
			a.dragPane.SelectionEnd = end
			a.dragPane.Selected = a.dragPane.SelectionStart != end
			a.dirty = true
		}
	}
}

func (a *App) mouseUp(x, y float32, b input.MouseButton) {
	a.setPointerPosition(x, y)
	a.scheduleMemoryTrim(time.Now())
	if a.mousePane != nil {
		a.mousePane.Session.SendMouse(uv.MouseReleaseEvent(a.mouseEvent(a.mousePane, x, y, uv.MouseLeft)))
		a.mousePane = nil
	}
	if b == input.MouseLeft {
		a.titleBarPressed = false
		if !a.titleBarClick.near(x, y) {
			a.titleBarClick = titleBarClick{}
		}
		if press := a.windowPress; press.rect.W > 0 {
			a.windowPress = button{}
			a.dirty = true
			if a.windowButtonAt(x, y).action == press.action {
				a.activateButton(press.action, 0)
			}
			return
		}
		click := a.linkClick
		a.linkClick = linkClick{}
		if click.hit.link.URL != "" && a.dragPane == click.hit.pane && !a.dragPane.Selected && abs(x-click.x) <= 4 && abs(y-click.y) <= 4 && a.linkAt(x, y) == click.hit {
			a.openWebLink(click.hit.link.URL)
		}
		if a.tabDrag.tab != nil {
			a.moveTabDrag(x)
			a.endTabDrag()
		}
		a.dragPane = nil
		a.dragSplit = nil
		if a.updateLinkHover() {
			a.dirty = true
		}
	}
}
