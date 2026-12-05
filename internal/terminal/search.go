package terminal

import (
	"bytes"
	"slices"
	"sort"
)

// SearchIndex stores one cumulative match count per physical row. Even a
// single-character query matching every cell uses O(rows) retained memory.
// Individual matches are decoded only for navigation and the visible viewport.
type SearchIndex struct {
	ends        []int
	needle      []byte
	query       string
	width       int
	history     *scrollback
	historyRows int
	discarded   uint64
}

func (index *SearchIndex) Count() int {
	if len(index.ends) == 0 {
		return 0
	}
	return index.ends[len(index.ends)-1]
}

func (index *SearchIndex) Clear() {
	*index = SearchIndex{}
}

func (s *Session) IndexSearch(index *SearchIndex, query string) {
	if query == "" {
		index.Clear()
		return
	}
	h := s.packedHistory()
	width := s.Term.Width()
	rows := s.HistoryLen() + s.Term.Height()
	kept := 0
	if cap(index.ends) > max(1024, rows*4) {
		index.ends = nil
	} else if h != nil && h == index.history && width == index.width && query == index.query {
		kept = index.retainHistory(h.discarded - index.discarded)
	}
	if query != index.query {
		index.needle = appendLower(index.needle[:0], query)
	}
	index.history, index.width, index.query = h, width, query
	if h != nil {
		index.historyRows, index.discarded = h.size, h.discarded
	} else {
		index.historyRows, index.discarded = 0, 0
	}
	index.ends = index.ends[:kept]
	total := index.Count()
	index.ends = slices.Grow(index.ends, rows-kept)[:rows]
	// A match extending into a packed row's implicit blanks must end in a space.
	includePadding := index.needle[len(index.needle)-1] == ' '
	for row := kept; row < rows; row++ {
		total += bytes.Count(s.searchText(row, includePadding), index.needle)
		index.ends[row] = total
	}
}

// Packed rows are immutable. Shift surviving counts back to row zero and
// subtract the matches evicted since the last refresh. Live rows are rescanned.
func (index *SearchIndex) retainHistory(dropped uint64) int {
	if dropped >= uint64(index.historyRows) {
		return 0
	}
	kept := index.historyRows - int(dropped)
	if dropped > 0 {
		removed := index.ends[dropped-1]
		for row := range kept {
			index.ends[row] = index.ends[row+int(dropped)] - removed
		}
	}
	return kept
}

// Indexing packed history only needs text. Match and VisibleInto build the
// byte-to-column map when they locate or highlight an individual match.
func (s *Session) searchText(row int, includePadding bool) []byte {
	h := s.packedHistory()
	if h == nil || row >= h.size {
		line, _ := s.searchRow(row)
		return line
	}
	packed := h.line(row)
	width := s.Term.Width()
	cols := min(width, packed.columns())
	line := s.findLine[:0]
	if packed.cells == nil {
		line = appendLower(line, packed.text[:cols])
	} else {
		var start uint32
		for _, cell := range packed.cells[:cols] {
			if cell.width > 0 {
				line = appendLower(line, packed.text[start:cell.end])
			}
			start = cell.end
		}
	}
	if includePadding {
		for x := cols; x < width; x++ {
			line = append(line, ' ')
		}
	}
	s.findLine = line
	return line
}

func (index *SearchIndex) Match(s *Session, position int) (Match, bool) {
	if position < 0 || position >= index.Count() {
		return Match{}, false
	}
	row := sort.Search(len(index.ends), func(row int) bool { return index.ends[row] > position })
	if row > 0 {
		position -= index.ends[row-1]
	}
	line, columns := s.searchRow(row)
	for offset := 0; offset < len(line); {
		i := bytes.Index(line[offset:], index.needle)
		if i < 0 {
			break
		}
		start := offset + i
		if position == 0 {
			return s.searchMatch(row, start, start+len(index.needle)-1, columns), true
		}
		position--
		offset = start + len(index.needle)
	}
	return Match{}, false
}

func (index *SearchIndex) VisibleInto(s *Session, dst []Match, start, rows int) []Match {
	dst = dst[:0]
	for row := max(0, start); row < min(start+rows, len(index.ends)); row++ {
		previous := 0
		if row > 0 {
			previous = index.ends[row-1]
		}
		if index.ends[row] == previous {
			continue
		}
		line, columns := s.searchRow(row)
		for offset := 0; offset < len(line); {
			i := bytes.Index(line[offset:], index.needle)
			if i < 0 {
				break
			}
			first := offset + i
			last := first + len(index.needle) - 1
			dst = append(dst, s.searchMatch(row, first, last, columns))
			offset = last + 1
		}
	}
	if cap(dst) > max(1024, len(dst)*4) {
		trimmed := make([]Match, len(dst))
		copy(trimmed, dst)
		return trimmed
	}
	return dst
}

func (s *Session) searchRow(row int) ([]byte, []int) {
	line, columns := s.findLine[:0], s.findColumns[:0]
	for x := 0; x < s.Term.Width(); x++ {
		c, ok := s.cellValue(x, row)
		value := " "
		if ok {
			if c.Width == 0 {
				continue
			}
			value = c.Content
		}
		start := len(line)
		line = appendLower(line, value)
		for range len(line) - start {
			columns = append(columns, x)
		}
	}
	s.findLine, s.findColumns = line, columns
	return line, columns
}

func (s *Session) searchMatch(row, first, last int, columns []int) Match {
	col, end := columns[first], columns[last]
	width := 1
	if cell, ok := s.cellValue(end, row); ok {
		width = max(1, cell.Width)
	}
	return Match{Row: row, Col: col, Width: end - col + width}
}
