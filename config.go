package main

import (
	"errors"
	"os"
	"strings"
)

type Config struct {
	ListenHost     string
	ListenPort     string
	Secret         string
	DataDir        string
	APIServerURL   string
	APIServerToken string
}

func LoadConfig() (*Config, error) {
	cfg := &Config{
		ListenHost:     getenv("VAYZUR_DASH_LISTEN_HOST", "0.0.0.0"),
		ListenPort:     getenv("VAYZUR_DASH_LISTEN_PORT", "10082"),
		Secret:         os.Getenv("VAYZUR_DASH_SECRET"),
		DataDir:        getenv("VAYZUR_DASH_DATA_DIR", "/var/lib/vayzur-dash"),
		APIServerURL:   strings.TrimRight(os.Getenv("VAYZUR_DASH_APISERVER_URL"), "/"),
		APIServerToken: os.Getenv("VAYZUR_DASH_APISERVER_TOKEN"),
	}

	if cfg.Secret == "" {
		return nil, errors.New("VAYZUR_DASH_SECRET is required")
	}
	if cfg.APIServerURL == "" {
		return nil, errors.New("VAYZUR_DASH_APISERVER_URL is required")
	}
	if cfg.APIServerToken == "" {
		return nil, errors.New("VAYZUR_DASH_APISERVER_TOKEN is required")
	}

	return cfg, nil
}

func getenv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return fallback
}
