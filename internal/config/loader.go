package config

import (
	"strings"

	"github.com/spf13/viper"
)

// Load 从默认配置文件加载配置。
func Load() (Config, error) {
	return LoadFile(DefaultFile())
}

// LoadFile 从指定 YAML 文件加载配置，并允许环境变量覆盖。
func LoadFile(path string) (Config, error) {
	v := newViper()
	v.SetConfigFile(path)
	cfg, err := readConfig(v)
	if err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func newViper() *viper.Viper {
	v := viper.New()
	v.SetConfigType("yaml")
	setDefaults(v)
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()
	return v
}

func readConfig(v *viper.Viper) (Config, error) {
	if err := v.ReadInConfig(); err != nil {
		return Config{}, err
	}
	if raw := v.GetString("agent.turn_timeout"); raw != "" {
		duration, err := ParseFlexibleDuration(raw)
		if err != nil {
			return Config{}, err
		}
		// mapstructure decodes named duration types as integers. Normalize the
		// user-facing string before unmarshalling so d is supported as well.
		v.Set("agent.turn_timeout", int64(duration))
	}
	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}
