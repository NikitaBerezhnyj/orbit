package orbit

import (
	"errors"
	"os"

	"github.com/NikitaBerezhnyj/orbit/internal/cors"
	"github.com/NikitaBerezhnyj/orbit/internal/mail"
	"github.com/joho/godotenv"
)

const (
	minSecretLen       = 32
	defaultStoragePath = "./orbit-files"
)

type config struct {
	Port        string
	DBURL       string
	JWTSecret   string
	Env         string
	AppURL      string
	TrustProxy  bool
	StoragePath string
	SMTP        mail.Config
	CORSOrigins []string
}

func loadConfig() (config, error) {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return config{}, err
	}
	cfg := config{
		Port:        getenv("PORT", "8080"),
		DBURL:       getenv("DB_URL", "sqlite:./orbit.db"),
		JWTSecret:   os.Getenv("JWT_SECRET"),
		Env:         getenv("ENV", "development"),
		StoragePath: getenv("STORAGE_PATH", defaultStoragePath),
		SMTP: mail.Config{
			Host: os.Getenv("SMTP_HOST"),
			Port: os.Getenv("SMTP_PORT"),
			User: os.Getenv("SMTP_USER"),
			Pass: os.Getenv("SMTP_PASS"),
			From: os.Getenv("SMTP_FROM"),
		},
	}
	cfg.CORSOrigins = cors.ParseOrigins(os.Getenv("CORS_ORIGINS"))
	cfg.TrustProxy = os.Getenv("TRUST_PROXY") == "true"
	cfg.AppURL = getenv("APP_URL", "http://localhost:"+cfg.Port)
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
