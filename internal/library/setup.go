package library

import (
	"database/sql"
	"errors"
	"os"
	"strings"
)

type Paths struct {
	// Set only on the writer's copy. Profiles and Settings expose the selected paths.
	protected    *sourceSnapshot
	Translations string  `json:"translations" yaml:"translations"`
	CookieFile   string  `json:"-" yaml:"cookie"`
	Network      Network `json:"-" yaml:"exhentai"`
	Database     string  `json:"database" yaml:"database"`
	Download     string  `json:"ehviewer_download" yaml:"ehviewer_download"`
	Export       string  `json:"ehviewer_database" yaml:"ehviewer_database"`
	Kavita       string  `json:"kavita_library" yaml:"kavita_library"`
}

type Setup struct {
	// Omitted fields preserve imported or saved values. An explicit
	// empty string clears the credential, including a legacy file fallback.
	Cookie         *string  `json:"cookie,omitempty"`
	Proxy          *string  `json:"proxy,omitempty"`
	Delay          *float64 `json:"delay,omitempty"`
	LegacyConfig   string   `json:"legacy_config"`
	LegacyDatabase string   `json:"legacy_database"`
	Mode           string   `json:"mode"`
	Paths          Paths    `json:"paths"`
}

func NewDesktop(chooseFile func() (string, error), settingsFile string) *Service {
	return &Service{chooseFile: chooseFile, settingsFile: settingsFile}
}

func (s *Service) Configure(req Setup) (*Page, error) {
	if err := s.lockWrite(); err != nil {
		return nil, err
	}
	defer s.unlockWrite()
	p := req.Paths
	if err := p.resolve(); err != nil {
		return nil, err
	}
	if p.Database == "" {
		return nil, errors.New("请选择工作库。")
	}
	saved, err := s.savedPaths()
	if err != nil {
		s.activity.disable()
		return nil, err
	}
	if s.activity != nil {
		s.activity.protect(p.Download, p.Export, p.Database, p.Kavita)
	}
	if err := s.validatePaths(p); err != nil {
		return nil, err
	}
	if req.Delay != nil && *req.Delay < 0 {
		return nil, errors.New("请求延迟不能为负数。")
	}
	if req.Proxy != nil && strings.TrimSpace(*req.Proxy) != "" {
		if _, err := proxyURL(strings.TrimSpace(*req.Proxy)); err != nil {
			return nil, err
		}
	}
	var expected os.FileInfo
	switch req.Mode {
	case "create":
		if err := createDatabase(p); err != nil {
			return nil, err
		}
	case "import":
		if err := s.importCopy(req, &p); err != nil {
			return nil, err
		}
		// A bare legacy copy has no known previous library. Keep its
		// imported status until a scan or explicit settings change.
		if req.LegacyConfig == "" {
			saved = p
		}
	case "open":
		if saved.Database == p.Database {
			if p == (Paths{Database: p.Database}) {
				p = saved
			}
			p.Network, p.CookieFile = saved.Network, saved.CookieFile
		}
	case "save":
		p.Network, p.CookieFile = s.current.Network, s.current.CookieFile
		expected = s.identity
		if expected == nil || p.Database != s.current.Database {
			return nil, errors.New("只可保存当前工作库的设置。")
		}
	default:
		return nil, errors.New("请选择工作库操作。")
	}
	if req.Cookie != nil {
		p.Network.Cookie, p.CookieFile = strings.TrimSpace(*req.Cookie), ""
	}
	if req.Proxy != nil {
		p.Network.Proxy = strings.TrimSpace(*req.Proxy)
	}
	if req.Delay != nil {
		p.Network.Delay = *req.Delay
	}
	return s.activate(p, &saved, expected)
}

func createDatabase(p Paths) error {
	path := p.Database
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errors.New("无法创建工作库，请选择未占用的文件名。")
	}
	if err := f.Close(); err != nil {
		return err
	}
	db, err := openWritable(path)
	if err != nil {
		return err
	}
	_, err = db.Exec(schema)
	if err == nil {
		err = rememberArchiveRoot(db, p.Kavita)
	}
	db.Close()
	return err
}

func (s *Service) activate(p Paths, previous *Paths, expected os.FileInfo) (*Page, error) {
	file, err := s.checkWorking(p)
	if err != nil {
		return nil, err
	}
	if expected != nil && !os.SameFile(expected, file) {
		return nil, errors.New("工作库文件已替换，请重新打开。")
	}
	page, err := readPage(p.Database, 1)
	if err != nil {
		return nil, err
	}
	if previous != nil && page.Stats.Packed != 0 && (p.Database != previous.Database || p.Kavita != previous.Kavita) && archiveRootAvailable(p.Kavita) {
		if err := verifyLibrarySwitch(p); err != nil {
			return nil, err
		}
		page, err = readPage(p.Database, 1)
		if err != nil {
			return nil, err
		}
	}
	s.rememberConfig(p)
	if previous != nil {
		if err := s.saveProfile(s.settingsFile, p); err != nil {
			return nil, err
		}
	}
	if s.identity == nil || !os.SameFile(s.identity, file) {
		s.restoreTask(p.Database)
	}
	s.identity = file
	page.Writable = true
	s.path, s.current = p.Database, p
	return page, nil
}

func openWritable(path string) (*sql.DB, error) {
	db, err := openSQLite(path, "mode=rw&_txlock=immediate&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}
