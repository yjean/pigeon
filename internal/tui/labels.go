package tui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yoann/pigeon/internal/gmail"
)

// labelCountTTL is how long a label's unread count is trusted before the
// picker asks Gmail again (one quota unit per label).
const labelCountTTL = time.Minute

// labelPicker is the "go to label" overlay (gl): a fuzzy filter over the
// account's labels, recently opened ones first.
type labelPicker struct {
	acct    int
	input   textinput.Model
	all     []labelItem
	shown   []labelItem
	sel     int
	recents []string
	loading bool
}

type labelItem struct {
	id, name string // name is the full path for user labels, "Inbox" for INBOX
	system   bool
}

type (
	labelsMsg struct {
		acct   int
		labels []gmail.Label
		err    error
	}
	labelCountMsg struct {
		acct, n int
		id      string
		err     error
	}
)

// systemLabels are the system labels worth jumping to, in display order.
// UNREAD (U does that), CHAT and unknown ones are left out.
var systemLabels = []labelItem{
	{id: "INBOX", name: "Inbox"},
	{id: "STARRED", name: "Starred"},
	{id: "IMPORTANT", name: "Important"},
	{id: "SENT", name: "Sent"},
	{id: "DRAFT", name: "Drafts"},
	{id: "", name: "All mail"},
	{id: "CATEGORY_PERSONAL", name: "Categories/Primary"},
	{id: "CATEGORY_SOCIAL", name: "Categories/Social"},
	{id: "CATEGORY_PROMOTIONS", name: "Categories/Promotions"},
	{id: "CATEGORY_UPDATES", name: "Categories/Updates"},
	{id: "CATEGORY_FORUMS", name: "Categories/Forums"},
	{id: "SPAM", name: "Spam"},
	{id: "TRASH", name: "Trash"},
}

// labelItems turns Gmail's labels into picker rows: user labels sorted by
// path, then the system labels. Hidden user labels are left out.
func labelItems(labels []gmail.Label) []labelItem {
	var user []labelItem
	for _, l := range labels {
		if l.Type == "user" && l.Visibility != "labelHide" {
			user = append(user, labelItem{id: l.ID, name: l.Name})
		}
	}
	slices.SortFunc(user, func(x, y labelItem) int { return cmp.Compare(strings.ToLower(x.name), strings.ToLower(y.name)) })
	out := user
	for _, s := range systemLabels {
		s.system = true
		out = append(out, s)
	}
	return out
}

// rankLabels filters items by query (fuzzy, case-insensitive, spaces ignored)
// and orders them best match first. With no query, recently opened labels
// come first, then the items in their given order.
func rankLabels(items []labelItem, query string, recents []string) []labelItem {
	recent := func(id string) int {
		if i := slices.Index(recents, id); i >= 0 {
			return i
		}
		return len(recents)
	}
	q := strings.ToLower(strings.ReplaceAll(query, " ", ""))
	type scored struct {
		labelItem
		score, order int
	}
	var out []scored
	for i, it := range items {
		s, ok := fuzzyScore(strings.ToLower(it.name), q)
		if !ok {
			continue
		}
		out = append(out, scored{it, s, i})
	}
	slices.SortStableFunc(out, func(x, y scored) int {
		if q == "" {
			return cmp.Or(cmp.Compare(recent(x.id), recent(y.id)), cmp.Compare(x.order, y.order))
		}
		return cmp.Or(cmp.Compare(y.score, x.score), cmp.Compare(recent(x.id), recent(y.id)),
			cmp.Compare(len(x.name), len(y.name)), cmp.Compare(x.order, y.order))
	})
	res := make([]labelItem, len(out))
	for i, s := range out {
		res[i] = s.labelItem
	}
	return res
}

// fuzzyScore matches q as a subsequence of s, rewarding runs of consecutive
// characters and matches at the start of a path segment or word. It tries
// every start position for the first character and keeps the best score.
func fuzzyScore(s, q string) (int, bool) {
	if q == "" {
		return 0, true
	}
	sr, qr := []rune(s), []rune(q)
	best, found := 0, false
	for start := range sr {
		if sr[start] != qr[0] {
			continue
		}
		score, prev, qi := 0, -2, 0
		for i := start; i < len(sr) && qi < len(qr); i++ {
			if sr[i] != qr[qi] {
				continue
			}
			score++
			if i == prev+1 {
				score += 5
			}
			if i == 0 || strings.ContainsRune("/ -_.", sr[i-1]) {
				score += 8
			}
			prev, qi = i, qi+1
		}
		if qi == len(qr) && (!found || score > best) {
			best, found = score, true
		}
	}
	return best, found
}

// openLabels opens the label picker on the cached labels and refreshes them.
func (m *Model) openLabels() tea.Cmd {
	a := m.acct()
	ti := textinput.New()
	ti.Prompt = "> "
	ti.CharLimit = 0
	ti.Placeholder = "type to filter labels"
	st := textinput.DefaultDarkStyles()
	st.Focused.Text, st.Focused.Placeholder, st.Focused.Prompt = sBase, sFaint, sKey
	st.Cursor.Color = cCursor
	ti.SetStyles(st)
	cached := a.store.CachedLabels()
	p := &labelPicker{acct: m.cur, input: ti, recents: a.store.RecentLabels(), loading: cached == nil}
	p.setLabels(labelItems(cached))
	m.labels, m.picker, m.help = p, nil, false
	idx, s := m.cur, a.store
	return tea.Batch(p.input.Focus(), m.fetchLabelCounts(), func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		l, err := s.Labels(ctx)
		return labelsMsg{acct: idx, labels: l, err: err}
	})
}

// setLabels replaces the label list, keeping the query and the selected label.
func (p *labelPicker) setLabels(items []labelItem) {
	p.all = items
	p.refilter(true)
}

func (p *labelPicker) refilter(keepSel bool) {
	var selID *string
	if keepSel && p.sel < len(p.shown) {
		selID = &p.shown[p.sel].id
	}
	p.shown = rankLabels(p.all, p.input.Value(), p.recents)
	p.sel = 0
	if selID != nil {
		if i := slices.IndexFunc(p.shown, func(it labelItem) bool { return it.id == *selID }); i >= 0 {
			p.sel = i
		}
	}
}

func (m *Model) onLabels(msg labelsMsg) tea.Cmd {
	p := m.labels
	if p == nil || p.acct != msg.acct {
		return nil
	}
	p.loading = false
	if msg.err != nil {
		if p.all == nil || len(p.all) == len(systemLabels) {
			return m.flashMsg("Labels: "+msg.err.Error(), true)
		}
		return nil // the cached list will do
	}
	p.setLabels(labelItems(msg.labels))
	return m.fetchLabelCounts()
}

func (m *Model) labelsKey(msg tea.KeyPressMsg) tea.Cmd {
	p := m.labels
	switch msg.String() {
	case "esc", "ctrl+c":
		m.labels = nil
		return nil
	case "enter":
		if p.sel >= len(p.shown) {
			return nil
		}
		it := p.shown[p.sel]
		m.labels = nil
		return m.goToLabel(it)
	case "down", "ctrl+n", "ctrl+j", "tab":
		p.sel = min(p.sel+1, len(p.shown)-1)
	case "up", "ctrl+p", "ctrl+k", "shift+tab":
		p.sel = max(p.sel-1, 0)
	default:
		before := p.input.Value()
		var cmd tea.Cmd
		p.input, cmd = p.input.Update(msg)
		if p.input.Value() != before {
			p.refilter(false)
		}
		return tea.Batch(cmd, m.fetchLabelCounts())
	}
	return m.fetchLabelCounts()
}

// goToLabel shows the label as the current mailbox.
func (m *Model) goToLabel(it labelItem) tea.Cmd {
	a := m.acct()
	a.store.TouchLabel(it.id)
	box := mailbox{name: it.name, label: it.id}
	for _, b := range mailboxes { // same value as gi, gs…: the inbox is compared by value
		if b.label == it.id {
			box = b
		}
	}
	return m.switchMailbox(box)
}

// labelRows is how many labels the picker shows, and the first one shown.
func (m *Model) labelRows() (rows, top int) {
	_, _, readerH := m.layout()
	p := m.labels
	rows = max(readerH-2-4, 1) // borders, title, input, rule, footer
	top = clamp(p.sel-rows/2, 0, max(len(p.shown)-rows, 0))
	return rows, top
}

// fetchLabelCounts asks Gmail for the unread counts of the labels on screen
// that are unknown or stale.
func (m *Model) fetchLabelCounts() tea.Cmd {
	p := m.labels
	if p == nil {
		return nil
	}
	a := m.accts[p.acct]
	if a.labelCounts == nil {
		a.labelCounts = map[string]labelCount{}
	}
	rows, top := m.labelRows()
	var cmds []tea.Cmd
	for i := top; i < len(p.shown) && i < top+rows; i++ {
		id := p.shown[i].id
		c, ok := a.labelCounts[id]
		if id == "" || c.fetching || ok && time.Since(c.at) < labelCountTTL {
			continue
		}
		c.fetching = true
		a.labelCounts[id] = c
		idx, st := p.acct, a.store
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			n, err := st.LabelUnread(ctx, id)
			return labelCountMsg{acct: idx, id: id, n: n, err: err}
		})
	}
	return tea.Batch(cmds...)
}

type labelCount struct {
	n        int
	at       time.Time
	known    bool
	fetching bool
}

func (m *Model) onLabelCount(msg labelCountMsg) {
	a := m.accts[msg.acct]
	c := a.labelCounts[msg.id]
	c.fetching = false
	if msg.err == nil {
		c.n, c.at, c.known = msg.n, time.Now(), true
	}
	a.labelCounts[msg.id] = c
}

// renderLabels draws the label picker in the reader pane.
func (m *Model) renderLabels(w, h int) string {
	p := m.labels
	a := m.accts[p.acct]
	iw, ih := w-2, h-2
	p.input.SetWidth(max(iw-6, 10))
	lines := []string{" " + sTitle.Render("Go to label") + sDim.Render(fmt.Sprintf("  ·  %d", len(p.shown))),
		" " + p.input.View(), sRule.Render(" " + strings.Repeat("─", iw-2))}
	rows, top := m.labelRows()
	switch {
	case p.loading && len(p.all) == len(systemLabels):
		lines = append(lines, sDim.Render(" Loading labels…"))
	case len(p.shown) == 0:
		lines = append(lines, sDim.Render(" No label matches."))
	}
	for i := top; i < len(p.shown) && i < top+rows; i++ {
		it := p.shown[i]
		selected := i == p.sel
		st := func(s lipgloss.Style) lipgloss.Style {
			if selected {
				return s.Background(cSelBg)
			}
			return s
		}
		bar := st(sBase).Render(" ")
		if selected {
			bar = st(fg(cSelBar)).Render("▌")
		}
		count := ""
		if c := a.labelCounts[it.id]; c.known && c.n > 0 {
			count = fmt.Sprint(c.n)
		}
		nameW := max(iw-3-ansiWidth(count)-2, 10)
		name := truncate(it.name, nameW)
		parent, leaf := "", name
		if j := strings.LastIndex(name, "/"); j >= 0 {
			parent, leaf = name[:j+1], name[j+1:]
		}
		line := bar + st(sBase).Render(" ") + st(sDim).Render(parent) + st(sBold).Render(leaf)
		line += st(sBase).Render(strings.Repeat(" ", max(iw-1-ansiWidth(line)-ansiWidth(count), 1))) + st(fg(cCount)).Render(count)
		lines = append(lines, line)
	}
	for len(lines) < ih-1 {
		lines = append(lines, "")
	}
	lines = append(lines, sDim.Render(" enter open · ↑↓ ctrl+n/p move · esc close"))
	return paneColor(lines, w, h, cBorderActive)
}
