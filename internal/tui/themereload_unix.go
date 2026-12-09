//go:build !windows

package tui

import (
	"os"
	"os/signal"
	"syscall"

	tea "charm.land/bubbletea/v2"
)

// watchThemeReload makes the program reload the theme file on SIGUSR1, which
// a theme generator sends after rewriting it: `pkill -USR1 -x pigeon`.
func watchThemeReload(p *tea.Program) (stop func()) {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGUSR1)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-sig:
				p.Send(themeReloadMsg{})
			case <-done:
				return
			}
		}
	}()
	return func() { signal.Stop(sig); close(done) }
}
