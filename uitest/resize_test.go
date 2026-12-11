package main

import (
	"errors"
	"testing"
	"time"
)

// fakeTerm is a terminal in a window, for fitCells. Its window holds a frame
// of frameW by frameH pixels, such as padding and a row of tabs, and cells
// of cellW by cellH pixels. A window narrower than minCols cells stops at
// minCols, as one of Windows Terminal stops at 48 (D60).
type fakeTerm struct {
	width, height  int
	frameW, frameH int
	cellW, cellH   int
	minCols        int
	pixels         bool
	sets           int
}

// read returns the size of the window and of the terminal.
func (ft *fakeTerm) read() (termSize, error) {
	s := termSize{
		width: ft.width, height: ft.height,
		cols: (ft.width - ft.frameW) / ft.cellW,
		rows: (ft.height - ft.frameH) / ft.cellH,
	}
	if ft.pixels {
		s.xpixel, s.ypixel = s.cols*ft.cellW, s.rows*ft.cellH
	}
	return s, nil
}

// set changes the size of the window.
func (ft *fakeTerm) set(width, height int) error {
	ft.sets++
	ft.width = max(width, ft.frameW+ft.minCols*ft.cellW)
	ft.height = height
	return nil
}

// newFakeTerm returns a terminal of cols by rows cells, with the frame of
// wezterm on Linux: a padding of one cell at the left and the right, and of
// half a cell at the top and the bottom, and a row of tabs.
func newFakeTerm(cols, rows int, pixels bool) *fakeTerm {
	ft := &fakeTerm{frameW: 16, frameH: 16 + 26, cellW: 8, cellH: 16, pixels: pixels}
	ft.width = ft.frameW + cols*ft.cellW
	ft.height = ft.frameH + rows*ft.cellH
	return ft
}

// TestAResizeReachesItsSizeInOneChange holds backlog item 208: when the
// terminal gives the size of its cells in pixels, the first change of the
// window reaches the size, so the program draws at no other size. A guess
// from the whole window made 23 columns of 24 in wezterm.
func TestAResizeReachesItsSizeInOneChange(t *testing.T) {
	tests := []struct {
		name               string
		fromCols, fromRows int
		toCols, toRows     int
	}{
		{"hscroll to 40", 30, 10, 40, 10},
		{"hscroll to 24", 40, 10, 24, 10},
		{"resize-narrow to 40", 80, 24, 40, 24},
		{"resize-narrow to 100", 40, 24, 100, 24},
		{"resize-multiline to 45", 80, 24, 45, 24},
		{"resize-multiline to 80x18", 45, 24, 80, 18},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ft := newFakeTerm(tt.fromCols, tt.fromRows, true)
			steps, err := fitCells(tt.toCols, tt.toRows, ft.read, ft.set)
			if err != nil {
				t.Fatalf("fitCells: %v", err)
			}
			if len(steps) != 1 {
				t.Errorf("the window changed %d times, with %v, and not once", len(steps), steps)
			}
			got, _ := ft.read()
			if got.cols != tt.toCols || got.rows != tt.toRows {
				t.Errorf("the terminal has %dx%d cells, and not %dx%d", got.cols, got.rows, tt.toCols, tt.toRows)
			}
		})
	}
}

// TestAResizeWithoutPixelsCorrectsItself holds backlog item 208 for a
// terminal that does not give the size of its cells in pixels. The first
// guess, from the whole window, misses, and the changes after it reach the
// size.
func TestAResizeWithoutPixelsCorrectsItself(t *testing.T) {
	ft := newFakeTerm(40, 10, false)
	steps, err := fitCells(24, 10, ft.read, ft.set)
	if err != nil {
		t.Fatalf("fitCells: %v", err)
	}
	if len(steps) < 2 || steps[0].cols != 23 {
		t.Errorf("the changes reached %v; the first was meant to reach 23 columns, as a guess from the whole window did in wezterm", steps)
	}
	got, _ := ft.read()
	if got.cols != 24 || got.rows != 10 {
		t.Errorf("the terminal has %dx%d cells, and not 24x10", got.cols, got.rows)
	}
}

// TestAResizeLearnsTheSizeOfACell holds that fitCells takes the size of a
// cell from the change in pixels and in cells after a change. The frame here
// is as wide as 20 cells, so the guess from the whole window is half as
// large again as a cell. With that guess alone, the changes go past 24
// columns on one side and then the other, and never reach it.
func TestAResizeLearnsTheSizeOfACell(t *testing.T) {
	ft := newFakeTerm(40, 10, false)
	ft.frameW = 160
	ft.width = ft.frameW + 40*ft.cellW
	if _, err := fitCells(24, 10, ft.read, ft.set); err != nil {
		t.Fatalf("fitCells: %v", err)
	}
	if ft.sets != 2 {
		t.Errorf("the window changed %d times, and not twice: once from the guess, and once from the size of a cell learned from the first change", ft.sets)
	}
}

// TestAResizeThatCannotReachItsSizeFails holds that a terminal that stops
// short of the size fails the resize, after maxResizeTries changes, and does
// not let the session go on at another size.
func TestAResizeThatCannotReachItsSizeFails(t *testing.T) {
	ft := newFakeTerm(80, 24, true)
	ft.minCols = 48
	steps, err := fitCells(40, 24, ft.read, ft.set)
	if err == nil {
		t.Fatalf("fitCells reached 40 columns in a window that stops at 48, with %v", steps)
	}
	if ft.sets != maxResizeTries {
		t.Errorf("the window changed %d times, and not %d", ft.sets, maxResizeTries)
	}
}

// TestAResizeThatCannotReadTheSizeFails holds that a resize fails when the
// size of the terminal cannot be read.
func TestAResizeThatCannotReadTheSizeFails(t *testing.T) {
	errRead := errors.New("no program")
	read := func() (termSize, error) { return termSize{}, errRead }
	set := func(int, int) error { return nil }
	if _, err := fitCells(24, 10, read, set); !errors.Is(err, errRead) {
		t.Errorf("fitCells returned %v, and not the error of read", err)
	}
	zero := func() (termSize, error) { return termSize{width: 200, height: 200}, nil }
	if _, err := fitCells(24, 10, zero, set); err == nil {
		t.Error("fitCells went on with a terminal of no cells")
	}
}

// TestTheGuessOfACellIgnoresPixelsLargerThanTheWindow holds that a size in
// pixels from a scaled screen, larger than the window, is not taken for the
// size of the cells.
func TestTheGuessOfACellIgnoresPixelsLargerThanTheWindow(t *testing.T) {
	if got := cellSize(256, 240, 30); got != 8 {
		t.Errorf("cellSize(256, 240, 30) = %v, and not 8", got)
	}
	if got := cellSize(256, 480, 32); got != 8 {
		t.Errorf("cellSize(256, 480, 32) = %v, and not 8, the window divided by the cells", got)
	}
	if got := cellSize(256, 0, 32); got != 8 {
		t.Errorf("cellSize(256, 0, 32) = %v, and not 8, the window divided by the cells", got)
	}
}

// TestTheSizeOfAnOpenedWindowIsReadWhenItSettles holds backlog item 211: a
// terminal can change its size by itself after it opens, and a read can
// fail before its shell starts. stableSize returns the size only after it
// stays the same.
func TestTheSizeOfAnOpenedWindowIsReadWhenItSettles(t *testing.T) {
	errNotYet := errors.New("no shell yet")
	sizes := []termSize{{cols: 29, rows: 7}, {cols: 29, rows: 7}, {cols: 64, rows: 19}}
	n := 0
	read := func() (termSize, error) {
		n++
		switch {
		case n <= 2:
			return termSize{}, errNotYet
		case n-3 < len(sizes):
			return sizes[n-3], nil
		}
		return sizes[len(sizes)-1], nil
	}
	got, err := stableSize(read, 60*time.Millisecond, 2*time.Second)
	if err != nil {
		t.Fatalf("stableSize: %v", err)
	}
	if got.cols != 64 || got.rows != 19 {
		t.Errorf("stableSize returned %dx%d, and not 64x19, the size that stayed", got.cols, got.rows)
	}

	never := func() (termSize, error) { return termSize{}, errNotYet }
	if _, err := stableSize(never, 20*time.Millisecond, 100*time.Millisecond); !errors.Is(err, errNotYet) {
		t.Errorf("stableSize returned %v, and not the error of read", err)
	}
	m := 0
	moving := func() (termSize, error) { m++; return termSize{cols: m, rows: 10}, nil }
	if _, err := stableSize(moving, 20*time.Millisecond, 100*time.Millisecond); err == nil {
		t.Error("stableSize returned a size that never stayed the same")
	}
}
