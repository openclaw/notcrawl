package notionapi

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"

	"github.com/openclaw/notcrawl/internal/store"
)

const (
	CommentRecheckLimit = 400
	commentInterval     = 24 * time.Hour
)

type commentChecks struct {
	started time.Time
	due     map[string]commentCheck
	denied  bool
}

type commentCheck struct {
	pageID, spaceID string
	last            time.Time
}

// Use the start of discovery for both eligibility and the next checkpoint.
// Long walks must not push a daily job past its next scheduled check.
func (c Client) commentCheckTime() time.Time {
	if c.comments != nil && !c.comments.started.IsZero() {
		return c.comments.started
	}
	return time.Now().UTC()
}

func (c Client) checkCommentsDue(ctx context.Context, st *store.Store, p store.Page) (bool, error) {
	var last time.Time
	for _, kind := range []string{"page_comments", "page_comments_unavailable"} {
		cursor, _, err := st.SyncStateCursor(ctx, SourceName, kind, p.ID)
		if err != nil {
			return false, err
		}
		if checked, err := time.Parse(time.RFC3339Nano, cursor); err == nil && checked.After(last) {
			last = checked
		}
	}
	if c.commentCheckTime().Sub(last) < commentInterval {
		return false, nil
	}
	if c.comments == nil {
		return true, nil
	}
	c.comments.due[p.ID] = commentCheck{pageID: p.ID, spaceID: p.SpaceID, last: last}
	return false, nil
}

func (c Client) recheckComments(ctx context.Context, st *store.Store, s *Summary) error {
	// Oldest first prevents a stable search order from starving the tail
	// when runs are a day or more apart.
	due := slices.SortedFunc(maps.Values(c.comments.due), func(a, b commentCheck) int {
		return cmp.Or(a.last.Compare(b.last), cmp.Compare(a.pageID, b.pageID))
	})
	for i, check := range due {
		if c.comments.denied {
			break
		}
		if i == CommentRecheckLimit {
			s.CommentsDeferred = len(due) - i
			break
		}
		n, err := c.ingestComments(ctx, st, check.pageID, check.spaceID)
		if err != nil {
			return err
		}
		s.Comments += n
	}
	return nil
}
