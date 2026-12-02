package capture

import (
	"fmt"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// keyStroke is one key that a Windows console delivers as a key event: its
// virtual key code, the UTF-16 unit of its character, and the keys held
// with it. It holds no system call, so every system builds and tests it, and
// record_windows.go turns each one into a key going down and coming up.
type keyStroke struct {
	virt  uint16
	char  uint16
	state uint32
}

// The keys that a key event says were held, as dwControlKeyState holds them.
const (
	leftCtrlPressed = 0x0008
	shiftPressed    = 0x0010
)

// The virtual key codes that the sessions type.
const (
	vkBack   = 0x08
	vkTab    = 0x09
	vkReturn = 0x0D
	vkEscape = 0x1B
	vkSpace  = 0x20
	vkEnd    = 0x23
	vkHome   = 0x24
	vkLeft   = 0x25
	vkUp     = 0x26
	vkRight  = 0x27
	vkDown   = 0x28
	vkDelete = 0x2E
	vkF1     = 0x70
)

// sequenceKeys are the escape sequences of the sessions, and the key that a
// console delivers for each. Shift-Tab is Tab with Shift held, and a key
// with no character, such as an arrow, has none.
var sequenceKeys = []struct {
	seq string
	key keyStroke
}{
	{KeyShiftTab, keyStroke{virt: vkTab, char: '\t', state: shiftPressed}},
	{KeyUp, keyStroke{virt: vkUp}},
	{KeyDown, keyStroke{virt: vkDown}},
	{KeyRight, keyStroke{virt: vkRight}},
	{KeyLeft, keyStroke{virt: vkLeft}},
	{KeyHome, keyStroke{virt: vkHome}},
	{KeyEnd, keyStroke{virt: vkEnd}},
	{KeyF1, keyStroke{virt: vkF1}},
	{"\x1b[3~", keyStroke{virt: vkDelete}},
}

// keyStrokes turns the bytes of a step into the keys that a person presses
// on a Windows console to send them.
//
// A carriage return is Enter, a tab is Tab, Esc alone is Esc, and DEL is
// Backspace, which a console delivers with the character 8. Any other
// control character is its letter with Ctrl held, so a line feed is Ctrl-J.
// A character above U+FFFF arrives as two events, one for each half of its
// UTF-16 pair, as a console delivers it. An escape sequence that no key
// sends returns ErrUnknownKey.
func keyStrokes(send string) ([]keyStroke, error) {
	var keys []keyStroke
	for i := 0; i < len(send); {
		if send[i] == 0x1b {
			k, n := escapeKey(send[i:])
			keys = append(keys, k)
			i += n
			continue
		}
		r, size := utf8.DecodeRuneInString(send[i:])
		if r == utf8.RuneError && size == 1 {
			return nil, fmt.Errorf("typing %q: byte %d is not UTF-8: %w", send, i, ErrUnknownKey)
		}
		i += size
		switch {
		case r == '\r':
			keys = append(keys, keyStroke{virt: vkReturn, char: '\r'})
		case r == '\t':
			keys = append(keys, keyStroke{virt: vkTab, char: '\t'})
		case r == 0x7f:
			keys = append(keys, keyStroke{virt: vkBack, char: 0x08})
		case r < ' ':
			keys = append(keys, keyStroke{virt: uint16('A' + r - 1), char: uint16(r), state: leftCtrlPressed})
		case r > 0xffff:
			hi, lo := utf16.EncodeRune(r)
			keys = append(keys, keyStroke{char: uint16(hi)}, keyStroke{char: uint16(lo)})
		default:
			keys = append(keys, keyStroke{virt: charKey(r), char: uint16(r)})
		}
	}
	for _, k := range keys {
		if k.virt == 0 && k.char == 0 {
			return nil, fmt.Errorf("typing %q: %w", send, ErrUnknownKey)
		}
	}
	return keys, nil
}

// escapeKey returns the key for the escape sequence at the start of s, and
// how many bytes it takes. An escape byte that starts no sequence of
// sequenceKeys is Esc alone. A sequence that starts with ESC [ and is not in
// the list is returned as the zero key, which keyStrokes refuses.
func escapeKey(s string) (keyStroke, int) {
	for _, sk := range sequenceKeys {
		if strings.HasPrefix(s, sk.seq) {
			return sk.key, len(sk.seq)
		}
	}
	if strings.HasPrefix(s, "\x1b[") || strings.HasPrefix(s, "\x1bO") {
		return keyStroke{}, 1
	}
	return keyStroke{virt: vkEscape, char: 0x1b}, 1
}

// charKey returns the virtual key code of the key that types r on a US
// keyboard: the key of its letter or digit, or the space bar. Any other
// character has none, and a console reads it from its character alone.
func charKey(r rune) uint16 {
	switch {
	case r >= 'a' && r <= 'z':
		return uint16(r - 'a' + 'A')
	case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return uint16(r)
	case r == ' ':
		return vkSpace
	}
	return 0
}
