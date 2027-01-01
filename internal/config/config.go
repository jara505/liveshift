package config

import (
	"log"
	"os"

	"github.com/caarlos0/env/v11"
	"github.com/joho/godotenv"
)

// Config holds the application configuration.
type Config struct {
	Port       string `env:"PORT" default:"8080"`
	DBHost     string `env:"DB_HOST" default:"localhost"`
	DBPort     string `env:"DB_PORT" default:"5433"`
	DBUser     string `env:"DB_USER" default:"liveshift"`
	DBPassword string `env:"DB_PASSWORD" default:"liveshift"`
	DBName     string `env:"DB_NAME" default:"liveshift"`
	SeedAmount int    `env:"SEED_AMOUNT" default:"10"`
	LoadgenRPS int    `env:"LOADGEN_RPS" default:"10"`
	SeedFixed  bool   `env:"SEED_FIXED" default:"true"`
	TrafficPct int    `env:"TRAFFIC_PERCENTAGE" default:"0"`
}

// LoadConfig loads configuration from environment variables and .env file.
func LoadConfig() *Config {
	// Load .env file if present
	if err := godotenv.Load(); err != nil {
		// godotenv.Load returns nil if .env not found - that's fine
		log.Println("No .env file found, using environment variables")
	}

	cfg := &Config{}
	if err := env.Parse(cfg); err != nil {
		log.Fatalf("Failed to parse config: %v", err)
	}

	return cfg
}

// MustLoadConfig loads config or exits.
func MustLoadConfig() *Config {
	cfg := LoadConfig()
	return cfg
}

// DatabaseURL returns the PostgreSQL connection string.
func (c *Config) DatabaseURL() string {
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		return dsn
	}
	return "postgres://" + c.DBUser + ":" + c.DBPassword + "@" + c.DBHost + ":" + c.DBPort + "/" + c.DBName + "?sslmode=disable"
}

// ServerAddress returns the server address.
func (c *Config) ServerAddress() string {
	return ":" + c.Port
}
