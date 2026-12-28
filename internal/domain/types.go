package domain

import "time"

type State string

const (
	Pending     State = "pending"
	Approved    State = "approved"
	Failed      State = "failed"
	Verified    State = "verified"
	Cleanup     State = "cleanup-pending"
	Complete    State = "complete"
	Dismissed   State = "dismissed"
	Unavailable State = "unavailable"
)

type Label string

const (
	Safe      Label = "SFW"
	Sensitive Label = "NSFW"
	Review    Label = "review"
)

func (l Label) Confirmed() bool { return l == Safe || l == Sensitive }

const MaxImport = 128 << 20

type Result struct {
	Risk       *float64 `json:",omitempty"`
	Label      Label
	Confidence float64
	Model      string
}
type Attachment struct {
	ID, MIME, Checksum, Asset string
	Result
	Override Label
	Verified bool
}

func (a Attachment) Effective() Label {
	if a.Override.Confirmed() {
		return a.Override
	}
	return a.Label
}

type ImportInfo struct {
	Fingerprint uint64
	Color       [3]int
	Similar     string
	Queued      bool
	Next        time.Time
	Retries     int
}
type Item struct {
	Import                        *ImportInfo `json:",omitempty"`
	ID, Owner, URL, Author, Actor string
	Date                          time.Time
	Sources                       map[string]bool
	Files                         []Attachment
	State                         State
	Error                         string
	CleanupSources                map[string]bool
	Attempts                      int
}

func (i Item) Ready() bool {
	if len(i.Files) == 0 {
		return false
	}
	for _, a := range i.Files {
		if !a.Effective().Confirmed() {
			return false
		}
	}
	return true
}
func (i *Item) Move(to State) bool {
	if to == Unavailable {
		i.State = to
		return true
	}
	switch i.State {
	case Pending:
		if to != Dismissed && (to != Approved || !i.Ready()) {
			return false
		}
	case Failed:
		if to != Approved && to != Pending {
			return false
		}
	case Approved:
		if to != Pending && to != Failed && to != Verified {
			return false
		}
		if to == Verified {
			if !i.Ready() {
				return false
			}
			for _, a := range i.Files {
				if !a.Verified || a.Asset == "" {
					return false
				}
			}
		}
	case Verified:
		if to != Cleanup && to != Complete {
			return false
		}
	case Cleanup:
		if to != Complete {
			return false
		}
	default:
		return false
	}
	i.State = to
	return true
}

type Command struct {
	Month, ActualUSD                                        string `json:",omitempty"`
	Restart                                                 bool
	BudgetCents, DayLimit, Page, PageSize                   int
	Label                                                   Label
	PersonalKey                                             string `json:",omitempty"`
	Media                                                   []byte `json:"-"`
	Op, User, ID, Source, Album, Status, Since, File, Value string
	All, DryRun, Confirm, Enabled, Disabled                 bool
}
type HistoryEvent struct {
	At            time.Time
	State, Reason string
}
type HistoryRow struct {
	CurrentSources                                           string
	Action                                                   string
	Override                                                 Label
	ID, Post, Key, Kind, State, Reason, Sources, Destination string
	Label                                                    Label
	Risk                                                     *float64
	Model                                                    string
	Attempts                                                 int
	Events                                                   []HistoryEvent `json:",omitempty"`
}
type HistoryReport struct {
	Position                         int
	Posts, Likes, Bookmarks, Matches int
	Counts                           map[string]int
	More                             map[string]bool
	Rows                             []HistoryRow
}
type Response struct {
	Usage           *XUsage        `json:",omitempty"`
	History         *HistoryReport `json:",omitempty"`
	Live            *XReport       `json:",omitempty"`
	Message, Launch string         `json:",omitempty"`
	Items           []*Item
	Status          []Status
}
type Status struct {
	SafeMax, SensitiveMin                                      int
	Classifier                                                 string
	Destination                                                string
	User                                                       string
	Admin, Delegate, Cleanup, Paused, X, Immich, Refresh, Poll bool
	Album                                                      string
	Sources                                                    map[string]bool
	Assets, Uploads, Inferences, Removals                      int
}

type XReport struct {
	MonthlyLimit, DailyLimit                        int
	Configured, Connected, MoreLikes, MoreBookmarks bool
	Likes, Bookmarks, PagesToday, ReservedCents     int
	Updated                                         time.Time
}
