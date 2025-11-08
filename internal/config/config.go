package config

import (
	"log"
	"os"

	"gopkg.in/yaml.v3"
)

// Config 是整个应用配置的根结构体
type Config struct {
	ServiceSettings  ServiceSettings  `yaml:"ServiceSettings"`
	DBSettings       DBSettings       `yaml:"DBSettings"`
	RDBSettings      RDBSettings      `yaml:"RDBSettings"`
	InfluxDBSettings InfluxDBSettings `yaml:"InfluxDBSettings"`
}

// ServiceSettings 对应配置文件中的 ServiceSettings 部分
type ServiceSettings struct {
	ListenAddress string `yaml:"ListenAddress"`
	Environment   string `yaml:"Environment"`
	JwtSecret     string `yaml:"JwtSignKey"`
	Timezone      string `yaml:"Timezone"`
	OrderBookMode string `yaml:"OrderBookMode"` // 订单簿模式: "redis" 或 "memory"，默认为 "redis"
}

// DBSettings 对应配置文件中的 DBSettings 部分
type DBSettings struct {
	Driver             string   `yaml:"Driver"`
	DataSource         string   `yaml:"DataSource"`         // 主库 (写)
	DataSourceReplicas []string `yaml:"DataSourceReplicas"` // 从库 (读)
	MaxIdleConn        uint64   `yaml:"MaxIdleConn"`
	MaxOpenConn        uint64   `yaml:"MaxOpenConn"`
	Trace              bool     `yaml:"Trace"`
}

// RDBSettings 对应配置文件中的 RDBSettings 部分
type RDBSettings struct {
	DataSource  string `yaml:"DataSource"`
	Password    string `yaml:"Password"`
	DB          uint64 `yaml:"DB"`
	PoolSize    uint64 `yaml:"PoolSize"`
	MinIdleConn uint64 `yaml:"MinIdleConn"`
}

// InfluxDBSettings 定义了 InfluxDB 的连接配置
type InfluxDBSettings struct {
	URL       string `yaml:"URL"`
	AuthToken string `yaml:"AuthToken"`
	Org       string `yaml:"Org"`
	Bucket    string `yaml:"Bucket"`
}

var globalConfig *Config

// MustLoad 从指定的 YAML 文件路径加载配置
// 如果加载失败，程序将直接 panic，适用于启动时必须有配置的场景
func MustLoad(path string) {
	content, err := os.ReadFile(path)
	if err != nil {
		log.Fatalf("读取配置文件失败: %v", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(content, &cfg); err != nil {
		log.Fatalf("解析配置文件失败: %v", err)
	}
	globalConfig = &cfg
}

// Get 返回已加载的全局配置实例
func Get() *Config {
	return globalConfig
}
