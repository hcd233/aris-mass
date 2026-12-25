// Package config 管理 aris 客户端本地配置与路径。
package config

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/client/atomicfile"
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// Paths aris 客户端本地路径。
type Paths struct {
	Root string
}

// DefaultPaths 返回客户端默认根目录 ~/.aris。
func DefaultPaths() (Paths, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Paths{}, ierr.Wrap(ierr.ErrInternal, err, i18n.Text(resolveHomeEN, resolveHomeZH))
	}
	return Paths{Root: filepath.Join(home, constant.ArisClientRootDirName)}, nil
}

// ConfigFile 返回当前配置文件路径 ~/.aris/config.json。
func (p Paths) ConfigFile() string {
	return filepath.Join(p.Root, constant.ArisClientConfigFileName)
}

// legacyConfigFile 返回旧版配置文件路径 ~/.aris/trace/config.json。
func (p Paths) legacyConfigFile() string {
	return filepath.Join(p.Root, arisClientLegacyConfigDirName, constant.ArisClientConfigFileName)
}

// Config 客户端配置。
type Config struct {
	Host   string `json:"host"`
	APIKey string `json:"apiKey"`
}

// Store 配置读写接口。
type Store interface {
	Load(ctx context.Context) (Config, error)
	Save(ctx context.Context, config Config) error
}

type store struct {
	paths Paths
}

// NewStore 构造配置存储。
func NewStore(paths Paths) Store {
	return &store{paths: paths}
}

// Load 读取配置；新路径不存在、为空或损坏时回退读取旧版 trace 目录，避免升级后要求重新 init。
func (s *store) Load(ctx context.Context) (Config, error) {
	cfg, _, err := LoadWithSource(ctx, s.paths)
	return cfg, err
}

// LoadWithSource 同时返回实际读取的文件名，供驻留进程识别配置回退和切换。
func LoadWithSource(ctx context.Context, paths Paths) (Config, string, error) {
	if err := ctx.Err(); err != nil {
		return Config{}, noConfigSource, err
	}

	primary, primaryErr := os.ReadFile(paths.ConfigFile())
	if primaryErr == nil && len(bytes.TrimSpace(primary)) > emptyConfigBytes {
		config, err := decodeConfig(primary)
		if err == nil {
			return config, paths.ConfigFile(), nil
		}
		// 新文件损坏（例如写到一半）：优先用 legacy 恢复；legacy 不可用时保留原始解码错误
		legacy, legacyErr := paths.loadLegacy()
		if legacyErr == nil && legacy != nil {
			return *legacy, paths.legacyConfigFile(), nil
		}
		return Config{}, noConfigSource, err
	}
	if primaryErr != nil && !errors.Is(primaryErr, os.ErrNotExist) {
		return Config{}, noConfigSource, ierr.Wrap(ierr.ErrInternal, primaryErr, i18n.Text(readConfigEN, readConfigZH))
	}

	// 新文件缺失或为空：回退 legacy
	legacy, err := paths.loadLegacy()
	if err != nil {
		return Config{}, noConfigSource, err
	}
	if legacy != nil {
		return *legacy, paths.legacyConfigFile(), nil
	}
	return Config{}, noConfigSource, nil
}

// loadLegacy 读取旧版 ~/.aris/trace/config.json；不存在返回 (nil, nil)。
func (p Paths) loadLegacy() (*Config, error) {
	data, err := os.ReadFile(p.legacyConfigFile())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, ierr.Wrap(ierr.ErrInternal, err, i18n.Text(readLegacyEN, readLegacyZH))
	}
	config, err := decodeConfig(data)
	if err != nil {
		return nil, err
	}
	return &config, nil
}

// decodeConfig 反序列化配置并统一错误类型。
func decodeConfig(data []byte) (Config, error) {
	var config Config
	if err := sonic.Unmarshal(data, &config); err != nil {
		return Config{}, ierr.New(ierr.ErrDTOUnmarshal, i18n.Text(decodeClientConfigEN, decodeClientConfigZH))
	}
	return config, nil
}

// Save 写入配置；父目录与文件分别收紧到 0700/0600。
func (s *store) Save(ctx context.Context, config Config) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	data, err := sonic.Marshal(config)
	if err != nil {
		return ierr.New(ierr.ErrDTOMarshal, i18n.Text(encodeConfigEN, encodeConfigZH))
	}
	return writePrivateFile(s.paths.ConfigFile(), data)
}

func writePrivateFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, privateDirectoryMode); err != nil {
		return ierr.Wrap(ierr.ErrInternal, err, i18n.Text(createDirectoryEN, createDirectoryZH))
	}
	if err := os.Chmod(dir, privateDirectoryMode); err != nil {
		return ierr.Wrap(ierr.ErrInternal, err, i18n.Text(secureDirectoryEN, secureDirectoryZH))
	}
	return atomicfile.Write(path, data, privateFileMode)
}
