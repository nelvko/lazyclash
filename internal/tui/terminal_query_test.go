package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestSSHStartupQueriesSynchronizedOutput(t *testing.T) {
	for _, tc := range []struct {
		name  string
		env   tea.EnvMsg
		query bool
	}{
		{"generic SSH terminal", tea.EnvMsg{"SSH_TTY=/dev/pts/1", "TERM=xterm-256color"}, true},
		{"Termius via SSH", tea.EnvMsg{"SSH_TTY=/dev/pts/1", "TERM=xterm-256color", "TERM_PROGRAM=Termius"}, true},
		{"SSH multiplexer", tea.EnvMsg{"SSH_TTY=/dev/pts/1", "TERM=tmux-256color"}, true},
		{"local terminal", tea.EnvMsg{"TERM=xterm-256color"}, false},
		{"dumb terminal", tea.EnvMsg{"SSH_TTY=/dev/pts/1", "TERM=dumb"}, false},
		{"Ghostty already probed", tea.EnvMsg{"SSH_TTY=/dev/pts/1", "TERM=xterm-ghostty"}, false},
		{"Windows Terminal already probed", tea.EnvMsg{"SSH_TTY=/dev/pts/1", "TERM=xterm-256color", "WT_SESSION="}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, cmd := (Model{}).Update(tc.env)
			if cmd == nil {
				if tc.query {
					t.Fatal("missing synchronized output query")
				}
				return
			}
			msg := cmd()
			if !tc.query || msg != (tea.RawMsg{Msg: ansi.RequestModeSynchronizedOutput}) {
				t.Fatalf("unexpected startup command: %#v", msg)
			}
		})
	}
}
