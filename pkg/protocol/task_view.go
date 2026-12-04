package protocol

// TaskViewQuery describes the filters supported by the Tasks list editor.
// An empty status list includes all statuses.
type TaskViewQuery struct {
	Statuses      []string `json:"statuses"`
	ParentID      string   `json:"parent_id,omitempty"`
	AvailableOnly bool     `json:"available_only"`
}

type TaskView struct {
	ID    string        `json:"id"`
	Name  string        `json:"name"`
	Query TaskViewQuery `json:"query_spec"`
}

type TaskViews struct {
	Items       []TaskView `json:"items"`
	TodayViewID string     `json:"today_view_id"`
}
