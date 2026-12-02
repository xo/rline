//go:build linux || darwin

package main

import (
	"os"
	"os/exec"
)

// tmuxServer is the name of the socket of the tmux server of the harness.
const tmuxServer = "rline-uitest"

// tmuxArgs returns the command line that runs cmd in tmux, on a server of
// its own with no configuration and no status line, so that cmd gets every
// row. tmux is in the matrix because it rewrites escape sequences on their
// way to the terminal (D60). tmuxStop ends the server after each run.
func tmuxArgs(cmd []string) []string {
	argv := append([]string{"tmux", "-L", tmuxServer, "-f", os.DevNull, "new-session"}, cmd...)
	return append(argv, ";", "set-option", "status", "off")
}

// tmuxStop ends the tmux server of the harness, and the program in it.
//
// The harness kills the terminal at the end of a run, and that ends only the
// tmux client. The server and the program went on, and the next run opened
// a session on that server. The session then had the working directory and
// the environment of the first run, whose home directory was gone, and bash
// wrote "shell-init: error retrieving current directory" above its prompt.
// A server that is not running is not an error.
func tmuxStop() {
	_ = exec.Command("tmux", "-L", tmuxServer, "kill-server").Run()
}
