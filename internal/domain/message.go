package domain

import "time"

// Message represents a chat message.
// Intentional dolor: contenido en misma tabla mensaje, sin desnormalizar.
type Message struct {
	ID        int
	ChannelID int        // Intentional: canal_id, will become channel_id in v2
	AuthorID  int
	Content   string     // Intentional: misma tabla, luego separte a mensaje_contenido
	CreatedAt time.Time  // Intentional: TIMESTAMP sin zona horaria
}