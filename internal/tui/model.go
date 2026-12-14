// Package tui is pigeon's terminal UI: an account rail, the thread list on
// top and the open conversation below (slk-style).
package tui

import (
	"context"
	"slices"
	"strconv"
	"time"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/yoann/pigeon/internal/config"
	"github.com/yoann/pigeon/internal/gmail"
	"github.com/yoann/pigeon/internal/store"
)

type mailbox struct {
	name, label string
	search      bool // label is "q:<gmail query>"
}

var (
	inbox     = mailbox{name: "Inbox", label: "INBOX"}
	mailboxes = map[string]mailbox{
		"i": inbox,
		"s": {name: "Starred", label: "STARRED"},
		"t": {name: "Sent", label: "SENT"},
		"d": {name: "Drafts", label: "DRAFT"},
		"a": {name: "All mail", label: ""},
	}
)

const (
	pollEvery    = 10 * time.Second      // cheap Gmail history check, per account
	syncEvery    = 5 * time.Minute       // full re-list as a safety net
	harvestDelay = 3 * time.Second       // let the first sync go first
	openDebounce = 40 * time.Millisecond // don't fetch every thread while holding j
)

type focus int

const (
	focusList focus = iota
	focusReader
)

type account struct {
	store    *store.Account
	badge    string
	box      mailbox
	prevBox  mailbox // where esc leaves a search
	threads  []gmail.Summary
	sel, top int
	loaded   bool
	syncing  map[string]bool      // by label
	hidden   map[string]time.Time // optimistically removed thread IDs
	marked   map[string]bool      // thread IDs marked with x for a batch action

	inboxUnread int // true unread inbox count from Gmail (-1 = unknown)

	labelCounts map[string]labelCount // unread conversations by label ID (gl picker)

	unreadOnly map[string]bool // by label: show unread threads only (U)
	keep       map[string]bool // read during this unread-only session: stay listed until refresh
	err        error
	lastSync   time.Time
}

// view is the store view backing the list: the mailbox, unread-only or not.
func (a *account) view() string {
	if !a.unreadOnly[a.box.label] {
		return a.box.label
	}
	if a.box.label == "" {
		return "UNREAD"
	}
	return a.box.label + "+UNREAD"
}

// keepRead keeps a thread read during an unread-only session in the list,
// so it does not vanish under the cursor (like Gmail until you refresh).
func (a *account) keepRead(id string) {
	if a.unreadOnly[a.box.label] {
		a.keep[id] = true
	}
}

// setUnread flips a thread's unread flag and keeps the inbox count in step.
func (a *account) setUnread(s *gmail.Summary, unread bool) {
	if s.Unread == unread {
		return
	}
	s.Unread = unread
	if a.box == inbox && a.inboxUnread >= 0 {
		if unread {
			a.inboxUnread++
		} else {
			a.inboxUnread = max(a.inboxUnread-1, 0)
		}
	}
}

func (a *account) selected() *gmail.Summary {
	if a.sel < 0 || a.sel >= len(a.threads) {
		return nil
	}
	return &a.threads[a.sel]
}

func (a *account) unread() int {
	n := 0
	for _, t := range a.threads {
		if t.Unread {
			n++
		}
	}
	return n
}

// Model is the Bubble Tea model.
type Model struct {
	accts []*account
	cur   int
	focus focus

	reader      viewport.Model
	openID      string
	openThread  *gmail.Thread
	openSeq     int
	openErr     error
	threadCache map[string]*gmail.Thread // "email|threadID"

	msgThread string          // thread the message state below belongs to
	msgSel    string          // focused message ID
	expanded  map[string]bool // message IDs shown in full
	known     map[string]bool // message IDs already given their default
	msgSpans  []span          // reader lines of each message, by index

	composer *composer
	lastUndo *undoable

	picker    *picker          // links & attachments (o), nil when closed
	labels    *labelPicker     // go to label (gl), nil when closed
	search    *textinput.Model // "/" prompt, nil when closed
	lastQuery string

	flash    string // transient status message
	flashErr bool

	confirmQuit bool // q pressed: q or y quits, any other key cancels
	flashSeq    int

	w, h     int
	pendingG bool
	help     bool

	themeErr error // the theme file failed to load at startup
}

type (
	listMsg struct {
		acct    int
		view    string
		threads []gmail.Summary
		unread  int
		err     error
	}
	threadMsg struct {
		acct   int
		id     string
		thread *gmail.Thread
		err    error
	}
	openTick    struct{ seq int }
	syncTick    struct{}
	pollTick    struct{}
	harvestTick struct{}
	// themeReloadMsg asks to reread the theme file (SIGUSR1).
	themeReloadMsg struct{}
	pollMsg        struct {
		acct    int
		changed bool
	}
)

// Run starts the TUI.
func Run(accounts []config.Account) error {
	m := &Model{threadCache: map[string]*gmail.Thread{}, reader: viewport.New()}
	badges := config.Badges(accounts)
	for i, a := range accounts {
		st, err := store.Open(a.Email)
		if err != nil {
			return err
		}
		ac := &account{store: st, badge: badges[i], box: inbox, syncing: map[string]bool{}, hidden: map[string]time.Time{}, marked: map[string]bool{},
			unreadOnly: map[string]bool{"INBOX": true}, keep: map[string]bool{}, inboxUnread: -1}
		ac.threads = st.CachedList(ac.view()) // instant first paint from disk
		ac.loaded = ac.threads != nil
		m.accts = append(m.accts, ac)
	}
	pal, err := loadTheme()
	applyPalette(pal)
	m.themeErr = err
	p := tea.NewProgram(m)
	defer watchThemeReload(p)()
	_, err = p.Run()
	return err
}

func (m *Model) acct() *account { return m.accts[m.cur] }

func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.selectionChanged(), tea.Tick(syncEvery, func(time.Time) tea.Msg { return syncTick{} }),
		m.poll(), tea.Tick(pollEvery, func(time.Time) tea.Msg { return pollTick{} }),
		tea.Tick(harvestDelay, func(time.Time) tea.Msg { return harvestTick{} })}
	for i := range m.accts {
		cmds = append(cmds, m.sync(i))
	}
	if m.themeErr != nil {
		cmds = append(cmds, m.flashMsg("Theme: "+m.themeErr.Error(), true))
	}
	return tea.Batch(cmds...)
}

func (m *Model) sync(i int) tea.Cmd {
	a := m.accts[i]
	view := a.view()
	if a.syncing[view] {
		return nil
	}
	a.syncing[view] = true
	st := a.store
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		list, err := st.SyncList(ctx, view)
		unread, uerr := st.InboxUnread(ctx)
		if uerr != nil {
			unread = -1
		}
		return listMsg{acct: i, view: view, threads: list, unread: unread, err: err}
	}
}

// selectionChanged shows the selected thread in the reader, loading it if needed.
func (m *Model) selectionChanged() tea.Cmd {
	m.picker = nil
	a := m.acct()
	s := a.selected()
	if s == nil {
		m.openID, m.openThread, m.openErr = "", nil, nil
		m.refreshReader(true)
		return nil
	}
	if s.ID == m.openID && m.openThread != nil && m.openThread.HistoryID == s.HistoryID {
		return nil
	}
	if s.ID != m.openID {
		m.openID, m.openThread, m.openErr = s.ID, nil, nil
	}
	if t, ok := m.threadCache[a.store.Email+"|"+s.ID]; ok && t.HistoryID == s.HistoryID {
		m.openThread = t
		m.refreshReader(true)
		return m.prefetch(m.cur, a.sel+1, 2)
	}
	m.refreshReader(true)
	m.openSeq++
	seq := m.openSeq
	return tea.Tick(openDebounce, func(time.Time) tea.Msg { return openTick{seq} })
}

func (m *Model) loadThread() tea.Cmd {
	a := m.acct()
	s := a.selected()
	if s == nil || s.ID != m.openID {
		return nil
	}
	idx, id, hist, st := m.cur, s.ID, s.HistoryID, a.store
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		t, err := st.Thread(ctx, id, hist)
		return threadMsg{acct: idx, id: id, thread: t, err: err}
	}
}

// prefetch loads up to n threads starting at index from into the cache, so
// opening them is instant. Already-cached threads cost one disk read at most.
func (m *Model) prefetch(acctIdx, from, n int) tea.Cmd {
	a := m.accts[acctIdx]
	var cmds []tea.Cmd
	for i := max(from, 0); i < len(a.threads) && i < from+n; i++ {
		s := a.threads[i]
		if t, ok := m.threadCache[a.store.Email+"|"+s.ID]; ok && t.HistoryID == s.HistoryID {
			continue
		}
		id, hist, st := s.ID, s.HistoryID, a.store
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			t, err := st.Thread(ctx, id, hist)
			if err != nil {
				return nil // best effort
			}
			return threadMsg{acct: acctIdx, id: id, thread: t}
		})
	}
	return tea.Batch(cmds...)
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.refreshReader(false)
		m.sizeComposer()

	case themeReloadMsg:
		pal, err := loadTheme()
		if err != nil {
			// Keep the colors on screen rather than falling back mid-session.
			return m, m.flashMsg("Theme: "+err.Error(), true)
		}
		applyPalette(pal)
		m.refreshReader(false) // the reader caches rendered text
		if m.composer != nil {
			m.composer.restyle()
		}

	case tea.KeyPressMsg:
		if m.composer != nil {
			return m, m.composeKey(msg)
		}
		if m.search != nil {
			return m, m.searchKey(msg)
		}
		if m.labels != nil {
			return m, m.labelsKey(msg)
		}
		if m.picker != nil {
			return m, m.pickerKey(msg.String())
		}
		return m, m.onKey(msg.String())

	case savedMsg:
		return m, m.onSaved(msg)

	case labelsMsg:
		return m, m.onLabels(msg)

	case labelCountMsg:
		m.onLabelCount(msg)

	case htmlOpenedMsg:
		return m, m.onHTMLOpened(msg)

	case sentMsg:
		return m, m.onSent(msg)

	case editorMsg:
		return m, m.onEditorDone(msg)

	case clearFlash:
		if msg.seq == m.flashSeq {
			m.flash = ""
		}

	case listMsg:
		a := m.accts[msg.acct]
		delete(a.syncing, msg.view)
		if msg.err != nil {
			a.err = msg.err
			return m, nil
		}
		a.err, a.lastSync = nil, time.Now()
		if msg.unread >= 0 {
			a.inboxUnread = msg.unread
		}
		if msg.view != a.view() {
			return m, nil // user switched mailbox meanwhile
		}
		var selID string
		if s := a.selected(); s != nil {
			selID = s.ID
		}
		a.threads, a.loaded = a.withKept(a.visible(msg.threads)), true
		if i := slices.IndexFunc(a.threads, func(s gmail.Summary) bool { return s.ID == selID }); i >= 0 {
			a.sel = i
		}
		a.sel = clamp(a.sel, 0, len(a.threads)-1)
		prefetch := m.prefetch(msg.acct, 0, 5)
		if msg.acct == m.cur {
			return m, tea.Batch(m.selectionChanged(), prefetch)
		}
		return m, prefetch

	case openTick:
		if msg.seq == m.openSeq {
			return m, m.loadThread()
		}

	case threadMsg:
		if msg.err != nil {
			if msg.acct == m.cur && msg.id == m.openID {
				m.openErr = msg.err
				m.refreshReader(true)
			}
			return m, nil
		}
		m.threadCache[m.accts[msg.acct].store.Email+"|"+msg.id] = msg.thread
		if msg.acct == m.cur && msg.id == m.openID &&
			(m.openThread == nil || m.openThread.HistoryID != msg.thread.HistoryID) { // don't reset scroll on prefetch dupes
			m.openThread = msg.thread
			m.refreshReader(true)
			return m, m.prefetch(m.cur, m.acct().sel+1, 2)
		}

	case actionMsg:
		return m, m.onAction(msg)

	case pollTick:
		return m, tea.Batch(m.poll(), tea.Tick(pollEvery, func(time.Time) tea.Msg { return pollTick{} }))

	case harvestTick: // learn addresses from Sent mail, in the background
		cmds := make([]tea.Cmd, len(m.accts))
		for i, a := range m.accts {
			st := a.store
			cmds[i] = func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
				defer cancel()
				_ = st.HarvestContacts(ctx) // best effort; autocomplete still learns from synced mail
				return nil
			}
		}
		return m, tea.Batch(cmds...)

	case tea.FocusMsg: // back to the terminal: check right away
		return m, m.poll()

	case pollMsg:
		if msg.changed {
			return m, m.sync(msg.acct)
		}

	case syncTick:
		cmds := []tea.Cmd{tea.Tick(syncEvery, func(time.Time) tea.Msg { return syncTick{} })}
		for i := range m.accts {
			cmds = append(cmds, m.sync(i))
		}
		return m, tea.Batch(cmds...)

	default:
		if m.composer != nil { // cursor blink, paste, …
			return m, m.composer.update(msg)
		}
		if m.search != nil {
			var cmd tea.Cmd
			*m.search, cmd = m.search.Update(msg)
			return m, cmd
		}
		if m.labels != nil {
			var cmd tea.Cmd
			m.labels.input, cmd = m.labels.input.Update(msg)
			return m, cmd
		}
	}
	return m, nil
}

func (m *Model) onKey(key string) tea.Cmd {
	a := m.acct()
	if m.help {
		if key == "?" || key == "esc" || key == "q" {
			m.help = false
		}
		return nil
	}
	if m.confirmQuit {
		m.confirmQuit = false
		if key == "q" || key == "y" {
			return tea.Quit
		}
		return nil
	}
	if m.pendingG {
		m.pendingG = false
		if key == "g" {
			if m.focus == focusReader {
				m.focusEnd(false)
				return nil
			}
			return m.moveTo(0)
		}
		if box, ok := mailboxes[key]; ok {
			return m.switchMailbox(box)
		}
		if key == "l" {
			return m.openLabels()
		}
		return nil
	}

	// Global keys.
	switch key {
	case "ctrl+c":
		return tea.Quit
	case "?":
		m.help = true
		return nil
	case "tab":
		if m.focus == focusList {
			return m.openReader()
		}
		m.focus = focusList
		return nil
	case "[":
		return m.switchAccount((m.cur - 1 + len(m.accts)) % len(m.accts))
	case "]":
		return m.switchAccount((m.cur + 1) % len(m.accts))
	case "ctrl+r":
		clear(a.keep) // a manual refresh drops threads read meanwhile, like Gmail
		return m.sync(m.cur)
	case "U":
		return m.toggleUnread()
	case "/":
		return m.startSearch()
	case "o":
		return m.openPicker()
	case "O": // with remote images: the everyday view; o offers the blocked one
		return m.openHTML(true)
	case "c", "r", "a", "f":
		return m.startCompose(key)
	case "e":
		return m.act("archive")
	case "#":
		return m.act("trash")
	case "s":
		return m.act("star")
	case "u":
		return m.act("unread")
	case "z":
		return m.undo()
	case "x":
		return m.toggleMark()
	case "g":
		m.pendingG = true
		return nil
	case "J":
		return m.moveTo(a.sel + 1)
	case "K":
		return m.moveTo(a.sel - 1)
	case "ctrl+d":
		m.reader.HalfPageDown()
		m.followScroll()
		return nil
	case "ctrl+u":
		m.reader.HalfPageUp()
		m.followScroll()
		return nil
	case "space", "pgdown":
		m.reader.PageDown()
		m.followScroll()
		return nil
	case "pgup":
		m.reader.PageUp()
		m.followScroll()
		return nil
	}
	if n, err := strconv.Atoi(key); err == nil && n >= 1 && n <= len(m.accts) {
		return m.switchAccount(n - 1)
	}

	if m.focus == focusReader {
		switch key {
		case "j", "down":
			m.moveMsg(1)
		case "k", "up":
			m.moveMsg(-1)
		case "enter", "l", "right":
			m.toggleMsg()
		case "E":
			m.toggleAllMsgs()
		case "G":
			m.focusEnd(true)
		case "esc", "h", "q", "left":
			m.focus = focusList
		}
		return nil
	}

	switch key {
	case "esc":
		if len(a.marked) > 0 {
			clear(a.marked)
			return nil
		}
		if a.box.search {
			return m.exitSearch()
		}
	case "q":
		m.confirmQuit = true
		return nil
	case "j", "down":
		return m.moveTo(a.sel + 1)
	case "k", "up":
		return m.moveTo(a.sel - 1)
	case "G":
		return m.moveTo(len(a.threads) - 1)
	case "enter", "l", "right":
		return m.openReader()
	}
	return nil
}

func (m *Model) moveTo(i int) tea.Cmd {
	a := m.acct()
	a.sel = clamp(i, 0, len(a.threads)-1)
	return m.selectionChanged()
}

// openReader focuses the conversation and marks it read.
func (m *Model) openReader() tea.Cmd {
	a := m.acct()
	s := a.selected()
	if s == nil {
		return nil
	}
	m.focus = focusReader
	if !s.Unread {
		return nil
	}
	a.setUnread(s, false)
	id, st := s.ID, a.store
	a.keepRead(id)
	st.SaveCachedList(a.view(), a.threads)
	return m.background(m.cur, func(ctx context.Context) error { return st.Modify(ctx, id, nil, []string{"UNREAD"}) })
}

func (m *Model) switchAccount(i int) tea.Cmd {
	if i == m.cur {
		return nil
	}
	m.cur, m.focus = i, focusList
	return tea.Batch(m.selectionChanged(), m.sync(i))
}

func (m *Model) switchMailbox(box mailbox) tea.Cmd {
	a := m.acct()
	if a.box == box {
		return nil
	}
	a.box = box
	return m.reloadView()
}

// toggleUnread switches the current mailbox between unread-only and everything.
func (m *Model) toggleUnread() tea.Cmd {
	a := m.acct()
	a.unreadOnly[a.box.label] = !a.unreadOnly[a.box.label]
	text := "Showing all conversations"
	if a.unreadOnly[a.box.label] {
		text = "Showing unread only"
	}
	return tea.Batch(m.reloadView(), m.flashMsg(text, false))
}

// reloadView shows the current view from cache, then syncs it.
func (m *Model) reloadView() tea.Cmd {
	a := m.acct()
	a.sel, a.top, m.focus = 0, 0, focusList
	clear(a.keep)
	clear(a.marked)
	a.threads = a.store.CachedList(a.view())
	a.loaded = a.threads != nil
	return tea.Batch(m.selectionChanged(), m.sync(m.cur))
}

// withKept merges threads read during this unread-only session back into a
// freshly synced list, newest first.
func (a *account) withKept(list []gmail.Summary) []gmail.Summary {
	if len(a.keep) == 0 || !a.unreadOnly[a.box.label] {
		return list
	}
	have := map[string]bool{}
	for _, s := range list {
		have[s.ID] = true
	}
	for _, s := range a.threads {
		if a.keep[s.ID] && !have[s.ID] {
			list = append(list, s)
		}
	}
	slices.SortStableFunc(list, func(x, y gmail.Summary) int { return y.Date.Compare(x.Date) })
	return list
}

func clamp(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	return max(lo, min(v, hi))
}

// poll asks Gmail, for every account, whether anything changed since the last
// poll; changed accounts get their current view re-synced.
func (m *Model) poll() tea.Cmd {
	cmds := make([]tea.Cmd, len(m.accts))
	for i, a := range m.accts {
		st := a.store
		cmds[i] = func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			changed, err := st.Changed(ctx)
			return pollMsg{acct: i, changed: changed && err == nil}
		}
	}
	return tea.Batch(cmds...)
}
