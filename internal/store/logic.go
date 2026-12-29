package store

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Outbox operation names.
const (
	OpCreateChannel = "create_channel"
	OpJoinChannel   = "join_channel"
	OpPostMessage   = "post_message"
	OpAddReaction   = "add_reaction"
)

// GateWindow is how long pending outbox must stay at zero before the gate opens.
const GateWindow = 24 * time.Hour

// CreateChannelPayload returns the outbox payload for create_channel.
func CreateChannelPayload(name string) string {
	return name
}

// JoinChannelPayload returns the outbox payload for join_channel: channelID:userID:role.
func JoinChannelPayload(channelID, userID int, role string) string {
	return fmt.Sprintf("%d:%d:%s", channelID, userID, role)
}

// ParseJoinChannelPayload parses a join_channel payload.
func ParseJoinChannelPayload(payload string) (channelID, userID int, role string, err error) {
	parts := strings.SplitN(payload, ":", 3)
	if len(parts) != 3 {
		return 0, 0, "", fmt.Errorf("invalid join_channel payload: %s", payload)
	}
	channelID, err = strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, "", fmt.Errorf("invalid join_channel payload: %s", payload)
	}
	userID, err = strconv.Atoi(parts[1])
	if err != nil {
		return 0, 0, "", fmt.Errorf("invalid join_channel payload: %s", payload)
	}
	return channelID, userID, parts[2], nil
}

// PostMessagePayload returns the outbox payload for post_message: channelID:authorID:content.
func PostMessagePayload(channelID, authorID int, content string) string {
	return fmt.Sprintf("%d:%d:%s", channelID, authorID, content)
}

// ParsePostMessagePayload parses a post_message payload. Content may contain ":".
func ParsePostMessagePayload(payload string) (channelID, authorID int, content string, err error) {
	parts := strings.SplitN(payload, ":", 3)
	if len(parts) != 3 {
		return 0, 0, "", fmt.Errorf("invalid post_message payload: %s", payload)
	}
	channelID, err = strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, "", fmt.Errorf("invalid post_message payload: %s", payload)
	}
	authorID, err = strconv.Atoi(parts[1])
	if err != nil {
		return 0, 0, "", fmt.Errorf("invalid post_message payload: %s", payload)
	}
	return channelID, authorID, parts[2], nil
}

// AddReactionPayload returns the outbox payload for add_reaction: messageID:userID:emoji.
func AddReactionPayload(messageID, userID int, emoji string) string {
	return fmt.Sprintf("%d:%d:%s", messageID, userID, emoji)
}

// ParseAddReactionPayload parses an add_reaction payload. Emoji may contain ":".
func ParseAddReactionPayload(payload string) (messageID, userID int, emoji string, err error) {
	parts := strings.SplitN(payload, ":", 3)
	if len(parts) != 3 {
		return 0, 0, "", fmt.Errorf("invalid add_reaction payload: %s", payload)
	}
	messageID, err = strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, "", fmt.Errorf("invalid add_reaction payload: %s", payload)
	}
	userID, err = strconv.Atoi(parts[1])
	if err != nil {
		return 0, 0, "", fmt.Errorf("invalid add_reaction payload: %s", payload)
	}
	return messageID, userID, parts[2], nil
}

// IsGateSatisfied returns true when pending is 0 and the last processed entry
// is at least GateWindow old. A nil lastProcessedAt keeps the gate closed.
func IsGateSatisfied(pending int, lastProcessedAt *time.Time, now time.Time) bool {
	if pending != 0 {
		return false
	}
	if lastProcessedAt == nil {
		return false
	}
	return now.Sub(*lastProcessedAt) >= GateWindow
}

// CountMismatch compares a v1/v2 table count pair. It returns nil when equal.
func CountMismatch(v1Table string, v1Count int, v2Table string, v2Count int) error {
	if v1Count == v2Count {
		return nil
	}
	return fmt.Errorf("mismatch: %s=%d, %s=%d", v1Table, v1Count, v2Table, v2Count)
}
