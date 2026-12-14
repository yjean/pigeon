package store

import (
	"context"
	"slices"

	"github.com/yoann/pigeon/internal/gmail"
)

const (
	labelsFile   = "labels.json"
	recentsFile  = "recent-labels.json"
	recentLabels = 10 // how many recently opened labels are remembered
)

// CachedLabels returns the labels as last fetched (nil if never fetched).
func (a *Account) CachedLabels() []gmail.Label {
	var l []gmail.Label
	a.readJSON(labelsFile, &l)
	return l
}

// Labels fetches the mailbox's labels and caches them.
func (a *Account) Labels(ctx context.Context) ([]gmail.Label, error) {
	c, err := a.Client(ctx)
	if err != nil {
		return nil, err
	}
	l, err := c.ListLabels(ctx)
	if err != nil {
		return nil, err
	}
	a.writeJSON(labelsFile, l)
	return l, nil
}

// LabelUnread returns the number of unread conversations carrying the label.
func (a *Account) LabelUnread(ctx context.Context, id string) (int, error) {
	c, err := a.Client(ctx)
	if err != nil {
		return 0, err
	}
	return c.LabelUnread(ctx, id)
}

// RecentLabels returns the IDs of the labels opened last, most recent first.
func (a *Account) RecentLabels() []string {
	var ids []string
	a.readJSON(recentsFile, &ids)
	return ids
}

// TouchLabel records that the label was just opened.
func (a *Account) TouchLabel(id string) {
	ids := slices.DeleteFunc(a.RecentLabels(), func(s string) bool { return s == id })
	ids = append([]string{id}, ids...)
	a.writeJSON(recentsFile, ids[:min(len(ids), recentLabels)])
}
