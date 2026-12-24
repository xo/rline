module github.com/xo/rline/_examples/transit

go 1.27.1

require (
	github.com/xo/rline v0.1.0
	github.com/xo/transit v0.13.1
	github.com/xo/transit/grammars/bash v0.13.1
	github.com/xo/transit/grammars/c v0.13.1
	github.com/xo/transit/grammars/go v0.13.1
	github.com/xo/transit/grammars/javascript v0.13.1
	github.com/xo/transit/grammars/json v0.13.1
	github.com/xo/transit/grammars/python v0.13.1
	github.com/xo/transit/grammars/ruby v0.13.1
	github.com/xo/transit/grammars/rust v0.13.1
)

require (
	github.com/clipperhouse/uax29/v2 v2.7.0 // indirect
	github.com/mattn/go-runewidth v0.0.34 // indirect
	github.com/xo/inputrc v0.11.6 // indirect
	github.com/xo/terminfo v1.3.1 // indirect
	golang.org/x/sys v0.49.0 // indirect
)

replace github.com/xo/rline => ../..
