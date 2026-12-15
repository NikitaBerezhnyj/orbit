package orbit

import (
	"errors"
	"os"

	"github.com/joho/godotenv"
)

const minSecretLen = 32

type config struct {
	Port      string
	DBURL     string
	JWTSecret string
	Env       string
}

func loadConfig() (config, error) {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return config{}, err
	}
	cfg := config{
		Port:      getenv("PORT", "8080"),
		DBURL:     getenv("DB_URL", "sqlite:./orbit.db"),
		JWTSecret: os.Getenv("JWT_SECRET"),
		Env:       getenv("ENV", "development"),
	}
	return cfg, cfg.validate()
}

func (c config) validate() error {
	if len(c.JWTSecret) < minSecretLen {
		return errors.New("orbit: JWT_SECRET is required and must be at least 32 characters")
	}
	return nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
