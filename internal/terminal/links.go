package terminal

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"

	uv "github.com/charmbracelet/ultraviolet"
)

// WebLink describes a browser link from (Row, Start) through (EndRow, End), inclusive.
type WebLink struct {
	URL                     string
	Row, Start, EndRow, End int
}

var webURLPattern = regexp.MustCompile("(?i)https?://[^\\s<>\"'`，。；！？（）【】「」]+")

// IsWebURL limits browser actions, including OSC 8 targets, to HTTP(S).
func IsWebURL(value string) bool {
	if strings.ContainsFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return false
	}
	u, err := url.Parse(value)
	return err == nil && (strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")) && u.Hostname() != "" && u.Opaque == ""
}

// WebLinkAt resolves explicit OSC 8 links before recognizing plain URLs. It
// reads terminal cells so ANSI styling and wide characters do not shift hits.
func (s *Session) WebLinkAt(pos Position) WebLink {
	width := s.Term.Width()
	if pos.Col < 0 || pos.Col >= width || pos.Row < 0 || pos.Row >= s.HistoryLen()+s.Term.Height() {
		return WebLink{}
	}
	col := pos.Col
	cell, ok := s.cellValue(col, pos.Row)
	for ok && cell.Width == 0 && col > 0 {
		col--
		cell, ok = s.cellValue(col, pos.Row)
	}
	explicit := cell.Link.URL != ""
	if !ok || explicit && !IsWebURL(cell.Link.URL) || !explicit && cell.Content == " " {
		return WebLink{}
	}

	// Bound hover work even if a process prints an unbroken stream of text.
	const maxLinkCells = 64 << 10
	read := func(x, row int) (uv.Cell, bool) {
		c, exists := s.cellValue(x, row)
		return c, exists && (c.Width == 0 || c.Link == cell.Link && (explicit || c.Content != " "))
	}
	// Walk back to the start of this word (or OSC 8 label). A filled
	// right margin by itself is not evidence of an automatic wrap.
	first := Position{pos.Row, col}
	for prev, n := first, 0; ; n++ {
		if prev.Col == 0 {
			w := s.wrapWidth(prev.Row)
			if prev.Row == 0 || w == 0 {
				break
			}
			prev.Row--
			prev.Col = w
		}
		prev.Col--
		c, same := read(prev.Col, prev.Row)
		if !same {
			break
		}
		if n >= maxLinkCells {
			return WebLink{}
		}
		if c.Width > 0 {
			first = prev
		}
	}

	var line strings.Builder
	// Each byte maps to its owning cell, including Unicode cells.
	var cells []Position
	hitByte := -1
	last := first
	count := 0
scan:
	for row, x := first.Row, first.Col; ; row, x = row+1, 0 {
		wrap := s.wrapWidth(row + 1)
		end := wrap
		if end == 0 {
			end = width
		}
		for ; x < end; x++ {
			c, same := read(x, row)
			if !same {
				break scan
			}
			count++
			if count > maxLinkCells {
				return WebLink{}
			}
			if c.Width == 0 {
				continue
			}
			last = Position{row, x + c.Width - 1}
			if !explicit {
				if row == pos.Row && x == col {
					hitByte = line.Len()
				}
				line.WriteString(c.Content)
				for range len(c.Content) {
					cells = append(cells, Position{row, x})
				}
			}
		}
		if wrap == 0 {
			break
		}
	}
	if explicit {
		return WebLink{URL: cell.Link.URL, Row: first.Row, Start: first.Col, EndRow: last.Row, End: last.Col}
	}
	text := line.String()
	for _, span := range webURLPattern.FindAllStringIndex(text, -1) {
		value := trimWebURL(text[span[0]:span[1]])
		if hitByte < span[0] || hitByte >= span[0]+len(value) || !IsWebURL(value) {
			continue
		}
		start, end := cells[span[0]], cells[span[0]+len(value)-1]
		c, _ := s.cellValue(end.Col, end.Row)
		end.Col += max(1, c.Width) - 1
		return WebLink{URL: value, Row: start.Row, Start: start.Col, EndRow: end.Row, End: end.Col}
	}
	return WebLink{}
}

func (s *Session) wrapWidth(row int) int {
	if row <= 0 {
		return 0
	}
	history := s.HistoryLen()
	if row >= history {
		return s.Term.WrapWidth(row - history)
	}
	if h := s.history; h != nil {
		if row < h.size {
			return int(h.line(row).wrapWidth)
		}
		row -= h.size
	}
	return s.Term.Scrollback().WrapWidth(row)
}

// WebLinkColumns returns the inclusive underline bounds for a row of link.
func (s *Session) WebLinkColumns(link WebLink, row int) (int, int) {
	left, right := 0, link.End
	if row == link.Row {
		left = link.Start
	}
	if row < link.EndRow {
		right = s.wrapWidth(row+1) - 1
	}
	return left, min(right, s.Term.Width()-1)
}

func trimWebURL(value string) string {
	for len(value) > 0 {
		last := value[len(value)-1]
		if strings.ContainsRune(".,;:!?", rune(last)) {
			value = value[:len(value)-1]
			continue
		}
		open := byte(0)
		switch last {
		case ')':
			open = '('
		case ']':
			open = '['
		case '}':
			open = '{'
		}
		if open != 0 && strings.Count(value, string(last)) > strings.Count(value, string(open)) {
			value = value[:len(value)-1]
			continue
		}
		break
	}
	return value
}
