package gmail

import (
	"context"
	"net/http"
	"net/url"
)

// Label is a Gmail label: a system one (INBOX, CATEGORY_SOCIAL…) or one of
// the user's, whose Name is its full path ("Clients/Acme").
type Label struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Type       string `json:"type"`                // "system" or "user"
	Visibility string `json:"labelListVisibility"` // labelShow, labelShowIfUnread, labelHide
}

// ListLabels returns every label of the mailbox (1 quota unit, no counts).
func (c *Client) ListLabels(ctx context.Context) ([]Label, error) {
	var resp struct {
		Labels []Label `json:"labels"`
	}
	err := c.do(ctx, http.MethodGet, "labels", nil, nil, &resp)
	return resp.Labels, err
}

// LabelUnread returns how many conversations carrying the label are unread.
func (c *Client) LabelUnread(ctx context.Context, id string) (int, error) {
	var resp struct {
		ThreadsUnread int `json:"threadsUnread"`
	}
	err := c.do(ctx, http.MethodGet, "labels/"+url.PathEscape(id), nil, nil, &resp)
	return resp.ThreadsUnread, err
}
