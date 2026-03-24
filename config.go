package main

import (
	"io/ioutil"
	"log"

	"gopkg.in/yaml.v3"
)

// Config represents the application configuration
// (moved from main.go during refactor)
type Config struct {
	TemplatePath    string   `yaml:"template_path"`
	KnownDriveNames []string `yaml:"known_drive_names"`
	OutputPath      string   `yaml:"output_path"`
	SecureErase     bool     `yaml:"secure_erase"`
	Server          struct {
		Host string `yaml:"host"`
		Port int    `yaml:"port"`
	} `yaml:"server"`
	CAS struct {
		Enabled       bool   `yaml:"enabled"`
		ServerURL     string `yaml:"server_url"`
		ServiceURL    string `yaml:"service_url"`
		SessionSecret string `yaml:"session_secret"`
	} `yaml:"cas"`
}

// loadConfig reads and parses the YAML configuration file at the
// provided path. On failure the application will log.Fatalf.
func loadConfig(path string) Config {
	data, err := ioutil.ReadFile(path)
	if err != nil {
		log.Fatalf("Error reading config file: %v", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		log.Fatalf("Error parsing config file: %v", err)
	}
	return cfg
}
