package library

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v4"
)

type profile struct {
	Desktop bool  `yaml:"desktop"`
	Paths   Paths `yaml:"paths"`
}

func (s *Service) Settings() Paths {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current
}

func (s *Service) Resume() (*Page, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.savedPaths()
	if err != nil || p.Database == "" {
		return nil, err
	}
	return s.activate(p, false)
}

func (s *Service) savedPaths() (Paths, error) {
	data, err := os.ReadFile(s.settingsFile)
	if os.IsNotExist(err) {
		return Paths{}, nil
	}
	var saved profile
	if err != nil || yaml.Unmarshal(data, &saved) != nil || !saved.Desktop || !filepath.IsAbs(saved.Paths.Database) {
		return Paths{}, errors.New("无法读取桌面设置，请重新选择工作库。")
	}
	return saved.Paths, nil
}

func saveProfile(path string, p Paths) error {
	data, err := yaml.Marshal(profile{Desktop: true, Paths: p})
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".desktop-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func absolute(value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", nil
	}
	if value == "~" || strings.HasPrefix(filepath.ToSlash(value), "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		value = filepath.Join(home, value[1:])
	}
	return filepath.Abs(value)
}

func (p *Paths) resolve() error {
	for _, v := range []*string{&p.Database, &p.Download, &p.Export, &p.Kavita, &p.Translations, &p.CookieFile} {
		path, err := absolute(*v)
		if err != nil {
			return err
		}
		*v = path
	}
	return nil
}

type Network struct {
	Cookie string  `yaml:"cookie"`
	Proxy  string  `yaml:"proxy"`
	Delay  float64 `yaml:"delay"`
}

func (s *Service) Preview(config string) (Setup, error) {
	data, err := os.ReadFile(config)
	if err != nil {
		return Setup{}, errors.New("无法读取旧版 YAML 文件。")
	}
	var old struct {
		Paths struct {
			Paths       `yaml:",inline"`
			NewDownload string `yaml:"new_download"`
		} `yaml:"paths"`
		Network Network `yaml:"exhentai"`
	}
	old.Network.Delay = 1.5
	if yaml.Unmarshal(data, &old) != nil {
		return Setup{}, errors.New("旧版 YAML 格式不正确，请检查路径和网络配置。")
	}
	p := old.Paths.Paths
	p.Network = old.Network
	if p.Download == "" {
		p.Download = old.Paths.NewDownload
	}
	if p.Download == "" {
		p.Download = "~/Downloads/ehv/new-download/download"
	}
	if p.Translations == "" {
		p.Translations = "~/Downloads/ehv/tag_translations.json"
	}
	if err := p.resolve(); err != nil {
		return Setup{}, err
	}
	req := Setup{Mode: "import", Paths: p, LegacyConfig: config, LegacyDatabase: p.Database}
	req.Paths.Database = ""
	return req, nil
}
