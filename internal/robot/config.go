package robot

import (
	"gopkg.in/yaml.v3"
	"os"
)

type Config struct {
	ServerURL string      `yaml:"server_url"`
	Bots      []BotConfig `yaml:"bots"`
}

type BotConfig struct {
	Name        string                 `yaml:"name"`
	Enabled     bool                   `yaml:"enabled"`
	Strategy    string                 `yaml:"strategy"`
	Credentials Credentials            `yaml:"credentials"`
	Parameters  map[string]interface{} `yaml:"parameters"`
}

type Credentials struct {
	ApiKey    string `yaml:"api_key"`
	ApiSecret string `yaml:"api_secret"`
}

func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg Config
	err = yaml.Unmarshal(data, &cfg)
	if err != nil {
		return nil, err
	}
	return &cfg, nil
}
