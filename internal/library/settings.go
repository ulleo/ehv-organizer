package library

import (
	"errors"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"
)

type profile struct {
	ResolvedRoots bool     `yaml:"resolved_download_roots,omitempty"`
	Downloads     []string `yaml:"protected_downloads,omitempty"`
	Sources       []string `yaml:"protected_sources,omitempty"`
	Desktop       bool     `yaml:"desktop"`
	Paths         Paths    `yaml:"paths"`
}

func (s *Service) Settings() Paths {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current
}

// NetworkSettings is read only when the current library's network panel opens.
// Keep credentials out of path queries and previews of arbitrary legacy YAML.
func (s *Service) NetworkSettings() Network {
	p := s.Settings()
	p.Network.Cookie = networkCookie(p)
	return p.Network
}

func (s *Service) Resume() (*Page, error) {
	if err := s.lockWrite(); err != nil {
		// A reloaded WebView can reattach to this worker without reopening
		// the database, rewriting settings, or resetting task progress.
		if errors.Is(err, errRunning) || errors.Is(err, errBusy) {
			return s.List(1)
		}
		return nil, err
	}
	defer s.unlockWrite()
	p, err := s.savedPaths()
	if err != nil {
		s.activity.disable()
		return nil, err
	}
	if p.Database == "" {
		s.prepareLog(p)
		return nil, nil
	}
	page, err := s.activate(p, nil, nil)
	if err != nil && s.activity != nil {
		if s.rememberLibrary(p.Database) == nil {
			s.prepareLog(p)
		} else {
			s.activity.disable()
		}
	}
	return page, err
}

func (s *Service) savedPaths() (Paths, error) {
	data, err := os.ReadFile(s.settingsFile)
	if os.IsNotExist(err) {
		return Paths{}, nil
	}
	var saved profile
	if err != nil || yaml.Unmarshal(data, &saved) != nil || !saved.Desktop || !filepath.IsAbs(saved.Paths.Database) {
		return Paths{}, errors.New("无法读取桌面设置，不能确认历史下载源。请保留当前文件并从备份恢复 desktop.yaml。")
	}
	s.restore(saved)
	// Activation and scans persist all known sources here. The selected
	// database is checked again in checkWorking. Reopening a different
	// catalog must not require recovery of the previous SQLite file.
	return saved.Paths, nil
}

func (s *Service) saveProfile(path string, p Paths) error {
	data, err := yaml.Marshal(profile{
		Desktop: true, Paths: p, Sources: slices.Sorted(maps.Keys(s.sources)),
		ResolvedRoots: len(s.pendingRoots) == 0, Downloads: s.downloads,
	})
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
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	s.savedSources = len(s.sources)
	s.savedDownloads = len(s.downloads)
	return nil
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
		value = home + value[1:]
	}
	// Abs and Join collapse "alias/.." before resolving alias. Resolve
	// through the final parent segment first, allowing new leaves after it.
	slash := filepath.ToSlash(value)
	if strings.Contains("/"+slash+"/", "/../") {
		if !filepath.IsAbs(value) {
			if filepath.VolumeName(value) != "" {
				return "", errors.New("请指定完整路径。")
			}
			base, err := os.Getwd()
			if err != nil {
				return "", err
			}
			slash = filepath.ToSlash(base) + "/" + slash
		}
		end := strings.LastIndex(slash+"/", "/../") + 3
		parent, err := filepath.EvalSymlinks(filepath.FromSlash(slash[:end]))
		if err != nil {
			return "", err
		}
		return filepath.Join(parent, filepath.FromSlash(slash[end:])), nil
	}
	return filepath.Abs(value)
}

func (p *Paths) resolve() error {
	cookie, err := absolute(p.CookieFile)
	if err != nil {
		return errors.New("旧版 Cookie 文件路径无效。")
	}
	p.CookieFile = cookie
	for _, v := range []*string{&p.Database, &p.Download, &p.Export, &p.Kavita, &p.Translations} {
		path, err := absolute(*v)
		if err != nil {
			return err
		}
		*v = path
	}
	return nil
}

type Network struct {
	Cookie string  `json:"cookie" yaml:"cookie"`
	Proxy  string  `json:"proxy" yaml:"proxy"`
	Delay  float64 `json:"delay" yaml:"delay"`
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
		Network struct {
			Cookie string `yaml:"cookie"`
			Proxy  string `yaml:"proxy"`
			Delay  string `yaml:"delay"`
		} `yaml:"exhentai"`
	}
	if yaml.Unmarshal(data, &old) != nil {
		return Setup{}, errors.New("旧版 YAML 格式不正确，请检查路径和网络配置。")
	}
	p := old.Paths.Paths
	p.Network = Network{Cookie: old.Network.Cookie, Proxy: old.Network.Proxy, Delay: 1.5}
	// The old settings form saved edited numbers as strings.
	if raw := strings.TrimSpace(old.Network.Delay); raw != "" {
		delay, err := strconv.ParseFloat(raw, 64)
		if err != nil || delay < 0 || math.IsNaN(delay) || math.IsInf(delay, 0) {
			return Setup{}, errors.New("旧版 YAML 中的请求延迟应为非负数。")
		}
		p.Network.Delay = delay
	}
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
