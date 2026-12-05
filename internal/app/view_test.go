package app

import (
	"fmt"
	"image/color"
	"testing"

	"github.com/charmbracelet/x/vt"
	"github.com/diiyw/xiterm/internal/terminal"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/input"
)

func TestWideCellBackground(t *testing.T) {
	defaultBG, defaultFG := rgb(0xf5f1e8), rgb(0x2d3035)
	for _, tc := range []struct {
		name, sgr string
		want      graphics.ColorRGBA
	}{
		{"true color", "\x1b[48;2;94;92;133m", rgb(0x5e5c85)},
		{"palette", "\x1b[44m", rgb(0x5e5c85)},
		{"reverse", "\x1b[38;2;94;92;133;7m", rgb(0x5e5c85)},
		{"reverse default foreground", "\x1b[7m", defaultFG},
		{"default", "", defaultBG},
	} {
		for _, history := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/history=%t", tc.name, history), func(t *testing.T) {
				s := &terminal.Session{Term: vt.NewEmulator(12, 2)}
				defer s.Term.Close()
				s.Term.SetScrollbackSize(10)
				s.Term.SetIndexedColor(4, color.RGBA{R: 94, G: 92, B: 133, A: 255})
				fmt.Fprint(s.Term, tc.sgr+"中文A文 B\x1b[0m.")
				if history {
					fmt.Fprint(s.Term, "\r\nnext\r\nlast")
					if s.HistoryLen() != 1 {
						t.Fatalf("history length = %d, want 1", s.HistoryLen())
					}
				}
				for _, col := range []int{1, 3, 6} {
					if c := s.Cell(col, 0); c == nil || c.Width != 0 {
						t.Fatalf("column %d is not a wide continuation: %+v", col, c)
					}
				}
				for col := 0; col < s.Term.Width(); col++ {
					want := defaultBG
					if col < 9 {
						want = tc.want
					}
					if got := cellBackground(s, col, 0, defaultBG, defaultFG); got != want {
						t.Errorf("column %d background = %+v, want %+v", col, got, want)
					}
				}
			})
		}
	}
}

func TestCompactPreferencesKeepScrolledControlsInsideBody(t *testing.T) {
	a := paintApp(t)
	a.width, a.height = 480, 320
	a.openOverlay("settings")
	a.keydown(input.KeyPageDown)
	a.draw()
	frame, body, contentH := a.dialogLayout()
	if a.overlayScroll != contentH-body.H || a.overlayScroll == 0 {
		t.Fatalf("page down did not reveal the last preferences row: %v", a.overlayScroll)
	}
	for _, b := range a.buttons {
		switch b.action {
		case actionSelectTheme, actionFontDelta:
			if b.rect.H > 0 && (b.rect.Y < body.Y || b.rect.Y+b.rect.H > body.Y+body.H) {
				t.Fatalf("scrolled control overlaps dialog header or footer: %+v", b)
			}
		}
	}
	a.mouseDown(frame.X+10, frame.Y+10, input.MouseLeft)
	if a.overlay != "settings" {
		t.Fatal("clicking the dialog background dismissed preferences")
	}
	a.mouseDown(0, 0, input.MouseLeft)
	if a.overlay != "" {
		t.Fatal("clicking outside the dialog did not dismiss preferences")
	}
}
