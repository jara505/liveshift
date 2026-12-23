package domain

// Member represents a user in a channel.
// Intentional dolor: canal_id reference, INTEGER IDs.
type Member struct {
	ID        int
	ChannelID int // Intentional: canal_id, will become channel_id in v2
	UserID    int
	Role      string
}