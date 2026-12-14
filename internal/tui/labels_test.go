package tui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yoann/pigeon/internal/gmail"
	"github.com/yoann/pigeon/internal/store"
)

func names(items []labelItem) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.name)
	}
	return out
}

func TestLabelItemsSkipsHiddenAndPutsSystemLast(t *testing.T) {
	items := labelItems([]gmail.Label{
		{ID: "L2", Name: "perso", Type: "user"},
		{ID: "L1", Name: "Clients/Acme", Type: "user"},
		{ID: "L3", Name: "Old", Type: "user", Visibility: "labelHide"},
		{ID: "UNREAD", Name: "UNREAD", Type: "system"},
	})
	got := names(items)
	if !slices.Equal(got[:2], []string{"Clients/Acme", "perso"}) || slices.Contains(got, "Old") ||
		slices.Contains(got, "UNREAD") || got[2] != "Inbox" || len(got) != 2+len(systemLabels) {
		t.Fatalf("items = %v", got)
	}
}

func TestRankLabels(t *testing.T) {
	items := []labelItem{
		{id: "a", name: "Compta/Factures fournisseurs"},
		{id: "b", name: "Clients/Acme/Factures"},
		{id: "c", name: "Perso/Factures"},
		{id: "d", name: "Newsletters"},
	}
	// Empty query: recents first, in recency order, then the given order.
	if got := names(rankLabels(items, "", []string{"c", "b"})); !slices.Equal(got,
		[]string{"Perso/Factures", "Clients/Acme/Factures", "Compta/Factures fournisseurs", "Newsletters"}) {
		t.Fatalf("empty query: %v", got)
	}
	// Segment starts win: "acfa" is Acme/Factures.
	if got := names(rankLabels(items, "acfa", nil)); len(got) == 0 || got[0] != "Clients/Acme/Factures" {
		t.Fatalf("acfa: %v", got)
	}
	// Spaces are ignored, non-matches are dropped, case doesn't matter.
	if got := names(rankLabels(items, "PERSO fac", nil)); !slices.Equal(got, []string{"Perso/Factures"}) {
		t.Fatalf("perso fac: %v", got)
	}
	// Equal matches: the recent one first.
	if got := rankLabels(items, "factures", []string{"a"}); got[0].id != "a" {
		t.Fatalf("recent tie-break: %v", names(got))
	}
}

func TestGoToLabelOpensItAsAMailbox(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	st, err := store.Open("labels@x.io")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "pigeon", "labels@x.io", "labels.json"),
		[]byte(`[{"id":"Label_1","name":"Clients/Acme/Factures","type":"user"},{"id":"Label_2","name":"Perso","type":"user"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &account{store: st, box: inbox, syncing: map[string]bool{}, hidden: map[string]time.Time{}, marked: map[string]bool{},
		unreadOnly: map[string]bool{"INBOX": true}, keep: map[string]bool{}}
	m := &Model{accts: []*account{a}, threadCache: map[string]*gmail.Thread{}, w: 100, h: 40}
	typeKeys := func(s string) {
		for _, r := range s {
			m.labelsKey(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
	}

	m.onKey("g")
	m.onKey("l")
	if m.labels == nil || m.labels.shown[0].name != "Clients/Acme/Factures" {
		t.Fatal("gl did not open the picker on the cached labels")
	}
	m.labelsKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.labels != nil || a.box != inbox {
		t.Fatal("esc should close the picker and keep the mailbox")
	}

	m.onKey("g")
	m.onKey("l")
	typeKeys("acfa")
	m.labelsKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.labels != nil || a.box.label != "Label_1" || a.box.name != "Clients/Acme/Factures" || a.view() != "Label_1" {
		t.Fatalf("box = %+v, view %q", a.box, a.view())
	}
	if r := st.RecentLabels(); len(r) != 1 || r[0] != "Label_1" {
		t.Fatalf("recents = %v", r)
	}

	// The inbox through gl is the same mailbox as gi (compared by value).
	m.onKey("g")
	m.onKey("l")
	typeKeys("inbox")
	m.labelsKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if a.box != inbox {
		t.Fatalf("box = %+v", a.box)
	}
}
