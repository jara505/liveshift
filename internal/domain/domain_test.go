package domain

import "testing"

func TestChannelStruct(t *testing.T) {
	ch := Channel{
		ID:   1,
		Name: "general",
	}
	if ch.ID != 1 {
		t.Errorf("expected ID 1, got %d", ch.ID)
	}
	if ch.Name != "general" {
		t.Errorf("expected name general, got %s", ch.Name)
	}
}

func TestMemberStruct(t *testing.T) {
	m := Member{
		ID:        1,
		ChannelID: 1,
		UserID:    1,
		Role:      "member",
	}
	if m.ID != 1 {
		t.Errorf("expected ID 1, got %d", m.ID)
	}
	if m.ChannelID != 1 {
		t.Errorf("expected ChannelID 1, got %d", m.ChannelID)
	}
	if m.Role != "member" {
		t.Errorf("expected Role member, got %s", m.Role)
	}
}

func TestMessageStruct(t *testing.T) {
	msg := Message{
		ID:        1,
		ChannelID: 1,
		AuthorID:  1,
		Content:   "hello",
	}
	if msg.ID != 1 {
		t.Errorf("expected ID 1, got %d", msg.ID)
	}
	if msg.Content != "hello" {
		t.Errorf("expected Content hello, got %s", msg.Content)
	}
}

func TestReactionStruct(t *testing.T) {
	r := Reaction{
		ID:        1,
		MessageID: 1,
		UserID:    1,
		Emoji:     "👍",
	}
	if r.ID != 1 {
		t.Errorf("expected ID 1, got %d", r.ID)
	}
	if r.Emoji != "👍" {
		t.Errorf("expected Emoji 👍, got %s", r.Emoji)
	}
}