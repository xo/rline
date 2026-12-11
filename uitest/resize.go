package main

import (
	"fmt"
	"math"
	"time"
)

// termSize is the size of a terminal: its window in pixels, and its cells as
// the program in it reads them from its terminal.
type termSize struct {
	// width and height are the size of the window, in pixels.
	width, height int

	// cols and rows are the size of the terminal, in cells.
	cols, rows int

	// xpixel and ypixel are the size of the cells together, in pixels, as
	// the terminal gives them with the cells. They are zero when the
	// terminal does not give them.
	xpixel, ypixel int
}

// maxResizeTries is how many changes of the size of the window fitCells
// makes before it fails.
const maxResizeTries = 8

// fitCells changes the size of a window until its terminal has cols by rows
// cells, as resizeWindow on Windows does. read returns the size of the
// window and of the terminal, and set changes the size of the window, in
// pixels. It returns the sizes in cells after each change, and fails when
// the terminal does not reach cols by rows after maxResizeTries changes.
//
// A window holds more than cells: padding, and in wezterm a row of tabs. So
// a guess of the size of a cell from the whole window is too large. On
// Linux on 2026-12-09, a resize of wezterm to 24 columns made 23 that way
// (backlog item 208). The first guess is the size in pixels of the cells,
// when the terminal gives it, divided by the cells. The guess is then exact,
// and the first change reaches the size. The program draws its line once at
// each size that a change reaches, so a change that misses puts a size that
// the session did not ask for in the log. Without the size in pixels, the
// first guess is the whole window divided by the cells. After each change,
// the size of a cell is the change in pixels divided by the change in cells.
func fitCells(cols, rows int, read func() (termSize, error), set func(width, height int) error) ([]termSize, error) {
	s, err := read()
	if err != nil {
		return nil, err
	}
	if s.cols <= 0 || s.rows <= 0 {
		return nil, fmt.Errorf("the terminal has %dx%d cells, so the size of a cell is not known", s.cols, s.rows)
	}
	cw := cellSize(s.width, s.xpixel, s.cols)
	ch := cellSize(s.height, s.ypixel, s.rows)
	var steps []termSize
	for i := 0; i < maxResizeTries && (s.cols != cols || s.rows != rows); i++ {
		w := s.width + int(math.Round(float64(cols-s.cols)*cw))
		h := s.height + int(math.Round(float64(rows-s.rows)*ch))
		if err := set(w, h); err != nil {
			return steps, err
		}
		s2, err := read()
		if err != nil {
			return steps, err
		}
		steps = append(steps, s2)
		if s2.cols != s.cols && s2.width != s.width {
			cw = math.Abs(float64(s2.width-s.width) / float64(s2.cols-s.cols))
		}
		if s2.rows != s.rows && s2.height != s.height {
			ch = math.Abs(float64(s2.height-s.height) / float64(s2.rows-s.rows))
		}
		s = s2
	}
	if s.cols != cols || s.rows != rows {
		return steps, fmt.Errorf("the terminal has %dx%d cells after %d changes of the window", s.cols, s.rows, maxResizeTries)
	}
	return steps, nil
}

// cellSize returns the first guess of the size of one cell, in pixels. The
// size in pixels of the cells is used when the terminal gives it and it fits
// in the window, and the size of the whole window when not. A size in
// pixels larger than the window comes from a scale of the screen, and is
// not in the pixels of the window.
func cellSize(window, cells, n int) float64 {
	if cells > 0 && cells <= window {
		return float64(cells) / float64(n)
	}
	return float64(window) / float64(n)
}

// stableSize reads the size until it stays the same for quiet, and returns
// it. A read that fails is tried again, because the window and the shell in
// it take a moment to start. It fails when the size does not stay the same
// for quiet within limit, with the last error of read if the last read
// failed.
//
// A terminal can change its size by itself after its window opens. ghostty
// opened at 29x7 for 30x10 and changed its size after the program started,
// on 2026-12-06. So fitOpened waits for the size to settle before it reads
// the size that the window opened at.
func stableSize(read func() (termSize, error), quiet, limit time.Duration) (termSize, error) {
	deadline := time.Now().Add(limit)
	var last termSize
	var lastErr error
	since := time.Time{}
	for {
		s, err := read()
		now := time.Now()
		lastErr = err
		switch {
		case err != nil:
		case since.IsZero() || s != last:
			last, since = s, now
		case now.Sub(since) >= quiet:
			return s, nil
		}
		if now.After(deadline) {
			if lastErr != nil {
				return last, lastErr
			}
			return last, fmt.Errorf("the size of the terminal did not stay the same for %v within %v", quiet, limit)
		}
		time.Sleep(quiet / 6)
	}
}
