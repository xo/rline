package test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	cdpruntime "github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"

	"github.com/xo/rline"
)

// The browser and the server that every test shares. TestMain sets them.
var (
	// browser is the context of the first tab of Chrome. A test opens a tab
	// of its own from it. It is nil when no Chrome was found.
	browser context.Context

	// serverURL is the address of the server that gives the page and
	// ghostty-web.
	serverURL string

	// noChrome says why no browser started, when none did.
	noChrome string
)

// moduleDir is the folder of ghostty-web that npm ci installs, and distDir
// is the folder of the files that the page loads from it.
const (
	moduleDir = "node_modules/ghostty-web"
	distDir   = moduleDir + "/dist"
)

// wait is how long a test waits for the screen or a line before it fails.
const wait = 5 * time.Second

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

// run starts the server and Chrome, runs the tests, and stops both.
// When RLINE_REQUIRE_CHROME is 1, as in CI, a missing Chrome fails the run,
// and does not skip the tests (D154).
func run(m *testing.M) int {
	path := findChrome()
	if path == "" {
		noChrome = "no Chrome or Chromium was found, so nothing checked what rline draws in ghostty-web. " +
			"Install one, or name it in RLINE_CHROME"
		if os.Getenv("RLINE_REQUIRE_CHROME") == "1" {
			fmt.Fprintf(os.Stderr, "RLINE_REQUIRE_CHROME is 1, and %s\n", noChrome)
			return 1
		}
		return m.Run()
	}
	srv := httptest.NewServer(pageHandler())
	defer srv.Close()
	serverURL = srv.URL
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(path))
	actx, cancelAlloc := chromedp.NewExecAllocator(context.Background(), opts...)
	defer cancelAlloc()
	bctx, cancelBrowser := chromedp.NewContext(actx)
	defer cancelBrowser()
	if err := chromedp.Do(bctx); err != nil {
		fmt.Fprintf(os.Stderr, "starting %s: %v\n", path, err)
		return 1
	}
	browser = bctx
	return m.Run()
}

// findChrome returns the path of Chrome or Chromium, or "" when there is
// none. RLINE_CHROME names one that is somewhere else.
func findChrome() string {
	names := []string{
		"google-chrome-stable", "google-chrome", "chromium", "chromium-browser",
		"headless-shell", "headless_shell", "chrome",
	}
	switch runtime.GOOS {
	case "darwin":
		names = append(names,
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium")
	case "windows":
		names = append(names, "chrome.exe",
			`C:\Program Files\Google\Chrome\Application\chrome.exe`,
			`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`)
	}
	if env := os.Getenv("RLINE_CHROME"); env != "" {
		names = []string{env}
	}
	for _, name := range names {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

// pageHandler gives the page at / and the files of ghostty-web under
// /ghostty-web/.
func pageHandler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.Dir("testdata")))
	mux.Handle("/ghostty-web/", http.StripPrefix("/ghostty-web/", http.FileServer(http.Dir(distDir))))
	return mux
}

// screen is what the terminal in the page shows: the text of each row, with
// the spaces at the end cut, and the cursor, from 0.
type screen struct {
	Rows []string `json:"rows"`
	X    int      `json:"x"`
	Y    int      `json:"y"`
}

// String draws the screen with the cursor as a bar.
func (s screen) String() string {
	var b strings.Builder
	for y, row := range s.Rows {
		if y == s.Y {
			pad := max(s.X-len(row), 0)
			row += strings.Repeat(" ", pad)
			row = row[:s.X] + "|" + row[s.X:]
		}
		fmt.Fprintf(&b, "  %2d %q\n", y, row)
	}
	return b.String()
}

// matches reports whether s shows the rows of want, every other row empty,
// and the cursor where want has it. The spaces at the end of a row of want
// do not count, as they do not in s.
func (s screen) matches(want screen) bool {
	if s.X != want.X || s.Y != want.Y || len(s.Rows) < len(want.Rows) {
		return false
	}
	for y, row := range want.Rows {
		if s.Rows[y] != strings.TrimRight(row, " ") {
			return false
		}
	}
	for _, row := range s.Rows[len(want.Rows):] {
		if row != "" {
			return false
		}
	}
	return true
}

// page is one tab of Chrome with the terminal of ghostty-web in it. It is
// the rline Terminal of the test: what the keyboard of the terminal sends is
// what Read gives, and what rline writes goes to the terminal.
type page struct {
	// tab is the context of the tab. chromedp names a tab by its context.
	tab context.Context

	// keys carries what the keyboard of the terminal sent, in order. It is
	// closed when the tab ends. pending is what is left of the last part.
	keys    chan []byte
	pending []byte

	// cols and rows are the size of the terminal, as the page reported it
	// last, and resized says that it changed.
	mu         sync.Mutex
	cols, rows int
	resized    chan struct{}

	// written is every byte that rline wrote, for the message of a test
	// that fails.
	written strings.Builder

	// cut says that a resize cuts the rows and does not reflow them, as in
	// xterm.js 6.0.0 (D155).
	cut bool
}

// cutPage is a page whose Terminal says that it does not reflow its rows,
// as a Terminal of xterm.js says (D155).
type cutPage struct {
	*page
}

// Reflows says that a resize does not reflow the rows.
func (cutPage) Reflows() bool { return false }

// message is what the page sends to the binding rlineSend: what the
// keyboard sent, or the new size of the terminal.
type message struct {
	Data *string `json:"data"`
	Cols int     `json:"cols"`
	Rows int     `json:"rows"`
}

// newPage opens the page in a tab of its own, with a terminal of cols
// columns and rows rows, and waits until the terminal is open.
func newPage(t *testing.T, cols, rows int) *page {
	t.Helper()
	return openPage(t, cols, rows, false)
}

// newCutPage opens the page as newPage does, with a terminal whose resize
// cuts the rows and does not reflow them, as in xterm.js 6.0.0. newReader
// gives rline a Terminal that says so (D155).
func newCutPage(t *testing.T, cols, rows int) *page {
	t.Helper()
	return openPage(t, cols, rows, true)
}

// openPage opens the page for newPage and newCutPage.
func openPage(t *testing.T, cols, rows int, cut bool) *page {
	t.Helper()
	if browser == nil {
		t.Skip(noChrome)
	}
	if _, err := os.Stat(filepath.Join(distDir, "ghostty-web.js")); err != nil {
		t.Fatalf("ghostty-web is not installed: %v. Run npm ci in the folder test", err)
	}
	tab, cancel := chromedp.NewContext(browser)
	t.Cleanup(cancel)
	p := &page{
		tab:     tab,
		keys:    make(chan []byte, 64),
		cols:    cols,
		rows:    rows,
		resized: make(chan struct{}, 1),
		cut:     cut,
	}
	// The binding is there in every document that the tab loads, so it
	// is added before the page.
	addBinding := chromedp.Func(func(ctx context.Context, tt *chromedp.Target) error {
		_, err := cdp.Call(ctx, tt, cdpruntime.AddBinding, cdpruntime.AddBindingParams{Name: "rlineSend"})
		return err //nolint:wrapcheck // the test wraps it below
	})
	if err := chromedp.Do(tab, addBinding); err != nil {
		t.Fatalf("adding the binding: %v", err)
	}
	events := chromedp.Events(tab, cdpruntime.BindingCalled)
	go p.receive(events)
	url := fmt.Sprintf("%s/index.html?cols=%d&rows=%d", serverURL, cols, rows)
	if cut {
		url += "&reflow=0"
	}
	if err := chromedp.Do(tab, chromedp.Navigate(url)); err != nil {
		t.Fatalf("opening %s: %v", url, err)
	}
	deadline := time.Now().Add(wait)
	for {
		state, err := chromedp.Run(tab, chromedp.Evaluate[string](
			`window.rlineReady ? "ready" : (window.rlineError || "")`))
		switch {
		case err != nil:
			t.Fatalf("asking the page whether the terminal is open: %v", err)
		case state == "ready":
			return p
		case state != "":
			t.Fatalf("the page could not open the terminal: %s", state)
		case time.Now().After(deadline):
			t.Fatalf("the terminal did not open in %v", wait)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// receive reads what the page sends to rlineSend, in the order that the
// page sent it, until the tab ends.
func (p *page) receive(events iter.Seq2[cdpruntime.EventBindingCalled, error]) {
	defer close(p.keys)
	for ev, err := range events {
		if err != nil {
			return
		}
		var msg message
		if ev.Name != "rlineSend" || json.Unmarshal([]byte(ev.Payload), &msg) != nil {
			continue
		}
		if msg.Data != nil {
			p.keys <- []byte(*msg.Data)
			continue
		}
		p.mu.Lock()
		p.cols, p.rows = msg.Cols, msg.Rows
		p.mu.Unlock()
		select {
		case p.resized <- struct{}{}:
		default:
		}
	}
}

// Read gives what the keyboard of the terminal sent. It returns io.EOF when
// the tab ends.
func (p *page) Read(b []byte) (int, error) {
	if len(p.pending) == 0 {
		next, ok := <-p.keys
		if !ok {
			return 0, io.EOF
		}
		p.pending = next
	}
	n := copy(b, p.pending)
	p.pending = p.pending[n:]
	return n, nil
}

// Write writes what rline draws to the terminal in the page as it is, and
// returns when the terminal has it. rline writes a carriage return in front
// of each newline to a Terminal (D152), so the bytes need no conversion,
// although ghostty-web, as xterm.js, moves down at a bare newline and keeps
// the column.
func (p *page) Write(b []byte) (int, error) {
	p.mu.Lock()
	p.written.Write(b)
	p.mu.Unlock()
	js := fmt.Sprintf("rlineWrite(%q)", base64.StdEncoding.EncodeToString(b))
	if _, err := chromedp.Run(p.tab, chromedp.Evaluate[chromedp.Void](js)); err != nil {
		return 0, fmt.Errorf("writing to the terminal in the page: %w", err)
	}
	return len(b), nil
}

// Size gives the size of the terminal, as the page reported it last.
func (p *page) Size() (cols, rows int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cols, p.rows
}

// Resized says when the size of the terminal changes.
func (p *page) Resized() <-chan struct{} {
	return p.resized
}

// screen reads the rows of the screen and the cursor from the buffer of the
// terminal.
func (p *page) screen(t *testing.T) screen {
	t.Helper()
	s, err := chromedp.Run(p.tab, chromedp.Evaluate[screen]("rlineScreen()"))
	if err != nil {
		t.Fatalf("reading the screen: %v", err)
	}
	return s
}

// waitBells waits until the terminal in the page rang its bell want times
// since it opened. what says when. A wait that follows waitScreen sees each
// bell that rline wrote before the draw, because the page gets the bytes in
// the order that rline wrote them.
func (p *page) waitBells(t *testing.T, what string, want int) {
	t.Helper()
	deadline := time.Now().Add(wait)
	for {
		got, err := chromedp.Run(p.tab, chromedp.Evaluate[int]("rlineBells"))
		if err != nil {
			t.Fatalf("reading the bells: %v", err)
		}
		if got == want {
			return
		}
		if got > want || time.Now().After(deadline) {
			p.mu.Lock()
			written := p.written.String()
			p.mu.Unlock()
			t.Fatalf("%s: the terminal rang its bell %d times, want %d. rline wrote %q", what, got, want, written)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// waitScreen waits until the terminal shows the rows of want, every other row
// empty, with the cursor where want has it. what says what the screen holds.
func (p *page) waitScreen(t *testing.T, what string, want screen) {
	t.Helper()
	deadline := time.Now().Add(wait)
	for {
		got := p.screen(t)
		if got.matches(want) {
			return
		}
		if time.Now().After(deadline) {
			p.mu.Lock()
			written := p.written.String()
			p.mu.Unlock()
			t.Fatalf("%s: the screen is\n%swant\n%srline wrote %q", what, got, want, written)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// press sends keys to the terminal as key events of Chrome, which
// ghostty-web encodes. A key of the package kb, such as kb.ArrowLeft, is a
// rune of keys.
func (p *page) press(t *testing.T, keys string, opts ...chromedp.KeyOption) {
	t.Helper()
	if err := chromedp.Do(p.tab, chromedp.KeyEvent(keys, opts...)); err != nil {
		t.Fatalf("pressing %q: %v", keys, err)
	}
}

// typeText sends text to rline as the keyboard of the terminal sends what
// is typed, through the binding that the page calls. It is for text that
// press cannot type: chromedp sends no key event for a code point outside
// ASCII.
func (p *page) typeText(t *testing.T, text string) {
	t.Helper()
	data, err := json.Marshal(message{Data: &text})
	if err != nil {
		t.Fatal(err)
	}
	js := fmt.Sprintf("window.rlineSend(%q)", data)
	if _, err := chromedp.Run(p.tab, chromedp.Evaluate[chromedp.Void](js)); err != nil {
		t.Fatalf("typing %q: %v", text, err)
	}
}

// resize makes the terminal in the page cols columns wide and rows rows high.
// The page reports the new size, as it reports one that a person makes. It
// waits until rline has the new size and has drawn after it, so that the
// next key comes after the draw.
func (p *page) resize(t *testing.T, cols, rows int) {
	t.Helper()
	p.mu.Lock()
	drawn := p.written.Len()
	p.mu.Unlock()
	js := fmt.Sprintf("rlineResize(%d, %d)", cols, rows)
	if _, err := chromedp.Run(p.tab, chromedp.Evaluate[chromedp.Void](js)); err != nil {
		t.Fatalf("resizing the terminal: %v", err)
	}
	deadline := time.Now().Add(wait)
	for {
		p.mu.Lock()
		done := p.cols == cols && p.rows == rows && p.written.Len() > drawn
		p.mu.Unlock()
		if done {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("rline drew nothing in %v after the terminal changed to %dx%d", wait, cols, rows)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// reader reads lines with a Session on a page.
type reader struct {
	p     *rline.Prompt
	lines chan result
}

// result is what one ReadLine gave.
type result struct {
	line string
	err  error
}

// newReader makes a Session on p that lays out its rows as bash does: the
// prompt "$ ", no wrap mark, no indent, and no hint (D91). opts come after
// these. A page of newCutPage is a Terminal that says that it does not
// reflow its rows.
func newReader(t *testing.T, p *page, opts ...rline.Option) *reader {
	t.Helper()
	var term rline.Terminal = p
	if p.cut {
		term = cutPage{p}
	}
	base := []rline.Option{
		rline.WithTerminal(term),
		rline.WithPrompt("$ ", "> "),
		rline.WithWrapMark(false),
		rline.WithMultilineIndent(false),
		rline.WithHints(false),
		rline.WithInlineHelp(false),
	}
	s, err := rline.New(append(base, opts...)...)
	if err != nil {
		t.Fatalf("making the Session: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return &reader{p: s, lines: make(chan result, 1)}
}

// start reads one line in a goroutine. next gives it.
func (r *reader) start() {
	go func() {
		line, err := r.p.ReadLine("")
		r.lines <- result{line, err}
	}()
}

// next waits for the line that start began to read.
func (r *reader) next(t *testing.T) string {
	t.Helper()
	select {
	case res := <-r.lines:
		if res.err != nil {
			t.Fatalf("reading the line: %v", res.err)
		}
		return res.line
	case <-time.After(wait):
		t.Fatalf("the line did not come back in %v", wait)
	}
	return ""
}
