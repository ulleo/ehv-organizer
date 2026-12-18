package library_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ulleo/ehv-organizer/desktop/internal/library"
	"github.com/ulleo/ehv-organizer/desktop/internal/tasks"
)

func fetchTags(t *testing.T, s *library.Service, gids []string) tasks.Progress {
	t.Helper()
	id, err := s.StartFetchTags(gids)
	if err != nil || id == "" {
		t.Fatal(id, err)
	}
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); {
		p, err := s.TaskProgress(id)
		if err != nil || p.ID != id || p.Phase != "fetching_tags" {
			t.Fatal(p, err)
		}
		if p.Status == "completed" && p.Result != nil {
			return p
		}
		if p.Status != "running" {
			t.Fatal(p)
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("拉取标签超时")
	return tasks.Progress{}
}

func TestFetchTagsWithoutExportGivesActionableWarning(t *testing.T) {
	root := t.TempDir()
	s := scanLibrary(t, library.Paths{Database: filepath.Join(root, "work.db"), Export: filepath.Join(root, "missing.db")})
	got := fetchTags(t, s, nil)
	if got.Result.Total != 0 || !strings.Contains(strings.Join(got.Result.Warnings, " "), "导出库") {
		t.Fatal(got.Result)
	}
}

func fetchLibrary(t *testing.T, network library.Network) (*library.Service, library.Paths) {
	t.Helper()
	root := t.TempDir()
	export := database(t, `CREATE TABLE DOWNLOADS(GID,TOKEN,TITLE,TITLE_JPN,CATEGORY,SIMPLE_LANGUAGE);
 CREATE TABLE Gallery_Tags(GID,ARTIST,COSPLAYER,CHARACTER,"GROUP",LANGUAGE,PARODY,FEMALE,MALE,MISC,MIXED,OTHER);
 INSERT INTO DOWNLOADS VALUES(1,hex(randomblob(5)),'',NULL,2,'JA'), (2,NULL,'',NULL,2,'JA'), (3,hex(randomblob(5)),'',NULL,2,'JA'),(4,hex(randomblob(5)),'',NULL,2,'JA');`)
	p := library.Paths{Database: filepath.Join(root, "work.db"), Export: export, Download: filepath.Join(root, "downloads"), Kavita: filepath.Join(root, "library"), Network: network}
	s := scanLibrary(t, p)
	seedScanRows(t, s, `INSERT INTO manga(gid,title,status,source_path,target_folder,packed_path,created_at,updated_at) VALUES
 ('ehv:1','已标记','packed',?,'作者','作者/已标记.cbz','2026-01-01','2026-01-01'),
 ('ehv:2','缺令牌','pending',?,NULL,NULL,'2026-01-01','2026-01-01'),
 ('ehv:3','无标签','packed',?,'作者','作者/无标签.cbz','2026-01-01','2026-01-01')`,
		filepath.Join(p.Download, "1-已标记"), filepath.Join(p.Download, "2-缺令牌"), filepath.Join(p.Download, "3-无标签"))
	seedScanRows(t, s, `INSERT INTO tag_definitions VALUES(1,'artist','保留','译名','user','2026-01-01','2026-01-01'),(2,'group','旧组',NULL,'ehtagtranslation','2026-01-01','2026-01-01');
 INSERT INTO tags VALUES (1,'ehv:1',1,'manual','2026-01-01'),(2,'ehv:1',2,'ehviewer','2026-01-01');`)
	return s, p
}

func TestFetchTagsSkipsMissingTokenAndCookieWithoutWideningSelection(t *testing.T) {
	s, _ := fetchLibrary(t, library.Network{})
	got := fetchTags(t, s, nil)
	warnings := strings.Join(got.Result.Warnings, " ")
	if got.Total != 2 || got.Current != 2 || got.Result.Skipped != 2 || !strings.Contains(warnings, "令牌") || !strings.Contains(warnings, "Cookie") || strings.Contains(warnings, "ehv:1") {
		t.Fatal(got, got.Result)
	}
	explicit := fetchTags(t, s, []string{"ehv:1", "ehv:1", "ehv:999"})
	if explicit.ID == got.ID || explicit.Total != 1 || explicit.Result.Skipped != 1 {
		t.Fatal(explicit, explicit.Result)
	}
	if empty := fetchTags(t, s, []string{}); empty.Total != 0 || empty.Result.Skipped != 0 {
		t.Fatal(empty)
	}
}

type galleryTransport func(*http.Request) (*http.Response, error)

func (f galleryTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func simulateWebsite(t *testing.T, f galleryTransport) {
	t.Helper()
	original := http.DefaultTransport
	http.DefaultTransport = f
	t.Cleanup(func() { http.DefaultTransport = original })
}

func webPage(status int, html string) (*http.Response, error) {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(html)), Header: make(http.Header)}, nil
}

func TestFetchTagsRefreshesAutomaticTagsAndPreservesManualEditsOnRestart(t *testing.T) {
	cookie := rand.Text()
	s, p := fetchLibrary(t, library.Network{Cookie: cookie})
	before := readBytes(t, p.Export)
	if _, err := s.SaveManga("ehv:1", library.MangaEdit{FinalTitle: new("整理名"), Notes: new("保留备注")}); err != nil {
		t.Fatal(err)
	}
	seedScanRows(t, s, "UPDATE manga SET status='packed' WHERE gid='ehv:1'")
	simulateWebsite(t, func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Cookie") != cookie || !strings.HasPrefix(r.URL.Path, "/g/1/") {
			return webPage(403, "")
		}
		return webPage(200, `<div id="gd2"><h1 id="gn">标题 &amp; 新题</h1><h1 id="gj"> 日文 </h1></div>
   <div id="taglist"><table>
   <tr><td class="tc">Artist:</td><td><div class="color gtw"><a>保留</a></div></td></tr>
   <tr><td class="tc">female:</td><td><div class="gtl">样本 | 别名 | 样本</div></td></tr>
   <tr><td><div class="gt">续行</div></td></tr>
   <tr><td class="tc">mixed:</td><td><div class="gt">样本</div></td></tr>
   </table></div>`)
	})
	got := fetchTags(t, s, []string{"ehv:1"})
	if got.Result.Fetched != 1 || got.Result.Skipped != 0 || len(got.Result.Warnings) > 0 {
		t.Fatal(got.Result)
	}
	next := desktop(t, filepath.Dir(p.Database))
	if _, err := next.Resume(); err != nil {
		t.Fatal(err)
	}
	d, err := next.Detail("ehv:1")
	if err != nil || d.Title != "标题 & 新题" || d.TitleJapanese != "日文" || d.FinalTitle != "整理名" || d.Notes != "保留备注" || d.Status != "organized" || d.PackedPath != "作者/已标记.cbz" || len(d.Tags) != 5 || d.Tags[0].DisplayName != "译名" {
		t.Fatal(d, err)
	}
	for i, want := range []string{"artist:保留:manual", "female:样本:exhentai", "female:别名:exhentai", "female:续行:exhentai", "mixed:样本:exhentai"} {
		tag := d.Tags[i]
		if tag.Namespace+":"+tag.Name+":"+tag.Origin != want {
			t.Fatal(d.Tags)
		}
	}
	if !bytes.Equal(before, readBytes(t, p.Export)) {
		t.Fatal("导出库被修改")
	}
	payload, err := json.Marshal([]any{got, d, next.Settings()})
	if err != nil || bytes.Contains(payload, []byte(cookie)) {
		t.Fatal("凭据进入桌面接口")
	}
}

func TestFetchTagsOnlyOriginChangeKeepsPackedAndUnavailableResultsKeepEdits(t *testing.T) {
	s, _ := fetchLibrary(t, library.Network{Cookie: rand.Text()})
	simulateWebsite(t, func(r *http.Request) (*http.Response, error) {
		if strings.HasPrefix(r.URL.Path, "/g/1/") {
			return webPage(200, `<div id="gd2"></div><div id="taglist"><table><tr><td class="tc">group:</td><td><div class="gtw">旧组</div></td></tr></table></div>`)
		}
		return webPage(404, "")
	})
	got := fetchTags(t, s, []string{"ehv:1", "ehv:3"})
	if got.Result.Fetched != 1 || got.Result.Skipped != 1 || !strings.Contains(strings.Join(got.Result.Warnings, " "), "404") {
		t.Fatal(got.Result)
	}
	d, err := s.Detail("ehv:1")
	if err != nil || d.Status != "packed" || len(d.Tags) != 2 || d.Tags[0].Origin != "manual" || d.Tags[1].Origin != "exhentai" {
		t.Fatal(d, err)
	}
	if d, err := s.Detail("ehv:3"); err != nil || d.Status != "packed" || d.Title != "无标签" {
		t.Fatal(d, err)
	}
}

func TestFetchTagsCommitsEachTitleBeforeAndAfterARejectedCommit(t *testing.T) {
	s, p := fetchLibrary(t, library.Network{Cookie: rand.Text()})
	seedScanRows(t, s, `INSERT INTO manga(gid,title,status,source_path,created_at,updated_at)
 VALUES ('ehv:4','末本','pending',?,'2026-01-01','2026-01-01')`, filepath.Join(p.Download, "4-末本"))
	seedScanRows(t, s, `CREATE TABLE deferred_check(gid TEXT REFERENCES manga(gid) DEFERRABLE INITIALLY DEFERRED);
 CREATE TRIGGER reject_title AFTER UPDATE OF title ON manga WHEN new.gid='ehv:3' BEGIN INSERT INTO deferred_check VALUES ('missing'); END;`)
	simulateWebsite(t, func(r *http.Request) (*http.Response, error) {
		return webPage(200, `<div id="gd2"><h1 id="gn">新题</h1></div>`)
	})
	got := fetchTags(t, s, []string{"ehv:1", "ehv:3", "ehv:4"})
	if got.Result.Fetched != 2 || got.Result.Skipped != 1 || !strings.Contains(strings.Join(got.Result.Warnings, " "), "ehv:3") {
		t.Fatal(got.Result)
	}
	for gid, title := range map[string]string{"ehv:1": "新题", "ehv:3": "无标签", "ehv:4": "新题"} {
		if d, err := s.Detail(gid); err != nil || d.Title != title || (gid == "ehv:3" && d.Status != "packed") {
			t.Fatal(d, err)
		}
	}
}

func TestFetchTagsRetryTransientFailuresAndHideTransportErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cookie := rand.Text()
		s, _ := fetchLibrary(t, library.Network{Cookie: cookie})
		offline, unavailable := true, true
		simulateWebsite(t, func(r *http.Request) (*http.Response, error) {
			if offline || strings.HasPrefix(r.URL.Path, "/g/1/") {
				offline = false
				return nil, errors.New(r.URL.String() + " " + cookie)
			}
			if unavailable {
				unavailable = false
				return webPage(503, "")
			}
			return webPage(200, `<div id="gd2"><h1 id="gn">重试成功</h1></div>`)
		})
		got := fetchTags(t, s, nil)
		if got.Total != 2 || got.Result.Fetched != 1 || got.Result.Skipped != 1 {
			t.Fatal("未成功重试或拉取范围不正确")
		}
		if d, err := s.Detail("ehv:3"); err != nil || d.Title != "重试成功" || d.Status != "organized" {
			t.Fatal(d, err)
		}
		id, err := s.StartFetchTags([]string{"ehv:1"})
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		running, err := s.TaskProgress(id)
		if err != nil || running.ID != id || running.Current != 1 || running.Total != 1 || running.Status != "running" || !strings.Contains(running.Message, "ehv:1") {
			t.Fatal("未显示重试时正在拉取的作品")
		}
		if _, err := s.StartScan(); err == nil {
			t.Fatal("并发启动了扫描")
		}
		time.Sleep(time.Minute)
		failed, err := s.TaskProgress(id)
		if err != nil || failed.Status != "completed" || failed.Result.Skipped != 1 || !strings.Contains(strings.Join(failed.Result.Warnings, " "), "网络") {
			t.Fatal("网络失败未跳过")
		}
		payload, err := json.Marshal([]any{got, running, failed})
		if err != nil || bytes.Contains(payload, []byte(cookie)) || bytes.Contains(payload, []byte("exhentai.org/")) {
			t.Fatal("网络失败返回了敏感信息")
		}
		if d, err := s.Detail("ehv:1"); err != nil || d.Status != "packed" || len(d.Tags) != 2 {
			t.Fatal(d, err)
		}
	})
}

func TestFetchTagsUsesLegacyCredentialsAfterSettingsRoundTrip(t *testing.T) {
	for _, direct := range []bool{true, false} {
		t.Run(fmt.Sprintf("direct-%t", direct), func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("HOME", root)
			t.Setenv("USERPROFILE", root)
			t.Chdir(root)
			makeLegacy(t, root, "")
			_, sample := fetchLibrary(t, library.Network{})
			cookie := rand.Text()
			fallback := rand.Text()
			if !direct {
				cookie = ""
			}
			if err := os.WriteFile("private-cookie.txt", []byte(" "+fallback+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			yml := fmt.Sprintf(`paths:
  database: legacy.db
  ehviewer_download: downloads
  ehviewer_database: '%s'
  kavita_library: library
  cookie: "~/private-cookie.txt"
exhentai:
  cookie: "%s"
  delay: 0
`, sample.Export, cookie)
			if err := os.WriteFile("legacy.yaml", []byte(yml), 0600); err != nil {
				t.Fatal(err)
			}
			s := desktop(t, root)
			setup, err := s.Preview(filepath.Join(root, "legacy.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			var req library.Setup
			payload, err := json.Marshal(setup)
			if err != nil || json.Unmarshal(payload, &req) != nil || bytes.Contains(payload, []byte("private-cookie")) || direct && bytes.Contains(payload, []byte(cookie)) {
				t.Fatal("配置预览将 Cookie 或其路径传入前端")
			}
			req.Paths.Database = "work.db"
			if _, err := s.Configure(req); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Configure(library.Setup{Mode: "save", Paths: req.Paths}); err != nil {
				t.Fatal(err)
			}
			next := desktop(t, root)
			if _, err := next.Resume(); err != nil {
				t.Fatal(err)
			}
			expected := fallback
			if direct {
				expected = cookie
			}
			if network := next.NetworkSettings(); network.Cookie != expected || network.Delay != 0 {
				t.Fatal("网络设置与实际请求使用的 Cookie 或延迟不符")
			}
			if !direct && (next.Settings().CookieFile == "" || next.Settings().Network.Cookie != "") {
				t.Fatal("查看网络设置不应解除 Cookie 文件关联或把文件内容存入配置")
			}
			simulateWebsite(t, func(r *http.Request) (*http.Response, error) {
				if r.Header.Get("Cookie") != expected {
					return webPage(403, "")
				}
				return webPage(200, `<div id="gd2"><h1 id="gn">旧配置可用</h1></div>`)
			})
			if got := fetchTags(t, next, []string{"ehv:1"}); got.Result.Fetched != 1 {
				t.Fatal(got.Result)
			}
			if _, err := next.Configure(library.Setup{Mode: "save", Paths: req.Paths, Cookie: new("")}); err != nil {
				t.Fatal(err)
			}
			if next.NetworkSettings().Cookie != "" || next.Settings().CookieFile != "" || string(readBytes(t, "private-cookie.txt")) != " "+fallback+"\n" {
				t.Fatal("清除 Cookie 应解除文件关联并保留原文件")
			}
		})
	}
}

func TestFetchTagsRespectsLegacyProxyAndNeverFallsBackToDirectOnInvalidProxy(t *testing.T) {
	secret := rand.Text()
	s, _ := fetchLibrary(t, library.Network{Cookie: rand.Text(), Proxy: "http://" + secret + "@%zz"})
	simulateWebsite(t, func(r *http.Request) (*http.Response, error) {
		return webPage(200, `<div id="gd2"><h1 id="gn">不应直连</h1></div>`)
	})
	got := fetchTags(t, s, []string{"ehv:3"})
	warnings := strings.Join(got.Result.Warnings, " ")
	if got.Result.Skipped != 1 || strings.Contains(warnings, secret) || !strings.Contains(warnings, "代理") {
		t.Fatal("代理配置错误时未安全停止")
	}
}

func TestFetchTagsNeverReplacesTagsWithLoginPageOrFollowsExternalRedirect(t *testing.T) {
	s, _ := fetchLibrary(t, library.Network{Cookie: rand.Text()})
	simulateWebsite(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "exhentai.org" {
			return webPage(200, `<div id="gd2"></div>`)
		}
		if strings.HasPrefix(r.URL.Path, "/g/1/") {
			return webPage(200, `<form>登录</form>`)
		}
		response, err := webPage(302, "")
		response.Header.Set("Location", "https://example.invalid/login")
		return response, err
	})
	got := fetchTags(t, s, []string{"ehv:1", "ehv:3"})
	if got.Result.Fetched != 0 || got.Result.Skipped != 2 {
		t.Fatal(got.Result)
	}
	if d, err := s.Detail("ehv:1"); err != nil || d.Status != "packed" || len(d.Tags) != 2 {
		t.Fatal(d, err)
	}
}

func TestFetchTagsAcceptsCanonicalGalleryRedirect(t *testing.T) {
	s, _ := fetchLibrary(t, library.Network{Cookie: rand.Text()})
	simulateWebsite(t, func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/") {
			return webPage(200, `<div id="gd2"><h1 id="gn">已补全</h1></div>`)
		}
		response, err := webPage(301, "")
		response.Header.Set("Location", r.URL.Path+"/")
		return response, err
	})
	if got := fetchTags(t, s, []string{"ehv:3"}); got.Result.Fetched != 1 {
		t.Fatal(got.Result)
	}
	if d, err := s.Detail("ehv:3"); err != nil || d.Title != "已补全" {
		t.Fatal(d, err)
	}
}

func TestNetworkSettingsShowOnlyInNetworkPanelAndSupportClear(t *testing.T) {
	s, p := fetchLibrary(t, library.Network{})
	cookie, proxy := rand.Text(), "http://"+rand.Text()+"@localhost:7890"
	update := func(fields map[string]any) {
		t.Helper()
		fields["mode"], fields["paths"] = "save", s.Settings()
		input, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		var req library.Setup
		if err := json.Unmarshal(input, &req); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Configure(req); err != nil {
			t.Fatal(err)
		}
	}
	update(map[string]any{"cookie": cookie, "proxy": proxy, "delay": 2.5})
	s = desktop(t, filepath.Dir(p.Database))
	if _, err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	paths := s.Settings()
	payload, err := json.Marshal(paths)
	if err != nil || bytes.Contains(payload, []byte(cookie)) || bytes.Contains(payload, []byte(proxy)) {
		t.Fatal("网络配置泄漏")
	}
	if paths.Network.Cookie != cookie || paths.Network.Proxy != proxy || paths.Network.Delay != 2.5 {
		t.Fatal("未保存网络设置")
	}
	view, err := json.Marshal(s.NetworkSettings())
	var form library.Setup
	if err != nil || json.Unmarshal(view, &form) != nil ||
		form.Cookie == nil || *form.Cookie != cookie || form.Proxy == nil || *form.Proxy != proxy ||
		form.Delay == nil || *form.Delay != 2.5 {
		t.Fatal("网络表单未收到当前 Cookie、代理或延迟")
	}
	update(map[string]any{"proxy": "", "delay": 0})
	if s.Settings().Network.Proxy != "" || s.Settings().Network.Delay != 0 {
		t.Fatal("未清除代理或延迟")
	}
	simulateWebsite(t, func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Cookie") != cookie {
			return webPage(403, "")
		}
		return webPage(200, `<div id="gd2"><h1 id="gn">标题</h1></div>`)
	})
	if got := fetchTags(t, s, []string{"ehv:1"}); got.Result.Fetched != 1 {
		t.Fatal(got.Result)
	}
	update(map[string]any{"cookie": ""})
	if s.NetworkSettings() != (library.Network{}) {
		t.Fatal("清除后网络表单仍包含旧值")
	}
	if got := fetchTags(t, s, []string{"ehv:1"}); got.Result.Skipped != 1 || !strings.Contains(strings.Join(got.Result.Warnings, " "), "Cookie") {
		t.Fatal(got.Result)
	}
}
