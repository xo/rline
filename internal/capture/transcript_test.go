package capture

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEscapeRoundTrip(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   []byte
		want string
	}{
		{"empty", nil, ""},
		{"plain", []byte("hello"), "hello"},
		{"escape", []byte{0x1b, '[', '3', '1', 'm'}, `\e[31m`},
		{"backslash", []byte(`a\b`), `a\\b`},
		{"tab", []byte("a\tb"), `a\tb`},
		{"newline", []byte("a\nb"), "a\\n\nb"},
		{"carriage return", []byte("a\rb"), "a\\r\nb"},
		{"other control", []byte{0x00, 0x07, 0x7f}, `\x00\x07\x7f`},
		{"utf8", []byte("isoclinε"), "isoclinε"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got := Escape(test.in)
			if got != test.want {
				t.Errorf("Escape(%q) = %q, want %q", test.in, got, test.want)
			}
			back, err := Unescape(got)
			if err != nil {
				t.Fatalf("Unescape(%q): %v", got, err)
			}
			if !bytes.Equal(back, test.in) {
				t.Errorf("round trip of %q gave %q", test.in, back)
			}
		})
	}
}

func TestEscapeAllBytes(t *testing.T) {
	t.Parallel()
	in := make([]byte, 256)
	for i := range in {
		in[i] = byte(i)
	}
	back, err := Unescape(Escape(in))
	if err != nil {
		t.Fatalf("Unescape: %v", err)
	}
	if !bytes.Equal(back, in) {
		t.Errorf("round trip changed the bytes")
	}
}

func TestUnescapeErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"trailing backslash", `abc\`, `text ends after "\"`},
		{"short hex", `\x0`, `text ends inside "\x"`},
		{"bad hex", `\xzz`, "reading hex"},
		{"unknown escape", `\q`, `unknown escape "\q"`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := Unescape(test.in)
			if err == nil {
				t.Fatalf("Unescape(%q) returned no error", test.in)
			}
			var bad *ErrBadEscape
			if !errors.As(err, &bad) {
				t.Fatalf("Unescape(%q) returned %T, want *ErrBadEscape", test.in, err)
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Errorf("Unescape(%q) said %q, want it to contain %q", test.in, err, test.want)
			}
		})
	}
}

func FuzzEscapeRoundTrip(f *testing.F) {
	f.Add([]byte("hello\r\n"))
	f.Add([]byte{0x1b, '[', 'A'})
	f.Fuzz(func(t *testing.T, in []byte) {
		back, err := Unescape(Escape(in))
		if err != nil {
			t.Fatalf("Unescape after Escape of %q: %v", in, err)
		}
		if !bytes.Equal(back, in) {
			t.Errorf("round trip of %q gave %q", in, back)
		}
	})
}

// TestParseTranscriptReadsEveryRecording checks that ParseTranscript reads
// each recording of bytes back into the transcript that Encode wrote it
// from.
func TestParseTranscriptReadsEveryRecording(t *testing.T) {
	t.Parallel()
	for _, dir := range []string{"linux", "darwin"} {
		for _, s := range Sessions {
			if !s.RecordedOn(dir) {
				continue
			}
			text, err := os.ReadFile(filepath.Join("testdata", dir, s.Name+".txt"))
			if err != nil {
				t.Fatal(err)
			}
			tr, err := ParseTranscript(string(text))
			if err != nil {
				t.Errorf("%s/%s: %v", dir, s.Name, err)
				continue
			}
			if got := tr.Encode(); got != string(text) {
				line, a, b := firstDiff(got, string(text))
				t.Errorf("%s/%s does not come back the same, line %d\n got: %s\nwant: %s", dir, s.Name, line, a, b)
			}
		}
	}
}

// TestParseTranscriptKeepsAResize checks that a step that changed the size
// of the terminal keeps the size through Encode and ParseTranscript, and
// that a step that did not change it has none.
func TestParseTranscriptKeepsAResize(t *testing.T) {
	t.Parallel()
	want := &Transcript{
		Session: "resize", Term: "xterm", Cols: 80, Rows: 24,
		Exchanges: []Exchange{
			{Recv: []byte("> ")},
			{Send: []byte("abc"), Recv: []byte("abc")},
			{Cols: 40, Rows: 10, Recv: []byte("\r\x1b[K> abc")},
			{Send: []byte("\r"), Recv: []byte("\r\n")},
		},
	}
	text := want.Encode()
	if !strings.Contains(text, "## step 2\nsize: 40x10\nsend:\n") {
		t.Errorf("the size of step 2 is not after its heading:\n%s", text)
	}
	got, err := ParseTranscript(text)
	if err != nil {
		t.Fatal(err)
	}
	if got.Encode() != text || len(got.Exchanges) != len(want.Exchanges) {
		t.Fatalf("ParseTranscript gave\n%s\nwant\n%s", got.Encode(), text)
	}
	for i, e := range got.Exchanges {
		if w := want.Exchanges[i]; e.Cols != w.Cols || e.Rows != w.Rows ||
			!bytes.Equal(e.Send, w.Send) || !bytes.Equal(e.Recv, w.Recv) {
			t.Errorf("exchange %d came back as %+v, want %+v", i, e, w)
		}
	}
	for _, bad := range []string{
		"",
		strings.Replace(text, "v1", "v9", 1),
		strings.Replace(text, "size: 40x10", "size: wide", 1),
		strings.Replace(text, "## step 2", "## step 7", 1),
		strings.TrimSuffix(text, "\n\n"),
	} {
		if _, err := ParseTranscript(bad); !errors.Is(err, ErrBadRecording) {
			t.Errorf("ParseTranscript of a bad text returned %v, want %v:\n%s", err, ErrBadRecording, bad)
		}
	}
}
