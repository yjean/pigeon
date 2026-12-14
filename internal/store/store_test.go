package store

import (
	"slices"
	"strings"
	"testing"
)

func TestViewQuery(t *testing.T) {
	for view, want := range map[string]struct {
		labels []string
		q      string
	}{
		"INBOX":                  {[]string{"INBOX"}, ""},
		"":                       {nil, ""},
		"INBOX+UNREAD":           {nil, "in:inbox is:unread"},
		"UNREAD":                 {nil, "is:unread"},
		"SENT+UNREAD":            {nil, "in:sent is:unread"},
		"q:from:julian":          {nil, "from:julian"},
		"q:from:julian+UNREAD":   {nil, "from:julian is:unread"},
		"Label_12":               {[]string{"Label_12"}, ""},
		"Label_12+UNREAD":        {[]string{"Label_12"}, "is:unread"},
		"CATEGORY_SOCIAL+UNREAD": {[]string{"CATEGORY_SOCIAL"}, "is:unread"},
	} {
		labels, q := viewQuery(view)
		if !slices.Equal(labels, want.labels) || q != want.q {
			t.Errorf("%q: got %v %q", view, labels, q)
		}
	}
}

func TestListFileIsSafeForSearches(t *testing.T) {
	if f := listFile("q:from:a/b subject:\"x y\""); strings.ContainsAny(f, "/: \"") {
		t.Fatalf("unsafe file name %q", f)
	}
	if listFile("INBOX") != "list-INBOX.v5.json" {
		t.Fatal(listFile("INBOX"))
	}
}

func TestTouchLabelKeepsRecentsUniqueAndBounded(t *testing.T) {
	a := &Account{dir: t.TempDir()}
	for i := range recentLabels + 3 {
		a.TouchLabel(strings.Repeat("x", i+1))
	}
	a.TouchLabel("xx")
	got := a.RecentLabels()
	if len(got) != recentLabels || got[0] != "xx" || slices.Index(got[1:], "xx") >= 0 {
		t.Fatalf("recents = %v", got)
	}
}
