// Package test drives rline in ghostty-web, a terminal that runs in a web
// page, in headless Chrome (D151).
//
// ghostty-web has the API of xterm.js over the parser of Ghostty, built to
// WebAssembly. The tests run a Session on a Terminal of their own
// (WithTerminal, D79), so no pseudo-terminal is needed. What the keyboard of
// the terminal in the page sends is what rline reads, and what rline writes
// goes to the terminal in the page. The keys go in as key events of Chrome,
// so that ghostty-web encodes them, and each test reads the rows of the
// screen and the cursor from the buffer of the terminal.
//
// The package is a module of its own, so that rline gets no dependency from
// it. Install the terminal with npm ci in this folder before go test.
//
// RLINE_CHROME names a Chrome that is not on the path. If no Chrome is found,
// the tests skip, unless RLINE_REQUIRE_CHROME is 1: then they fail. CI sets
// it in the job linux-amd64, which runs this module (D154).
package test
