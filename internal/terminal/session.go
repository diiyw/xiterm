// Package terminal connects a native PTY to a VT emulator. The UI goroutine
// owns Emulator; the reader and writer goroutines only move bytes.
package terminal

import (
	"bytes"
	"fmt"
	"image/color"
	"io"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"
	"github.com/diiyw/xiterm/internal/config"
)

// process owns the platform PTY and the entire shell lifetime.
type process interface {
	io.ReadWriteCloser
	Resize(cols, rows int) error
	Wait() error
}

type Session struct {
	MouseTracking     bool
	mouseModes        map[ansi.Mode]bool
	Term              *vt.Emulator
	Profile           config.Profile
	Title             string
	Directory         string
	ExitErr           error
	IOErr             error
	Exited            bool
	Revision          uint64
	inputCursor       uv.Position
	inputCursorSet    bool
	applicationCursor bool
	process           process
	output            chan []byte
	pendingOutput     []byte
	pendingBuffer     []byte
	outputPool        bytePool
	finished          chan error
	stop              chan struct{}
	collectorDone     chan struct{}
	writerDone        chan struct{}
	readerDone        chan struct{}
	closeOnce         sync.Once
	writeMu           sync.Mutex
	wake              func()
	transfer          *fileTransfer
	TransferNotice    string
	zprefix           [18]byte
	zcount            int
	zdeadline         time.Time
	ztimer            *time.Timer
	history           *scrollback
	findLine          []byte
	findColumns       []int
	findNeedle        []byte
	pasteEvents       bool
	clipboardOffer    clipboardOffer
	clipboardReplies  chan clipboardReply

	// WriteClipboard receives text from OSC 52 on the goroutine calling Poll.
	WriteClipboard func(string)
}

func Start(profile config.Profile, cols, rows, scrollback int, wake func()) (*Session, error) {
	f, err := startProcess(profile, cols, rows)
	if err != nil {
		return nil, fmt.Errorf("start %s: %w", profile.Shell, err)
	}

	s := &Session{Term: vt.NewEmulator(cols, rows), Profile: profile, Title: profile.Name, Directory: profile.Directory, process: f, output: make(chan []byte, outputQueueSize), finished: make(chan error, 1), stop: make(chan struct{}), collectorDone: make(chan struct{}), writerDone: make(chan struct{}), readerDone: make(chan struct{}), outputPool: newBytePool(outputBlockSize)}
	s.wake = wake
	s.initScrollback(scrollback)
	s.ApplyTheme(config.ThemeByName(config.DefaultTheme))
	s.mouseModes = make(map[ansi.Mode]bool)
	s.bindCallbacks()
	// Read responses and keyboard encodings even when the child is backpressured.
	input := make(chan []byte, ioQueueSize)
	inputPool := newBytePool(inputBlockSize)
	s.clipboardReplies = make(chan clipboardReply, 1)
	go func() {
		defer close(input)
		defer close(s.collectorDone)
		for {
			buf := inputPool.get()
			n, err := s.Term.Read(buf)
			if n > 0 {
				select {
				case input <- buf[:n]:
					buf = nil // The writer returns the block after Write completes.
				case <-s.stop:
					inputPool.put(buf)
					return
				}
			}
			inputPool.put(buf)
			if err != nil {
				return
			}
		}
	}()
	go func() {
		defer close(s.writerDone)
		defer inputPool.clear()
		failed := false
		for {
			select {
			case b, ok := <-input:
				if !ok {
					return
				}
				if !failed {
					failed = s.writeProcess(b) != nil
				}
				// Continue draining after an error so the collector can still stop.
				inputPool.put(b)
			case reply := <-s.clipboardReplies:
				if !failed {
					s.writeMu.Lock()
					failed = reply.write(s.process) != nil
					s.writeMu.Unlock()
				}
			}
		}
	}()
	go func() {
		defer close(s.readerDone)
		defer close(s.output)
		for {
			buf := s.outputPool.get()
			n, err := f.Read(buf)
			if n > 0 {
				select {
				case s.output <- buf[:n]:
					buf = nil // Poll owns the whole block, including partial writes.
					if wake != nil {
						wake()
					}
				case <-s.stop:
					// Keep draining during ConPTY shutdown, including on older Windows.
				}
			}
			s.outputPool.put(buf)
			if err != nil {
				return
			}
		}
	}()
	go func() {
		err := f.Wait()
		s.finished <- err
		if wake != nil {
			wake()
		}
	}()
	return s, nil
}

func (s *Session) bindCallbacks() {
	s.Term.SetCallbacks(vt.Callbacks{
		Title:            func(title string) { s.Title = title },
		WorkingDirectory: func(cwd string) { s.Directory = cwd },
		EnableMode: func(mode ansi.Mode) {
			if mode == ansi.ModeCursorKeys {
				s.applicationCursor = true
			}
			if mode == clipboardPasteMode {
				s.pasteEvents = true
			}
			s.mouseMode(mode, true)
		},
		DisableMode: func(mode ansi.Mode) {
			if mode == ansi.ModeCursorKeys {
				s.applicationCursor = false
			}
			if mode == clipboardPasteMode {
				s.pasteEvents = false
				s.clipboardOffer = clipboardOffer{}
			}
			s.mouseMode(mode, false)
		},
		CursorVisibility: func(bool) {
			// Snapshot the insertion point before a TUI moves its hidden cursor
			// around to repaint. PTY reads can split that repaint across frames.
			s.inputCursor = s.Term.CursorPosition()
			s.inputCursorSet = true
		},
		AltScreen: func(bool) { s.inputCursorSet = false },
	})
	s.Term.RegisterOscHandler(52, s.handleClipboard)
	s.Term.RegisterOscHandler(5522, s.handleClipboardPasteRequest)
}

// InputPosition keeps IME panels at the insertion point during hidden-cursor
// repaints. A visible cursor always supplies the current position.
func (s *Session) InputPosition() uv.Position {
	pos := s.Term.CursorPosition()
	if s.Term.CursorHidden() && s.inputCursorSet {
		pos = s.inputCursor
	}
	pos.X = max(0, min(pos.X, s.Term.Width()-1))
	pos.Y = max(0, min(pos.Y, s.Term.Height()-1))
	return pos
}

// environment replaces inherited entries instead of adding ambiguous duplicates.
func environment(base, extra []string) []string {
	values := map[string]string{}
	keys := []string{}
	for _, entry := range append(append(append([]string{}, base...), extra...), "TERM=xterm-256color", "COLORTERM=truecolor", "TERM_PROGRAM=XiTerm") {
		key, _, ok := strings.Cut(entry, "=")
		if runtime.GOOS == "windows" {
			key = strings.ToUpper(key)
		}
		if !ok {
			continue
		}
		if _, ok = values[key]; !ok {
			keys = append(keys, key)
		}
		values[key] = entry
	}
	result := make([]string, 0, len(keys))
	for _, key := range keys {
		result = append(result, values[key])
	}
	return result
}

// PendingOutput keeps the event loop awake when a bounded Poll leaves queued
// data behind, even if the reader's wake notifications were coalesced.
func (s *Session) PendingOutput() bool {
	if s.transfer != nil {
		select {
		case <-s.transfer.done:
			return true
		default:
		}
	}
	return len(s.pendingOutput) > 0 || len(s.output) > 0 || len(s.finished) > 0 || s.zcount > 0 && !time.Now().Before(s.zdeadline)
}

const pollBudget = 2 * time.Millisecond
const pollWriteSize = 1024

// Poll yields regularly to the native event loop, even when one PTY read
// contains an expensive screen repaint or thousands of scrolling lines.
func (s *Session) Poll() bool {
	return s.PollUntil(time.Now().Add(pollBudget))
}

// PollUntil also respects a shared deadline when several sessions are busy.
func (s *Session) PollUntil(deadline time.Time) bool {
	if limit := time.Now().Add(pollBudget); limit.Before(deadline) {
		deadline = limit
	}
	if deadline := s.ClipboardPasteDeadline(); !deadline.IsZero() && !time.Now().Before(deadline) {
		s.clipboardOffer = clipboardOffer{}
	}
	changed := false
	if s.pollTransfer() {
		changed = true
	}
	for range 8 {
		if !time.Now().Before(deadline) {
			break
		}
		if len(s.pendingOutput) == 0 {
			select {
			case b, ok := <-s.output:
				if !ok {
					goto done
				}
				s.pendingOutput = b
				s.pendingBuffer = b
			default:
				goto done
			}
		}
		b := s.pendingOutput
		n := outputPrefix(b)
		history := s.Term.ScrollbackLen()
		n = s.routeOutput(b[:n])
		if n == 0 {
			break
		}
		s.pendingOutput = b[n:]
		if len(s.pendingOutput) == 0 {
			s.pendingOutput = nil
			s.outputPool.put(s.pendingBuffer)
			s.pendingBuffer = nil
		}
		if s.Term.ScrollbackLen() < history {
			s.releaseClearedHistory()
		}
		changed = true
		s.Revision++
	}
done:
	if s.flushZmodemPrefix(false) {
		changed = true
	}
	// Do not discard the final output when process exit arrives during a
	// partial read. The next poll must finish applying the queued bytes first.
	if len(s.pendingOutput) > 0 || len(s.output) > 0 {
		return changed
	}
	select {
	case err := <-s.finished:
		s.CancelTransfer()
		s.flushZmodemPrefix(true)
		s.Exited = true
		s.clipboardOffer = clipboardOffer{}
		s.ExitErr = err
		changed = true
	default:
	}
	return changed
}

func outputPrefix(b []byte) int {
	if len(b) <= pollWriteSize {
		return len(b)
	}
	// ASCII on both sides is a safe, cheap boundary for ordinary TUI output.
	if b[pollWriteSize-1] < 0x80 && b[pollWriteSize] < 0x80 {
		return pollWriteSize
	}
	// VT flushes a grapheme at the end of each Write. Keep combining marks,
	// emoji and UTF-8 code points together at the boundaries we introduce.
	n := 0
	for n < pollWriteSize {
		cluster, _ := ansi.FirstGraphemeCluster(b[n:], ansi.GraphemeWidth)
		next := n + len(cluster)
		if next == n || next > pollWriteSize && n > 0 {
			break
		}
		n = next
	}
	return max(1, n)
}

func (s *Session) Resize(cols, rows int) error {
	cols = max(2, cols)
	rows = max(1, rows)
	if cols == s.Term.Width() && rows == s.Term.Height() {
		return nil
	}
	if !s.Exited {
		if err := s.process.Resize(cols, rows); err != nil {
			return err
		}
	}
	s.Term.Resize(cols, rows)
	s.Revision++
	return nil
}

func (s *Session) SendText(text string) {
	if s.TransferActive() {
		if strings.ContainsRune(text, '\x03') {
			s.CancelTransfer()
		}
		return
	}
	if !s.Exited {
		s.Term.SendText(text)
	}
}
func (s *Session) SendKey(key uv.KeyPressEvent) {
	if s.TransferActive() {
		if key.Code == 'c' && key.Mod&uv.ModCtrl != 0 || key.Code == uv.KeyEscape {
			s.CancelTransfer()
		}
		return
	}
	if !s.Exited {
		// vt v0.1.0 honors DECCKM for arrows but always encodes Home/End as
		// CSI. xterm applications expect SS3 for these keys in cursor mode.
		if s.applicationCursor && key.Mod == 0 {
			switch key.Code {
			case uv.KeyHome:
				s.Term.SendText("\x1bOH")
				return
			case uv.KeyEnd:
				s.Term.SendText("\x1bOF")
				return
			}
		}
		s.Term.SendKey(key)
	}
}
func (s *Session) Paste(text string) {
	if !s.Exited && !s.TransferActive() {
		s.Term.Paste(text)
	}
}

func (s *Session) Close() {
	s.closeOnce.Do(func() {
		close(s.stop)
		s.clipboardOffer = clipboardOffer{}
		s.CancelTransfer()
		if s.ztimer != nil {
			s.ztimer.Stop()
		}
		_ = s.process.Close()
		if s.transfer != nil {
			<-s.transfer.done
			s.transfer = nil
		}
		_ = s.Term.InputPipe().(io.Closer).Close()
		<-s.collectorDone
		<-s.writerDone
		<-s.readerDone
		_ = s.Term.Close()
		s.pendingOutput, s.pendingBuffer = nil, nil
		for range s.output {
		}
		s.outputPool.clear()
		if s.history != nil {
			s.history.clear()
			s.SetHistoryBudget(nil)
		}
	})
}

func (s *Session) HistoryLen() int {
	if s.Term.IsAltScreen() {
		return 0
	}
	n := s.Term.ScrollbackLen()
	if s.history != nil {
		n += s.history.size
	}
	return n
}

func (s *Session) packedHistory() *scrollback {
	if s.Term.IsAltScreen() {
		return nil
	}
	return s.history
}

// ClearHistory also drops the line references retained by vt's backing slice.
// ClearScrollback alone only resets its length, keeping old cells alive.
func (s *Session) ClearHistory() {
	if s.history != nil {
		s.history.clear()
	}
	s.Term.ClearScrollback()
	s.releaseClearedHistory()
	s.Revision++
}

func (s *Session) releaseClearedHistory() {
	if history := s.Term.Scrollback(); history != nil {
		lines := history.Lines()
		clear(lines[len(lines):cap(lines)])
	}
}
func (s *Session) Cell(x, row int) *uv.Cell {
	history := s.HistoryLen()
	if row < history {
		if s.history != nil {
			if row < s.history.size {
				return s.history.cell(x, row)
			}
			row -= s.history.size
		}
		return s.Term.ScrollbackCellAt(x, row)
	}
	return s.Term.CellAt(x, row-history)
}

// cellValue reads packed history without allocating a decoded row or touching
// the viewport cache. Search and copy can scan any amount of history this way.
func (s *Session) cellValue(x, row int) (uv.Cell, bool) {
	if s.history != nil && !s.Term.IsAltScreen() && row < s.history.size {
		return s.history.cellValue(x, row)
	}
	if c := s.Cell(x, row); c != nil {
		return *c, true
	}
	return uv.Cell{}, false
}

func (s *Session) Line(row int) string {
	var scratch strings.Builder
	return s.selectedText(row, 0, s.Term.Width()-1, &scratch)
}

type Position struct{ Row, Col int }
type Match struct{ Row, Col, Width int }

func (s *Session) Selection(a, b Position) string {
	if a.Row > b.Row || a.Row == b.Row && a.Col > b.Col {
		a, b = b, a
	}
	var scratch strings.Builder
	if a.Row == b.Row {
		return s.selectedText(a.Row, a.Col, b.Col, &scratch)
	}
	width := s.Term.Width()
	lines := make([]string, b.Row-a.Row+1)
	for row := a.Row; row <= b.Row; row++ {
		left, right := 0, width-1
		if row == a.Row {
			left = a.Col
		}
		if row == b.Row {
			right = b.Col
		}
		lines[row-a.Row] = s.selectedText(row, left, right, &scratch)
	}
	return strings.Join(lines, "\n")
}

func (s *Session) selectedText(row, left, right int, scratch *strings.Builder) string {
	if h := s.packedHistory(); h != nil && row >= 0 && row < h.size && left >= 0 {
		line := h.line(row)
		right = min(right, line.columns()-1) // Missing columns are trailing spaces.
		if left > right {
			return ""
		}
		if !line.hasHiddenText {
			text := line.text[line.byteOffset(left):line.byteOffset(right+1)]
			return strings.TrimRight(text, " ")
		}
	}
	start := scratch.Len()
	for x := left; x <= right; x++ {
		c, ok := s.cellValue(x, row)
		if !ok {
			scratch.WriteByte(' ')
		} else if c.Width > 0 {
			scratch.WriteString(c.Content)
		}
	}
	return strings.TrimRight(scratch.String()[start:], " ")
}

// Find maps matching UTF-8 byte ranges back to terminal columns, including wide cells.
func (s *Session) Find(query string) []Match {
	return s.FindInto(nil, query)
}

// FindInto reuses dst and the session's row scratch. The caller owns the
// returned matches; subsequent searches only overwrite them if passed as dst.
// Like the emulator, search is owned by the UI goroutine.
func (s *Session) FindInto(dst []Match, query string) []Match {
	matches := dst[:0]
	if query == "" {
		return matches
	}
	s.findNeedle = appendLower(s.findNeedle[:0], query)
	needle := s.findNeedle
	for row := 0; row < s.HistoryLen()+s.Term.Height(); row++ {
		line, columns := s.searchRow(row)
		for offset := 0; offset < len(line); {
			i := bytes.Index(line[offset:], needle)
			if i < 0 {
				break
			}
			start := offset + i
			end := start + len(needle) - 1
			matches = append(matches, s.searchMatch(row, start, end, columns))
			offset = end + 1
		}
	}
	return matches
}

func appendLower(dst []byte, value string) []byte {
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c >= utf8.RuneSelf {
			for _, r := range value[i:] {
				dst = utf8.AppendRune(dst, unicode.ToLower(r))
			}
			return dst
		}
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		dst = append(dst, c)
	}
	return dst
}

func (s *Session) mouseMode(mode ansi.Mode, enabled bool) {
	switch mode {
	case ansi.ModeMouseX10, ansi.ModeMouseNormal, ansi.ModeMouseButtonEvent, ansi.ModeMouseAnyEvent:
		s.mouseModes[mode] = enabled
	}
	s.MouseTracking = false
	for _, active := range s.mouseModes {
		s.MouseTracking = s.MouseTracking || active
	}
}
func (s *Session) SendMouse(event uv.MouseEvent) {
	if !s.Exited && !s.TransferActive() {
		s.Term.SendMouse(event)
	}
}

// ApplyTheme changes the terminal defaults and ANSI palette for an existing session.
func (s *Session) ApplyTheme(theme config.Theme) {
	s.Term.SetDefaultForegroundColor(color.RGBA{R: uint8(theme.TerminalForeground >> 16), G: uint8(theme.TerminalForeground >> 8), B: uint8(theme.TerminalForeground), A: 255})
	s.Term.SetDefaultBackgroundColor(color.RGBA{R: uint8(theme.TerminalBackground >> 16), G: uint8(theme.TerminalBackground >> 8), B: uint8(theme.TerminalBackground), A: 255})
	for i, value := range theme.TerminalPalette {
		s.Term.SetIndexedColor(i, color.RGBA{R: uint8(value >> 16), G: uint8(value >> 8), B: uint8(value), A: 255})
	}
}

// ResolveColor applies the terminal palette before converting ANSI colors to RGB.
func (s *Session) ResolveColor(c color.Color) color.Color {
	switch value := c.(type) {
	case ansi.BasicColor:
		return s.Term.IndexedColor(int(value))
	case ansi.IndexedColor:
		return s.Term.IndexedColor(int(value))
	}
	return c
}
