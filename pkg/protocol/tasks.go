package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"
)

type Task struct {
	ID               string     `json:"id"`
	Title            string     `json:"title"`
	Description      string     `json:"description"`
	Lifecycle        string     `json:"lifecycle"`
	Status           string     `json:"status"`
	Priority         int        `json:"priority"`
	ScheduledDate    *string    `json:"scheduled_date"`
	DueAt            *time.Time `json:"due_at"`
	CompletedAt      *time.Time `json:"completed_at"`
	Tags             []string   `json:"tags"`
	RefIDs           []string   `json:"ref_ids"`
	ParentIDs        []string   `json:"parent_ids"`
	ExternalID       *string    `json:"external_id,omitempty"`
	CreatedByActorID string     `json:"created_by_actor_id"`
	UpdatedByActorID string     `json:"updated_by_actor_id"`
	SourceKind       string     `json:"source_kind"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	Version          int64      `json:"version"`
}

type CreateTaskRequest struct {
	Title         string     `json:"title"`
	Description   string     `json:"description,omitempty"`
	Lifecycle     string     `json:"lifecycle,omitempty"`
	Status        string     `json:"status,omitempty"`
	Priority      int        `json:"priority,omitempty"`
	ScheduledDate *string    `json:"scheduled_date,omitempty"`
	DueAt         *time.Time `json:"due_at,omitempty"`
	Tags          []string   `json:"tags,omitempty"`
	RefIDs        []string   `json:"ref_ids,omitempty"`
	ParentIDs     []string   `json:"parent_ids,omitempty"`
	ExternalID    string     `json:"external_id,omitempty"`
	Reason        string     `json:"reason,omitempty"`
}

type UpdateTaskRequest struct {
	Title              *string    `json:"title,omitempty"`
	Description        *string    `json:"description,omitempty"`
	Lifecycle          *string    `json:"lifecycle,omitempty"`
	Status             *string    `json:"status,omitempty"`
	Priority           *int       `json:"priority,omitempty"`
	ScheduledDate      *string    `json:"scheduled_date,omitempty"`
	DueAt              *time.Time `json:"due_at,omitempty"`
	Tags               []string   `json:"tags,omitempty"`
	RefIDs             []string   `json:"ref_ids,omitempty"`
	ParentIDs          []string   `json:"parent_ids,omitempty"`
	ExpectedVersion    *int64     `json:"expected_version,omitempty"`
	Reason             string     `json:"reason,omitempty"`
	ClearScheduledDate bool       `json:"-"`
	ClearDueAt         bool       `json:"-"`
}

// Null dates clear an existing value; absent dates leave it unchanged.
func (r *UpdateTaskRequest) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || data[0] != '{' {
		return fmt.Errorf("task update must be an object")
	}
	type request UpdateTaskRequest
	var decoded request
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&decoded); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	*r = UpdateTaskRequest(decoded)
	r.ClearScheduledDate = bytes.Equal(bytes.TrimSpace(fields["scheduled_date"]), []byte("null"))
	r.ClearDueAt = bytes.Equal(bytes.TrimSpace(fields["due_at"]), []byte("null"))
	return nil
}

func (r UpdateTaskRequest) MarshalJSON() ([]byte, error) {
	type request UpdateTaskRequest
	b, err := json.Marshal(request(r))
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(b, &fields); err != nil {
		return nil, err
	}
	if r.ClearScheduledDate {
		fields["scheduled_date"] = json.RawMessage("null")
	}
	if r.ClearDueAt {
		fields["due_at"] = json.RawMessage("null")
	}
	// Preserve explicitly empty collections when replacing relationships or tags.
	for key, values := range map[string][]string{"tags": r.Tags, "ref_ids": r.RefIDs, "parent_ids": r.ParentIDs} {
		if values != nil {
			fields[key], err = json.Marshal(values)
			if err != nil {
				return nil, err
			}
		}
	}
	return json.Marshal(fields)
}

type ListTasksRequest struct {
	Statuses    []string
	Lifecycle   string
	ParentID    string
	LogicalDate string
	Limit       int
}

type ListTasksResponse struct {
	Items []Task `json:"items"`
}

type LinkTaskParentRequest struct {
	ParentID        string `json:"parent_id"`
	ExpectedVersion *int64 `json:"expected_version,omitempty"`
	Reason          string `json:"reason,omitempty"`
}
