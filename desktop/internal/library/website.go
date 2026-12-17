package library

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

type webGallery struct {
	title, japanese string
	tags            []TagKey
}

func networkCookie(p Paths) string {
	if cookie := strings.TrimSpace(p.Network.Cookie); cookie != "" {
		return cookie
	}
	if p.CookieFile == "" {
		return ""
	}
	info, err := os.Stat(p.CookieFile)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 64<<10 {
		return ""
	}
	data, err := os.ReadFile(p.CookieFile)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

type galleryClient struct {
	client http.Client
	cookie string
	next   time.Time
	delay  time.Duration
}

func proxyURL(value string) (*url.URL, error) {
	proxy, err := url.Parse(value)
	if err != nil || proxy.Hostname() == "" || !slices.Contains([]string{"http", "https", "socks5", "socks5h"}, proxy.Scheme) {
		return nil, errors.New("代理配置无效，请检查设置中的代理地址。")
	}
	return proxy, nil
}

func newGalleryClient(p Paths) (*galleryClient, error) {
	c := &galleryClient{
		client: http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(r *http.Request, via []*http.Request) error {
				// A canonical path redirect is normal. Never forward credentials
				// or a referrer containing the export token to another origin.
				if r.URL.Scheme != "https" || r.URL.Host != "exhentai.org" || len(via) >= 10 {
					return http.ErrUseLastResponse
				}
				return nil
			},
		},
		cookie: networkCookie(p),
		delay:  time.Duration(p.Network.Delay * float64(time.Second)),
	}
	if p.Network.Proxy != "" {
		proxy, err := proxyURL(p.Network.Proxy)
		if err != nil {
			return nil, err
		}
		c.client.Transport = &http.Transport{Proxy: http.ProxyURL(proxy)}
	}
	return c, nil
}

func (c *galleryClient) fetch(gid, token string) (webGallery, error) {
	if c.cookie == "" {
		return webGallery{}, errors.New("未配置 Cookie，请在设置中填写。")
	}
	id, err := strconv.ParseUint(strings.TrimPrefix(gid, "ehv:"), 10, 64)
	if err != nil {
		return webGallery{}, errors.New("漫画编号无效。")
	}
	endpoint := fmt.Sprintf("https://exhentai.org/g/%d/%s", id, url.PathEscape(token))
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return webGallery{}, errors.New("请求地址无效。")
	}
	req.Header.Set("Cookie", c.cookie)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	time.Sleep(time.Until(c.next))
	defer func() { c.next = time.Now().Add(c.delay) }()
	var result webGallery
	for attempt := range 3 {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 5 * time.Second)
		}
		result, err = requestGallery(&c.client, req)
		if !errors.Is(err, networkFailure) {
			break
		}
	}
	return result, err
}

var networkFailure = errors.New("网络请求失败，请稍后重试。")

func requestGallery(client *http.Client, req *http.Request) (webGallery, error) {
	resp, err := client.Do(req)
	// The request URL contains an export token. Never surface transport errors.
	if err != nil {
		return webGallery{}, networkFailure
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
		return parseGallery(resp.Body)
	case 500, 502, 503, 504:
		return webGallery{}, networkFailure
	default:
		return webGallery{}, fmt.Errorf("网站返回 HTTP %d。", resp.StatusCode)
	}
}

func attribute(n *html.Node, key string) string {
	for _, v := range n.Attr {
		if v.Key == key {
			return v.Val
		}
	}
	return ""
}

func elementByID(parent *html.Node, id string) *html.Node {
	for n := range parent.Descendants() {
		if attribute(n, "id") == id {
			return n
		}
	}
	return nil
}

func elementText(n *html.Node) string {
	if n == nil {
		return ""
	}
	var text strings.Builder
	for child := range n.Descendants() {
		if child.Type == html.TextNode {
			text.WriteString(strings.TrimSpace(child.Data))
		}
	}
	return text.String()
}

func parseGallery(body io.Reader) (webGallery, error) {
	reader := io.LimitedReader{R: body, N: 8 << 20}
	doc, err := html.Parse(&reader)
	if err != nil {
		return webGallery{}, networkFailure
	}
	if reader.N == 0 {
		return webGallery{}, errors.New("网站响应过大，已跳过。")
	}
	header := elementByID(doc, "gd2")
	if header == nil {
		return webGallery{}, errors.New("无法解析作品页面，请检查登录状态。")
	}
	page := webGallery{title: elementText(elementByID(header, "gn")), japanese: elementText(elementByID(header, "gj"))}
	list := elementByID(doc, "taglist")
	if list == nil {
		return page, nil
	}
	var ns string
	for row := range list.Descendants() {
		if row.Type != html.ElementNode || row.Data != "tr" {
			continue
		}
		for cell := range row.Descendants() {
			classes := strings.Fields(attribute(cell, "class"))
			if cell.Data == "td" && slices.Contains(classes, "tc") {
				ns = strings.ToLower(strings.TrimSpace(strings.TrimRight(elementText(cell), ":")))
			}
			if ns == "" || cell.Data != "div" || !slices.ContainsFunc(classes, func(c string) bool { return strings.HasPrefix(c, "gt") }) {
				continue
			}
			for name := range strings.SplitSeq(elementText(cell), "|") {
				if name = strings.TrimSpace(name); name != "" {
					page.tags = append(page.tags, TagKey{ns, name})
				}
			}
		}
	}
	return page, nil
}
