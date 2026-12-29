package store_test

import (
	"testing"
	"time"

	"github.com/example/liveshift/internal/store"
)

func TestJoinChannelPayloadRoundTrip(t *testing.T) {
	payload := store.JoinChannelPayload(7, 42, "admin")
	gotCh, gotUser, gotRole, err := store.ParseJoinChannelPayload(payload)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotCh != 7 || gotUser != 42 || gotRole != "admin" {
		t.Errorf("got %d %d %s, want 7 42 admin", gotCh, gotUser, gotRole)
	}
}

func TestPostMessagePayloadRoundTrip(t *testing.T) {
	payload := store.PostMessagePayload(3, 9, "hello:world:again")
	gotCh, gotAuthor, gotContent, err := store.ParsePostMessagePayload(payload)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotCh != 3 || gotAuthor != 9 || gotContent != "hello:world:again" {
		t.Errorf("got %d %d %q, want 3 9 hello:world:again", gotCh, gotAuthor, gotContent)
	}
}

func TestAddReactionPayloadRoundTrip(t *testing.T) {
	payload := store.AddReactionPayload(11, 5, "👍")
	gotMsg, gotUser, gotEmoji, err := store.ParseAddReactionPayload(payload)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotMsg != 11 || gotUser != 5 || gotEmoji != "👍" {
		t.Errorf("got %d %d %q, want 11 5 👍", gotMsg, gotUser, gotEmoji)
	}
}

func TestParseJoinChannelInvalid(t *testing.T) {
	cases := []string{"", "a:b:c", "1:b:role", "1:2"}
	for _, c := range cases {
		t.Run(c, func(t *testing.T) {
			_, _, _, err := store.ParseJoinChannelPayload(c)
			if err == nil {
				t.Errorf("expected error for %q", c)
			}
		})
	}
}

func TestParsePostMessageInvalid(t *testing.T) {
	cases := []string{"", "a:b:c", "1:b:c", "1:2", "1:2"}
	for _, c := range cases {
		t.Run(c, func(t *testing.T) {
			_, _, _, err := store.ParsePostMessagePayload(c)
			if err == nil {
				t.Errorf("expected error for %q", c)
			}
		})
	}
}

func TestParseAddReactionInvalid(t *testing.T) {
	cases := []string{"", "a:b:c", "1:b:c", "1:2"}
	for _, c := range cases {
		t.Run(c, func(t *testing.T) {
			_, _, _, err := store.ParseAddReactionPayload(c)
			if err == nil {
				t.Errorf("expected error for %q", c)
			}
		})
	}
}

func TestIsGateSatisfied(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	old := now.Add(-25 * time.Hour)
	recent := now.Add(-1 * time.Hour)

	cases := []struct {
		name string
		pending int
		last *time.Time
		now time.Time
		want bool
	}{
		{"pending>0", 1, &old, now, false},
		{"nil last", 0, nil, now, false},
		{"recent", 0, &recent, now, false},
		{"exactly 24h", 0, func() *time.Time { t := now.Add(-24 * time.Hour); return &t }(), now, true},
		{"older", 0, &old, now, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := store.IsGateSatisfied(tc.pending, tc.last, tc.now)
			if got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCountMismatch(t *testing.T) {
	if err := store.CountMismatch("channels", 5, "v2_channels", 5); err != nil {
		t.Errorf("expected nil, got %v", err)
	}
	err := store.CountMismatch("channels", 5, "v2_channels", 3)
	if err == nil {
		t.Fatal("expected error")
	}
	if err.Error() != "mismatch: channels=5, v2_channels=3" {
		t.Errorf("unexpected message: %v", err)
	}
}
