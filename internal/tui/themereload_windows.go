//go:build windows

package tui

import tea "charm.land/bubbletea/v2"

// watchThemeReload is a no-op on Windows, which has no SIGUSR1: the theme
// file is read at startup only.
func watchThemeReload(*tea.Program) (stop func()) { return func() {} }
