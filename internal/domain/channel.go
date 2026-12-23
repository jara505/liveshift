package domain

import (
	"time"
)

// Channel represents a chat channel.
// Intentional dolor: canal_id column named in Spanish, no UUID, creado_en sin zona horaria.
type Channel struct {
	ID        int       `db:"channel_id"` // Intentional: named canal_id, not channel_id for v2 migration
	Name      string
	CreatedAt time.Time // Intentional: TIMESTAMP sin zona horaria (timestamptz no usado)
}