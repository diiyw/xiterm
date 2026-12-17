package app

import (
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/vt"
	"github.com/diiyw/xiterm/internal/terminal"
	"github.com/diiyw/xiterm/internal/workspace"
	"github.com/onix-engine/onix/graphics"
)

var shortcutRows = func() [13][2]string {
	mod := "Ctrl+Shift+"
	if runtime.GOOS == "darwin" {
		mod = "Cmd+"
	}
	return [13][2]string{{mod + "T", "New tab"}, {mod + "W", "Close pane"}, {mod + "D / E", "Split columns / rows"}, {"Ctrl+Tab / Alt+1…9", "Switch tab"}, {"Alt+Left / Right", "Switch pane"}, {mod + "F", "Find in terminal history"}, {mod + "C / V", "Copy selection / paste"}, {"PageUp / PageDown", "Scroll history"}, {"Shift+Home / End", "Oldest history / live screen"}, {"Home / End", "Line start / end"}, {mod + "+ / −", "Adjust font size"}, {mod + ", / P", "Preferences / profiles"}, {"F11 / Esc", "Fullscreen / dismiss"}}
}()

func (a *App) draw() {
	a.updateLinkHover()
	p := &a.paint
	p.canvas.ClearColor(background)
	a.buttons = a.buttons[:0]
	a.hoverRects = a.hoverRects[:0]
	a.drawTitleBar()
	if a.search {
		a.drawSearch()
	}
	if t := a.tab(); t != nil {
		t.Root.Visit(func(pane *workspace.Pane) { a.drawPane(pane, pane == t.Active) })
		a.drawDividers(t.Root)
	}
	if a.overlay != "" {
		a.drawOverlay()
	}
	a.drawNotice()
	a.drawWindowButtons()
	if a.menu {
		a.drawContextMenu()
	}
}

func (a *App) drawTitleBar() {
	p := &a.paint
	p.rect(workspace.Rect{W: a.width, H: tabsH}, a.theme.chrome)
	p.rect(workspace.Rect{Y: tabsH - 1, W: a.width, H: 1}, a.theme.border)
	for i, t := range a.tabs {
		if i != a.active {
			t.Root.Visit(func(pane *workspace.Pane) { pane.Session.SetViewport(0, 0) })
		}
		if t != a.tabDrag.tab || !a.tabDrag.moving {
			a.drawTab(i, a.tabRect(i))
		}
	}
	if a.tabDrag.moving {
		// Draw the grabbed tab last so it slides above its neighbors.
		for i, t := range a.tabs {
			if t == a.tabDrag.tab {
				a.drawTab(i, a.draggedTabRect())
				break
			}
		}
	}
	right := titleBarRight(a.width)
	newTabX := a.tabRect(len(a.tabs)).X + 4
	if newTabX+30 <= right {
		a.barButton("plus", workspace.Rect{X: newTabX, Y: 6, W: 30, H: 30}, actionNewTab, 0)
	}
	if width := a.toolbarWidth(); width > 0 {
		x := right - width
		a.barButton("columns", workspace.Rect{X: x, Y: 6, W: 30, H: 30}, actionSplitColumns, 0)
		a.barButton("rows", workspace.Rect{X: x + 32, Y: 6, W: 30, H: 30}, actionSplitRows, 0)
		p.rect(workspace.Rect{X: x + 69, Y: 13, W: 1, H: 16}, a.theme.border)
		a.barButton("search", workspace.Rect{X: x + 77, Y: 6, W: 30, H: 30}, actionSearch, 0)
		a.barButton("settings", workspace.Rect{X: x + 109, Y: 6, W: 30, H: 30}, actionSettings, 0)
	}
}
func (a *App) drawTab(index int, r workspace.Rect) {
	if r.W <= 0 {
		return
	}
	p := &a.paint
	t := a.tabs[index]
	hot := a.buttonHover(r, actionSwitchTab, index)
	face := workspace.Rect{X: r.X + 2, Y: 5, W: r.W - 4, H: 32}
	if index == a.active {
		if face.W > 0 {
			p.rounded(face, 6, a.theme.surface, a.theme.border, 1)
		}
		if r.W >= 24 {
			p.rounded(workspace.Rect{X: r.X + 9, Y: 15, W: 3, H: 12}, 1.5, a.theme.accent, a.theme.accent, 0)
		}
	} else if hot && face.W > 0 {
		p.rounded(face, 6, a.theme.border, a.theme.border, 0)
	}
	var number [32]byte
	showClose := index == a.active || hot
	width := r.W - 29
	if showClose {
		width -= 22
	}
	if count := t.Root.PaneCount(); count > 1 && width > 68 {
		label := string(strconv.AppendInt(number[:0], int64(count), 10))
		w := p.labelWidth(label) + 14
		x := r.X + 19 + width - w
		p.rounded(workspace.Rect{X: x, Y: 11, W: w, H: 20}, 5, a.theme.chrome, a.theme.border, 0)
		p.label(label, x+7, 12, a.theme.foreground, false)
		width -= w + 5
	}
	if r.W < 76 {
		showClose = hot && r.W >= 40
		if !showClose {
			label := string(strconv.AppendInt(number[:0], int64(index+1), 10))
			if width := p.labelWidth(label); width+4 <= r.W {
				p.label(label, r.X+(r.W-width)/2, 12, a.theme.foreground, false)
			}
		}
	} else {
		p.fittedLabel(width, r.X+19, 12, a.theme.foreground, t.Active.Session.Title)
	}
	if showClose {
		a.barButton("close", workspace.Rect{X: r.X + r.W - 31, Y: 8, W: 25, H: 26}, actionCloseTab, index)
	}
}

func (a *App) drawSearch() {
	y := tabsH
	p := &a.paint
	p.rect(workspace.Rect{Y: y, W: a.width, H: searchH}, chrome)
	p.rect(workspace.Rect{Y: y + searchH - 1, W: a.width, H: 1}, border)
	field := workspace.Rect{X: 8, Y: y + 4, W: a.width - 122, H: 29}
	p.rounded(field, 6, surface, border, 1)
	a.drawIcon("search", workspace.Rect{X: 16, Y: y + 11, W: 15, H: 15}, accent)
	p.label("Find", 36, y+10, muted, true)
	queryX, preeditX, right := a.searchTextLayout()
	preedit := a.textInput.composition.Text
	if right > searchTextX {
		p.canvas.PushClipRect(searchTextX, y, right-searchTextX+2, searchH)
		if a.query == "" && preedit == "" {
			p.label("Search terminal history…", searchTextX+3, y+10, muted, false)
		} else {
			p.label(a.query, queryX, y+10, foreground, false)
		}
		if preedit != "" {
			p.preedit(p.labelCache(), preedit, preeditX, y+10, right, uiSize, 20, foreground, surface)
		} else {
			p.rect(workspace.Rect{X: preeditX, Y: y + 10, W: 1, H: 17}, accent)
		}
		p.canvas.PopClipRect()
	}
	var count string
	var number [64]byte
	if a.searchIndex.Count() > 0 {
		buf := strconv.AppendInt(number[:0], int64(a.matchIndex+1), 10)
		buf = append(buf, " / "...)
		count = string(strconv.AppendInt(buf, int64(a.searchIndex.Count()), 10))
	} else if a.query != "" {
		count = "No matches"
	}
	p.label(count, field.X+field.W-10-p.labelWidth(count), y+10, muted, false)
	a.addIconButton("up", workspace.Rect{X: a.width - 108, Y: y + 4, W: 30, H: 29}, actionNextMatch, -1)
	a.addIconButton("down", workspace.Rect{X: a.width - 75, Y: y + 4, W: 30, H: 29}, actionNextMatch, 1)
	p.rect(workspace.Rect{X: a.width - 41, Y: y + 11, W: 1, H: 16}, border)
	a.addIconButton("close", workspace.Rect{X: a.width - 36, Y: y + 4, W: 29, H: 29}, actionSearch, 0)
}

func selected(p *workspace.Pane, row, col int) bool {
	if !p.Selected {
		return false
	}
	start, end := p.SelectionStart, p.SelectionEnd
	if start.Row > end.Row || start.Row == end.Row && start.Col > end.Col {
		start, end = end, start
	}
	return (row > start.Row || row == start.Row && col >= start.Col) && (row < end.Row || row == end.Row && col <= end.Col)
}

// Wide characters have unstyled continuation cells. Return the glyph and
// its starting column so background and cursor fills cover the same cells.
func owningCell(s *terminal.Session, col, row int) (*uv.Cell, int) {
	c := s.Cell(col, row)
	if c != nil && c.Width == 0 {
		for left := col - 1; left >= 0; left-- {
			previous := s.Cell(left, row)
			if previous == nil {
				break
			}
			if previous.Width > 0 {
				if previous.Width > col-left {
					return previous, left
				}
				break
			}
		}
	}
	return c, col
}

func cellBackground(s *terminal.Session, col, row int, defaultBG, defaultFG graphics.ColorRGBA) graphics.ColorRGBA {
	c, _ := owningCell(s, col, row)
	if c == nil {
		return defaultBG
	}
	if c.Style.Attrs&uv.AttrReverse != 0 {
		return fromColor(s.ResolveColor(c.Style.Fg), defaultFG)
	}
	return fromColor(s.ResolveColor(c.Style.Bg), defaultBG)
}

func (a *App) drawPane(pane *workspace.Pane, active bool) {
	p := &a.paint
	r := pane.Bounds
	s := pane.Session
	p.canvas.PushClipRect(r.X, r.Y, r.W, r.H)
	defer p.canvas.PopClipRect()
	defer func() {
		if status := s.TransferStatus(); status != "" {
			p.rect(workspace.Rect{X: r.X, Y: r.Y + r.H - 30, W: r.W, H: 30}, surface)
			p.fittedLabel(r.W-24, r.X+12, r.Y+r.H-24, accent, status)
		}
	}()
	headerH := a.paneHeaderHeight(pane)
	var number [64]byte
	if headerH > 0 {
		ink := muted
		p.rect(workspace.Rect{X: r.X, Y: r.Y, W: r.W, H: headerH}, chrome)
		p.rect(workspace.Rect{X: r.X, Y: r.Y + headerH - 1, W: r.W, H: 1}, border)
		if active {
			p.rect(workspace.Rect{X: r.X, Y: r.Y, W: 3, H: headerH - 1}, accent)
			ink = accent
		}
		width := r.W - 24
		if r.W > 230 {
			buf := strconv.AppendInt(number[:0], int64(s.Term.Width()), 10)
			buf = append(buf, " × "...)
			dimensions := string(strconv.AppendInt(buf, int64(s.Term.Height()), 10))
			w := p.labelWidth(dimensions)
			p.label(dimensions, r.X+r.W-12-w, r.Y+3, muted, false)
			width -= w + 14
		}
		p.fittedLabel(width, r.X+12, r.Y+3, ink, s.Profile.Name, "  /  ", filepath.Base(s.Profile.Shell))
	}
	start := s.HistoryLen() - pane.Scroll
	cols, rows := s.Term.Width(), s.Term.Height()
	s.SetViewport(start, rows)
	var visibleMatches []terminal.Match
	if a.search && active {
		a.matches = a.searchIndex.VisibleInto(s, a.matches, start, rows)
		visibleMatches = a.matches
	}
	x0, y0 := r.X+12, r.Y+headerH+8
	defaultBG := fromColor(s.Term.BackgroundColor(), background)
	defaultFG := fromColor(s.Term.ForegroundColor(), foreground)
	// Adjacent cells usually share a background. Submit one rectangle per run
	// rather than thousands of identical cell rectangles on every cursor blink.
	for y := 0; y < rows; y++ {
		rowEnd := 0
		for rowEnd < len(visibleMatches) && visibleMatches[rowEnd].Row == start+y {
			rowEnd++
		}
		rowMatches := visibleMatches[:rowEnd]
		visibleMatches = visibleMatches[rowEnd:]
		matchIndex := 0
		runStart := 0
		runColor := defaultBG
		flush := func(end int) {
			p.rect(workspace.Rect{X: x0 + float32(runStart)*p.cellW, Y: y0 + float32(y)*p.lineH, W: float32(end-runStart) * p.cellW, H: p.lineH}, runColor)
		}
		for x := 0; x < cols; x++ {
			bg := cellBackground(s, x, start+y, defaultBG, defaultFG)
			if selected(pane, start+y, x) {
				bg = selection
			}
			for matchIndex < len(rowMatches) && x >= rowMatches[matchIndex].Col+rowMatches[matchIndex].Width {
				matchIndex++
			}
			if matchIndex < len(rowMatches) && x >= rowMatches[matchIndex].Col {
				bg = searchHighlight
			}
			if x > 0 && bg != runColor {
				flush(x)
				runStart = x
			}
			runColor = bg
		}
		flush(cols)
	}
	for y := 0; y < rows; y++ {
		for x := 0; x < cols; x++ {
			c := s.Cell(x, start+y)
			if c == nil {
				continue
			}
			fg := fromColor(s.ResolveColor(c.Style.Fg), defaultFG)
			bg := fromColor(s.ResolveColor(c.Style.Bg), background)
			p.cell(c, x0+float32(x)*p.cellW, y0+float32(y)*p.lineH, fg, bg)
		}
	}
	if hit := a.hoverLink; hit.pane == pane && hit.link.URL != "" {
		for row := max(start, hit.link.Row); row <= min(start+rows-1, hit.link.EndRow); row++ {
			left, right := s.WebLinkColumns(hit.link, row)
			if right >= left {
				p.rect(workspace.Rect{X: x0 + float32(left)*p.cellW, Y: y0 + float32(row-start+1)*p.lineH - 2, W: float32(right-left+1) * p.cellW, H: 1}, accent)
			}
		}
	}
	if active && !a.search && pane.Scroll == 0 && a.textInput.composition.Text != "" {
		value := a.textInput.composition.Text
		caret := a.textInput.config.Caret
		right := min(x0+float32(cols)*p.cellW, r.X+r.W-12)
		x := min(caret.X, max(x0, right-textWidth(p.regular, value)))
		p.preedit(p.regular, value, x, caret.Y, right, p.size, p.lineH, defaultFG, defaultBG)
	} else if active && a.cursorVisible() && !a.blink {
		p.drawCursor(s, start, x0, y0, defaultBG)
	}
	if pane.Scroll > 0 {
		buf := strconv.AppendInt(number[:0], int64(pane.Scroll), 10)
		label := string(append(buf, " lines · type to return"...))
		w := p.labelWidth(label) + 20
		p.rounded(workspace.Rect{X: r.X + r.W - w - 10, Y: r.Y + r.H - 30, W: w, H: 25}, 6, surface, border, 1)
		p.label(label, r.X+r.W-w, r.Y+r.H-25, accent, false)
	}
}

func (p *painter) drawCursor(s *terminal.Session, start int, x0, y0 float32, defaultBG graphics.ColorRGBA) {
	pos := s.Term.CursorPosition()
	style, _ := s.Term.CursorStyle()
	x, y := x0+float32(pos.X)*p.cellW, y0+float32(pos.Y)*p.lineH
	if style == vt.CursorBar {
		p.rect(workspace.Rect{X: x, Y: y + 2, W: 2, H: p.lineH - 4}, accent)
		return
	}
	cell, col := owningCell(s, pos.X, start+pos.Y)
	width := 1
	if cell != nil {
		width = max(1, cell.Width)
	}
	r := workspace.Rect{X: x0 + float32(col)*p.cellW, Y: y, W: float32(width) * p.cellW, H: p.lineH}
	if style == vt.CursorUnderline {
		r.Y += r.H - 2
		r.H = 2
		p.rect(r, accent)
		return
	}
	p.rect(r, accent)
	// Keep the character under a block cursor legible, including reverse video.
	p.cell(cell, r.X, y, defaultBG, defaultBG)
}

func (a *App) drawNotice() {
	if !time.Now().Before(a.noticeUntil) {
		return
	}
	p := &a.paint
	w := min(a.width-24, p.labelWidth(a.notice)+24)
	y := a.height - 44
	if a.overlay != "" {
		_, body, _ := a.dialogLayout()
		if y < body.Y+body.H+dialogFooterH {
			y = body.Y + body.H - 38
		}
	}
	r := workspace.Rect{X: (a.width - w) / 2, Y: y, W: w, H: 32}
	p.rounded(r, 8, noticeBG, noticeEdge, 1)
	p.fittedLabel(w-24, r.X+12, r.Y+7, noticeText, a.notice)
}

func fontName(path string) string {
	if path == "" {
		return "JetBrains Mono Nerd Font"
	}
	return filepath.Base(path)
}

func (a *App) drawDividers(n *workspace.Node) {
	if n == nil || n.Pane != nil {
		return
	}
	r := n.Bounds
	if n.Axis == workspace.Columns {
		r.X = n.First.Bounds.X + n.First.Bounds.W
		r.W = 1
	} else {
		r.Y = n.First.Bounds.Y + n.First.Bounds.H
		r.H = 1
	}
	color := border
	if n == a.dragSplit {
		color = accent
	}
	a.paint.rect(r, color)
	a.drawDividers(n.First)
	a.drawDividers(n.Second)
}
