package pixel

import (
	"testing"
	"time"
)

func TestEventValidate(t *testing.T) {
	cases := []struct {
		name    string
		event   Event
		wantErr bool
	}{
		{
			name:    "valid view event",
			event:   Event{UserID: "u1", ProductID: "p1", EventType: EventViewContent},
			wantErr: false,
		},
		{
			name:    "valid purchase event",
			event:   Event{UserID: "u2", ProductID: "p2", EventType: EventPurchase, Value: 99.9},
			wantErr: false,
		},
		{
			name:    "missing user_id",
			event:   Event{ProductID: "p1", EventType: EventViewContent},
			wantErr: true,
		},
		{
			name:    "missing product_id",
			event:   Event{UserID: "u1", EventType: EventViewContent},
			wantErr: true,
		},
		{
			name:    "invalid event type",
			event:   Event{UserID: "u1", ProductID: "p1", EventType: "click"},
			wantErr: true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.event.Validate()
			if c.wantErr && err == nil {
				t.Error("expected error, got nil")
			}
			if !c.wantErr && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

func TestEventValidate_SetsEventTimeIfZero(t *testing.T) {
	e := Event{UserID: "u1", ProductID: "p1", EventType: EventViewContent}
	before := time.Now()
	if err := e.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if e.EventTime.IsZero() {
		t.Error("event_time should be set when zero")
	}
	if e.EventTime.Before(before) {
		t.Error("event_time should not be in the past")
	}
}

func TestEventTypes(t *testing.T) {
	validTypes := []EventType{
		EventViewContent,
		EventAddToCart,
		EventPurchase,
		EventRemoveCart,
	}
	for _, et := range validTypes {
		e := Event{UserID: "u", ProductID: "p", EventType: et}
		if err := e.Validate(); err != nil {
			t.Errorf("event type %q should be valid, got error: %v", et, err)
		}
	}
}
