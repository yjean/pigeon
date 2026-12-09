package tui

import (
	"bufio"
	"errors"
	"fmt"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/yoann/pigeon/internal/config"
)

// Palette is the set of colors every style is built from. Backgrounds are
// never painted (except selection and badges) so a transparent terminal
// stays so. A theme file sets any subset of it; the rest keeps the default.
type Palette struct {
	Text        string // body text
	TextMuted   string // secondary text: snippets, headers
	TextDim     string // dates, hints
	TextFaint   string // the least important text
	Border      string // inactive pane border, rules
	BorderFocus string // focused pane border, selection bar, badges
	Selection   string // selected row background
	Cursor      string // text cursor in the editor
	BadgeText   string // text on a colored badge or mode pill
	Primary     string // names, keys, unread, NORMAL mode
	Secondary   string // titles, my own messages, READ mode
	Success     string // ok, marks, INSERT mode
	Warning     string // warnings, stars
	Attention   string // unread counts, busy, SEARCH mode
	Error       string // errors
}

// defaultPalette is Catppuccin Mocha, https://catppuccin.com/palette, with
// roles following its style guide and LazyVim's lualine modes.
var defaultPalette = Palette{
	Text:        "#cdd6f4", // text
	TextMuted:   "#a6adc8", // subtext0
	TextDim:     "#7f849c", // overlay1
	TextFaint:   "#6c7086", // overlay0
	Border:      "#45475a", // surface1
	BorderFocus: "#b4befe", // lavender
	Selection:   "#313244", // surface0
	Cursor:      "#f5e0dc", // rosewater
	BadgeText:   "#11111b", // crust
	Primary:     "#89b4fa", // blue
	Secondary:   "#cba6f7", // mauve
	Success:     "#a6e3a1", // green
	Warning:     "#f9e2af", // yellow
	Attention:   "#fab387", // peach
	Error:       "#f38ba8", // red
}

// Roles. They are reassigned by applyPalette, so read them at render time
// rather than copying them into long-lived values.
var (
	cText, cTextDim, cTextFaint color.Color

	cBorder       color.Color // inactive pane border, rules
	cBorderActive color.Color // focused pane border
	cSelBg        color.Color // selected row (cursorline)
	cSelBar       color.Color
	cPrimary      color.Color // links, directories
	cSecondary    color.Color
	cUnread       color.Color
	cCount        color.Color // unread counts
	cStar         color.Color
	cMark         color.Color // conversations selected with x
	cMe           color.Color // my own messages in a conversation
	cOK           color.Color
	cWarn         color.Color
	cBusy         color.Color
	cErr          color.Color
	cInsert       color.Color // compose: INSERT mode, like nvim
	cCursor       color.Color

	sBase, sBold, sMuted, sDim, sFaint, sRule, sDate, sTitle, sName, sMe, sKey lipgloss.Style
	sNormal, sRead, sInsert, sSearch, sBadge                                  lipgloss.Style
)

func init() { applyPalette(defaultPalette) }

// applyPalette rebuilds every role and style from p. Call it on the UI
// goroutine only (or before the program starts).
func applyPalette(p Palette) {
	c := lipgloss.Color
	text, muted, dim, faint := c(p.Text), c(p.TextMuted), c(p.TextDim), c(p.TextFaint)
	focus, badgeText := c(p.BorderFocus), c(p.BadgeText)
	primary, secondary := c(p.Primary), c(p.Secondary)
	success, warning, attention, errc := c(p.Success), c(p.Warning), c(p.Attention), c(p.Error)

	cText, cTextDim, cTextFaint = text, dim, faint
	cBorder = c(p.Border)
	cBorderActive = focus
	cSelBg = c(p.Selection)
	cSelBar = focus
	cPrimary, cSecondary = primary, secondary
	cUnread = primary
	cCount = attention
	cStar = warning
	cMark = success
	cMe = secondary
	cOK = success
	cWarn = warning
	cBusy = attention
	cErr = errc
	cInsert = success
	cCursor = c(p.Cursor)

	pill := func(bg color.Color) lipgloss.Style {
		return lipgloss.NewStyle().Foreground(badgeText).Background(bg).Bold(true)
	}
	sBase = lipgloss.NewStyle().Foreground(text)
	sBold = lipgloss.NewStyle().Foreground(text).Bold(true)
	sMuted = lipgloss.NewStyle().Foreground(muted)
	sDim = lipgloss.NewStyle().Foreground(dim)
	sFaint = lipgloss.NewStyle().Foreground(faint)
	sRule = lipgloss.NewStyle().Foreground(cBorder)
	sDate = lipgloss.NewStyle().Foreground(dim).Italic(true)
	sTitle = lipgloss.NewStyle().Foreground(secondary).Bold(true)
	sName = lipgloss.NewStyle().Foreground(primary).Bold(true)
	sMe = lipgloss.NewStyle().Foreground(cMe).Bold(true)
	sKey = lipgloss.NewStyle().Foreground(primary)
	sNormal = pill(primary)
	sRead = pill(secondary)
	sInsert = pill(success)
	sSearch = pill(attention) // like lualine command mode
	sBadge = pill(focus)
}

func fg(c color.Color) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(c)
}

// themePath is the optional theme file: ~/.config/pigeon/theme.toml.
func themePath() (string, error) {
	dir, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "theme.toml"), nil
}

// loadTheme returns the default palette overlaid with the theme file, if
// there is one. A missing file is not an error.
func loadTheme() (Palette, error) {
	p := defaultPalette
	path, err := themePath()
	if err != nil {
		return p, err
	}
	f, err := os.Open(path) // follows a symlink, e.g. to a generated theme
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	defer f.Close()
	if err := parseTheme(f, &p); err != nil {
		return defaultPalette, fmt.Errorf("%s: %w", path, err)
	}
	return p, nil
}

var (
	themeLine = regexp.MustCompile(`^([a-z_]+)\s*=\s*"([^"]*)"\s*(#.*)?$`)
	hexColor  = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
)

// parseTheme reads flat `key = "#rrggbb"` lines (a subset of TOML) into p.
// Comments, blank lines and section headers are skipped; unknown keys are
// ignored so a theme can carry keys meant for a newer pigeon.
func parseTheme(r io.Reader, p *Palette) error {
	fields := map[string]*string{
		"text": &p.Text, "text_muted": &p.TextMuted, "text_dim": &p.TextDim, "text_faint": &p.TextFaint,
		"border": &p.Border, "border_focus": &p.BorderFocus, "selection": &p.Selection,
		"cursor": &p.Cursor, "badge_text": &p.BadgeText,
		"primary": &p.Primary, "secondary": &p.Secondary, "success": &p.Success,
		"warning": &p.Warning, "attention": &p.Attention, "error": &p.Error,
	}
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' || line[0] == '[' {
			continue
		}
		m := themeLine.FindStringSubmatch(line)
		if m == nil {
			return fmt.Errorf("line %d: expected key = \"#rrggbb\"", n)
		}
		dst, ok := fields[m[1]]
		if !ok {
			continue
		}
		if !hexColor.MatchString(m[2]) {
			return fmt.Errorf("line %d: %s: %q is not a #rrggbb color", n, m[1], m[2])
		}
		*dst = m[2]
	}
	return sc.Err()
}
