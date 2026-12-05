package app

import (
	"path/filepath"
	"strconv"

	"github.com/diiyw/xiterm/internal/config"
	"github.com/diiyw/xiterm/internal/workspace"
)

const dialogHeaderH float32 = 62
const dialogFooterH float32 = 58

func (a *App) openOverlay(name string) {
	a.overlay, a.overlayScroll = name, 0
	a.dirty = true
}

func (a *App) dialogLayout() (frame, body workspace.Rect, contentH float32) {
	width, footer := float32(536), dialogFooterH
	switch a.overlay {
	case "profiles":
		contentH = float32(len(a.cfg.Profiles))*48 + 16
	case "settings":
		contentH = 275
	default:
		width, footer = 560, 12
		contentH = float32(len(shortcutRows))*30 + 16
	}
	w := min(width, a.width-20)
	h := min(contentH+dialogHeaderH+footer, a.height-20)
	frame = workspace.Rect{X: (a.width - w) / 2, Y: (a.height - h) / 2, W: w, H: h}
	body = workspace.Rect{X: frame.X + 1, Y: frame.Y + dialogHeaderH, W: w - 2, H: max(0, h-dialogHeaderH-footer)}
	return
}

func (a *App) scrollOverlay(delta float32) {
	_, body, contentH := a.dialogLayout()
	a.overlayScroll = max(0, min(a.overlayScroll+delta, contentH-body.H))
	a.dirty = true
}

func (a *App) drawOverlay() {
	a.buttons = a.buttons[:0]
	a.hoverRects = a.hoverRects[:0]
	p := &a.paint
	r, body, contentH := a.dialogLayout()
	p.rect(workspace.Rect{W: a.width, H: a.height}, withAlpha(noticeBG, .38))
	p.panel(r)

	title, icon := "Keyboard shortcuts", "help"
	switch a.overlay {
	case "profiles":
		title, icon = "Session profiles", "profiles"
	case "settings":
		title, icon = "Preferences", "settings"
	}
	p.rounded(workspace.Rect{X: r.X + 20, Y: r.Y + 15, W: 32, H: 32}, 8, chrome, border, 1)
	a.drawIcon(icon, workspace.Rect{X: r.X + 27, Y: r.Y + 22, W: 18, H: 18}, accent)
	p.drawText(p.heading, title, r.X+64, r.Y+39, foreground, true)
	a.addIconButton("close", workspace.Rect{X: r.X + r.W - 49, Y: r.Y + 15, W: 32, H: 32}, actionCloseOverlay, 0)
	p.rect(workspace.Rect{X: body.X, Y: body.Y - 1, W: body.W, H: 1}, border)

	a.overlayScroll = max(0, min(a.overlayScroll, contentH-body.H))
	p.canvas.PushClipRect(body.X, body.Y, body.W, body.H)
	x, y, w := r.X+20, body.Y-a.overlayScroll, r.W-40
	buttons, hovers := len(a.buttons), len(a.hoverRects)
	switch a.overlay {
	case "settings":
		a.drawSettings(x, y, w)
	case "profiles":
		for i, profile := range a.cfg.Profiles {
			row := workspace.Rect{X: x, Y: y + 8 + float32(i)*48, W: w, H: 44}
			if row.Y+row.H <= body.Y || row.Y >= body.Y+body.H {
				continue
			}
			fill := surface
			if a.buttonHover(row, actionOpenProfile, i) {
				fill = chrome
			}
			p.rounded(row, 6, fill, border, 1)
			a.drawIcon("profiles", workspace.Rect{X: x + 12, Y: row.Y + 14, W: 16, H: 16}, accent)
			p.fittedLabel(w*.62-52, x+40, row.Y+12, foreground, profile.Name)
			p.fittedLabel(w*.38-16, x+w*.62, row.Y+12, muted, filepath.Base(profile.Shell))
		}
	default:
		for i, row := range shortcutRows {
			top := y + 8 + float32(i)*30
			if top+30 <= body.Y || top >= body.Y+body.H {
				continue
			}
			if i > 0 {
				p.rect(workspace.Rect{X: x, Y: top, W: w, H: 1}, chrome)
			}
			keyW := min(p.labelWidth(row[0])+14, w*.48)
			p.rounded(workspace.Rect{X: x + w - keyW, Y: top + 4, W: keyW, H: 22}, 4, chrome, border, 1)
			p.fittedLabel(keyW-14, x+w-keyW+7, top+6, muted, row[0])
			p.fittedLabel(w-keyW-12, x, top+6, foreground, row[1])
		}
	}
	p.canvas.PopClipRect()
	// Only the visible portion of a scrolled control receives pointer events.
	for i := buttons; i < len(a.buttons); i++ {
		a.buttons[i].rect = clipRow(a.buttons[i].rect, body)
	}
	for i := hovers; i < len(a.hoverRects); i++ {
		a.hoverRects[i] = clipRow(a.hoverRects[i], body)
	}
	if contentH > body.H {
		p.rounded(workspace.Rect{X: body.X + body.W - 5, Y: body.Y + a.overlayScroll*body.H/contentH, W: 3, H: body.H * body.H / contentH}, 1.5, border, border, 0)
	}
	footerY := body.Y + body.H
	if a.overlay == "settings" || a.overlay == "profiles" {
		p.rect(workspace.Rect{X: body.X, Y: footerY, W: body.W, H: 1}, border)
	}
	if a.overlay == "settings" {
		p.label("Configuration file", x, footerY+7, muted, true)
		p.fittedLabel(w-161, x, footerY+27, foreground, a.configPath)
		save := workspace.Rect{X: x + w - 144, Y: footerY + 12, W: 144, H: 34}
		fill := accent
		if a.buttonHover(save, actionSaveConfig, 0) {
			fill = foreground
		}
		p.rounded(save, 6, fill, border, 0)
		label := "Save preferences"
		p.label(label, save.X+(save.W-p.labelWidth(label))/2, save.Y+8, background, true)
	} else if a.overlay == "profiles" {
		p.fittedLabel(w, x, footerY+19, muted, "Choose a profile to open it in a new tab.")
	}
}

func clipRow(r, body workspace.Rect) workspace.Rect {
	bottom := min(r.Y+r.H, body.Y+body.H)
	r.Y = max(r.Y, body.Y)
	r.H = max(0, bottom-r.Y)
	return r
}

func (a *App) drawSettings(x, y, w float32) {
	p := &a.paint
	p.label("Color theme", x, y+12, foreground, true)
	names := config.ThemeNames()
	cardW := (w - 16) / float32(len(names))
	for i, name := range names {
		theme := config.ThemeByName(name)
		card := workspace.Rect{X: x + float32(i)*(cardW+8), Y: y + 37, W: cardW, H: 74}
		edge, weight := border, float32(1)
		hot := a.buttonHover(card, actionSelectTheme, i)
		selected := name == a.cfg.Theme
		if selected {
			edge, weight = accent, 2
		} else if hot {
			edge = muted
		}
		p.rounded(card, 7, rgb(theme.Background), edge, weight)
		sx, sy := card.X+12, card.Y+13
		tone := rgb(theme.Accent)
		p.label("❯", sx, sy-6, tone, true)
		p.rounded(workspace.Rect{X: sx + 15, Y: sy + 2, W: cardW * .28, H: 4}, 2, rgb(theme.Foreground), edge, 0)
		p.rounded(workspace.Rect{X: sx + 4, Y: sy + 15, W: cardW * .19, H: 3}, 1.5, rgb(theme.TerminalPalette[4]), edge, 0)
		p.rounded(workspace.Rect{X: sx + 9 + cardW*.19, Y: sy + 15, W: cardW * .33, H: 3}, 1.5, rgb(theme.Muted), edge, 0)
		p.label(themeLabel(name), sx, card.Y+46, rgb(theme.Foreground), selected)
		if selected {
			p.rounded(workspace.Rect{X: card.X + card.W - 23, Y: card.Y + 51, W: 11, H: 11}, 5.5, tone, tone, 0)
			p.rounded(workspace.Rect{X: card.X + card.W - 20, Y: card.Y + 54, W: 5, H: 5}, 2.5, rgb(theme.Background), tone, 0)
		}
	}
	var number [32]byte
	p.rect(workspace.Rect{X: x, Y: y + 125, W: w, H: 1}, border)
	p.label("Font size", x, y+144, foreground, true)
	step := workspace.Rect{X: x + w - 120, Y: y + 135, W: 120, H: 34}
	p.rounded(step, 6, chrome, border, 1)
	a.iconButton("minus", workspace.Rect{X: step.X + 2, Y: step.Y + 2, W: 30, H: 30}, actionFontDelta, -1, muted, surface, foreground)
	a.iconButton("plus", workspace.Rect{X: step.X + 88, Y: step.Y + 2, W: 30, H: 30}, actionFontDelta, 1, muted, surface, foreground)
	buf := strconv.AppendInt(number[:0], int64(a.cfg.FontSize), 10)
	size := string(append(buf, " px"...))
	p.label(size, step.X+(step.W-p.labelWidth(size))/2, step.Y+8, foreground, false)
	p.rect(workspace.Rect{X: x, Y: y + 180, W: w, H: 1}, border)
	p.label("Terminal font", x, y+196, foreground, true)
	right := x + w
	font := fontName(a.cfg.FontPath)
	valueW := min(w*.64, p.labelWidth(font))
	p.fittedLabel(valueW, right-valueW, y+196, muted, font)
	p.rect(workspace.Rect{X: x, Y: y + 225, W: w, H: 1}, border)
	p.label("Scrollback", x, y+241, foreground, true)
	buf = strconv.AppendInt(number[:0], int64(a.cfg.Scrollback), 10)
	history := string(append(buf, " lines"...))
	p.label(history, right-p.labelWidth(history), y+241, muted, false)
}
