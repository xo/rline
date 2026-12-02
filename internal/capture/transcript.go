package capture

import (
	"fmt"
	"strconv"
	"strings"
)

// transcriptVersion marks the golden file format. Raise it when the format
// changes, so that a stale golden file fails loudly.
const transcriptVersion = 1

// ErrBadEscape reports text that Unescape cannot read.
type ErrBadEscape struct {
	// Offset is the position of the fault in the text.
	Offset int

	// Reason says what is wrong.
	Reason string
}

// Error satisfies the error interface.
func (err *ErrBadEscape) Error() string {
	return fmt.Sprintf("bad escape at offset %d: %s", err.Offset, err.Reason)
}

// Escape renders b as printable text for a golden file.
//
// The escape byte becomes the two characters "\e", and other control bytes
// become "\xNN". Bytes above 0x7f pass through, so that UTF-8 text stays
// readable. A real newline follows every "\r" and "\n", which breaks the text
// into lines. Unescape ignores those newlines, so Escape and Unescape return
// the original bytes.
//
// Escape never writes an empty line, because every real newline it adds comes
// after an escape on the same line. A blank line can therefore end a block.
func Escape(b []byte) string {
	var sb strings.Builder
	sb.Grow(len(b) * 2)
	for _, c := range b {
		switch c {
		case 0x1b:
			sb.WriteString(`\e`)
		case '\\':
			sb.WriteString(`\\`)
		case '\t':
			sb.WriteString(`\t`)
		case '\r':
			sb.WriteString(`\r`)
			sb.WriteByte('\n')
		case '\n':
			sb.WriteString(`\n`)
			sb.WriteByte('\n')
		default:
			if c < 0x20 || c == 0x7f {
				fmt.Fprintf(&sb, `\x%02x`, c)
				continue
			}
			sb.WriteByte(c)
		}
	}
	return sb.String()
}

// Unescape reads text that Escape produced and returns the original bytes.
func Unescape(s string) ([]byte, error) {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		c := s[i]
		if c == '\n' {
			// Layout only. Escape adds these to break the text into lines.
			i++
			continue
		}
		if c != '\\' {
			out = append(out, c)
			i++
			continue
		}
		if i+1 >= len(s) {
			return nil, &ErrBadEscape{Offset: i, Reason: `text ends after "\"`}
		}
		switch s[i+1] {
		case 'e':
			out = append(out, 0x1b)
		case '\\':
			out = append(out, '\\')
		case 't':
			out = append(out, '\t')
		case 'r':
			out = append(out, '\r')
		case 'n':
			out = append(out, '\n')
		case 'x':
			if i+4 > len(s) {
				return nil, &ErrBadEscape{Offset: i, Reason: `text ends inside "\x"`}
			}
			v, err := strconv.ParseUint(s[i+2:i+4], 16, 8)
			if err != nil {
				return nil, &ErrBadEscape{Offset: i, Reason: fmt.Sprintf("reading hex %q: %v", s[i+2:i+4], err)}
			}
			out = append(out, byte(v))
			i += 4
			continue
		default:
			return nil, &ErrBadEscape{Offset: i, Reason: fmt.Sprintf(`unknown escape "\%c"`, s[i+1])}
		}
		i += 2
	}
	return out, nil
}

// Encode renders the transcript as the text of a golden file.
//
// The layout names the session, then each exchange in order. A blank line ends
// every block, which is safe because Escape never writes an empty line. An
// exchange that changed the size of the terminal says so in a size line
// after its heading.
func (t *Transcript) Encode() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# rline capture transcript v%d\n", transcriptVersion)
	fmt.Fprintf(&sb, "session: %s\n", t.Session)
	if t.About != "" {
		fmt.Fprintf(&sb, "about: %s\n", t.About)
	}
	fmt.Fprintf(&sb, "term: %s\n", t.Term)
	fmt.Fprintf(&sb, "size: %dx%d\n", t.Cols, t.Rows)
	for i, e := range t.Exchanges {
		fmt.Fprintf(&sb, "\n## step %d\n", i)
		if e.Cols != 0 || e.Rows != 0 {
			fmt.Fprintf(&sb, "size: %dx%d\n", e.Cols, e.Rows)
		}
		writeBlock(&sb, "send", e.Send)
		writeBlock(&sb, "recv", e.Recv)
	}
	return sb.String()
}

// writeBlock writes one named block of escaped bytes, ended by a blank line.
func writeBlock(sb *strings.Builder, name string, b []byte) {
	sb.WriteString(name)
	sb.WriteString(":\n")
	if len(b) != 0 {
		s := Escape(b)
		sb.WriteString(s)
		if !strings.HasSuffix(s, "\n") {
			sb.WriteByte('\n')
		}
	}
	sb.WriteByte('\n')
}

// ParseTranscript reads the text that Encode wrote.
func ParseTranscript(text string) (*Transcript, error) {
	p := &screenParser{lines: strings.Split(text, "\n")}
	t, err := parseTranscript(p)
	if err != nil {
		return nil, fmt.Errorf("reading a transcript, line %d: %w", p.at, err)
	}
	return t, nil
}

// parseTranscript reads the whole transcript.
func parseTranscript(p *screenParser) (*Transcript, error) {
	if line, _ := p.next(); line != fmt.Sprintf("# rline capture transcript v%d", transcriptVersion) {
		return nil, fmt.Errorf("the first line is %q, not the mark of version %d: %w", line, transcriptVersion, ErrBadRecording)
	}
	t := &Transcript{}
	var err error
	if t.Session, err = p.field("session"); err != nil {
		return nil, err
	}
	if p.peek("about:") {
		if t.About, err = p.field("about"); err != nil {
			return nil, err
		}
	}
	if t.Term, err = p.field("term"); err != nil {
		return nil, err
	}
	if t.Cols, t.Rows, err = p.size(); err != nil {
		return nil, err
	}
	for {
		line, ok := p.next()
		if !ok || line == "" && p.at == len(p.lines) {
			return t, nil
		}
		if line != "" {
			return nil, fmt.Errorf("want a blank line before a step, have %q: %w", line, ErrBadRecording)
		}
		i := len(t.Exchanges)
		if line, _ := p.next(); line != fmt.Sprintf("## step %d", i) {
			return nil, fmt.Errorf("want step %d, have %q: %w", i, line, ErrBadRecording)
		}
		var e Exchange
		if p.peek("size:") {
			if e.Cols, e.Rows, err = p.size(); err != nil {
				return nil, err
			}
		}
		if e.Send, err = p.block("send"); err != nil {
			return nil, err
		}
		if e.Recv, err = p.block("recv"); err != nil {
			return nil, err
		}
		t.Exchanges = append(t.Exchanges, e)
	}
}
