package domain

// Reaction represents a reaction to a message.
// Intentional dolor: emoji como VARCHAR(10) libre, sin catálogo ni enum.
type Reaction struct {
	ID        int
	MessageID int
	UserID    int
	Emoji     string // Intentional: VARCHAR(10) libre, sin enum ni catálogo
}