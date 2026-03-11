package config

import "os"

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

func env(key, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}
