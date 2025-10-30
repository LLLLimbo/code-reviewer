package main

import (
	"os"

	"gopkg.in/yaml.v3"
)

// Config represents the structure of config.yml
type Config struct {
	Server struct {
		Port int `yaml:"port"`
	} `yaml:"server"`
	Provider struct {
		CLI     string `yaml:"cli"`
		Timeout int    `yaml:"timeout"`
	} `yaml:"provider"`
	Git []struct {
		URL         string `yaml:"url"`
		AccessToken string `yaml:"access_token"`
	} `yaml:"git"`
}

func loadConfig(path string) (Config, error) {
	var cfg Config
	f, err := os.Open(path)
	if err != nil {
		return cfg, err
	}
	defer f.Close()
	dec := yaml.NewDecoder(f)
	if err := dec.Decode(&cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}
