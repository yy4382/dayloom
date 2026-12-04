package protocol

import "time"

// JournalCard is the canonical wire representation of a journal entry.
type JournalCard struct {
	ID               string    `json:"id"`
	LogicalDate      string    `json:"logical_date"`
	OccurredAt       time.Time `json:"occurred_at"`
	CardType         string    `json:"card_type"`
	RawContent       string    `json:"raw_content"`
	Tags             []string  `json:"tags"`
	CreatedByActorID string    `json:"created_by_actor_id"`
	UpdatedByActorID string    `json:"updated_by_actor_id"`
	SourceKind       string    `json:"source_kind"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type CreateJournalCardRequest struct {
	RawContent  string     `json:"raw_content"`
	LogicalDate string     `json:"logical_date,omitempty"`
	OccurredAt  *time.Time `json:"occurred_at,omitempty"`
	Tags        []string   `json:"tags,omitempty"`
	ExternalID  string     `json:"external_id,omitempty"`
	Reason      string     `json:"reason,omitempty"`
}

type UpdateJournalCardRequest struct {
	RawContent  *string  `json:"raw_content,omitempty"`
	LogicalDate *string  `json:"logical_date,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Reason      string   `json:"reason,omitempty"`
}

type ListJournalCardsResponse struct {
	Items []JournalCard `json:"items"`
}

type HealthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}
