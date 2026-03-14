package config

import "os"

// Config holds the settings the API needs at startup.
type Config struct {
	Addr        string
	DatabaseURL string
}

// Load reads runtime settings from environment variables with local defaults.
func Load() Config {
	return Config{
		Addr:        env("CLOUDLET_ADDR", ":8080"),
		DatabaseURL: env("DATABASE_URL", "postgres://cloudlet:cloudlet@localhost:5432/cloudlet?sslmode=disable"),
	}
}

// env returns the value of an environment variable or a fallback if not set.
func env(key, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}
