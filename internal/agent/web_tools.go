package agent

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"voice-agent-system/internal/provider"
)

const (
	webRequestTimeout = 20 * time.Second
	maxWebResponse    = 2 << 20
	maxWebText        = 60000
)

// DefaultWebToolRegistry returns the network tools used by automations and
// ordinary conversations. The tools run in the API process so a web client
// does not need direct network access or provider-specific browser code.
func DefaultWebToolRegistry() []Tool {
	client := &http.Client{Transport: http.DefaultTransport, Timeout: webRequestTimeout}
	return []Tool{
		searchWebTool{client: client},
		fetchURLTool{client: client},
	}
}

type searchWebTool struct{ client *http.Client }

func (searchWebTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{
		Name:        "search_web",
		Description: "Search current internet news and web results. Returns titles, sources, publication times, snippets, and URLs for follow-up reading.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"},"max_results":{"type":"integer","minimum":1,"maximum":10}},"required":["query"]}`),
	}
}

func (t searchWebTool) Execute(ctx context.Context, arguments json.RawMessage) (string, error) {
	var input struct {
		Query      string `json:"query"`
		MaxResults int    `json:"max_results"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", fmt.Errorf("search_web arguments: %w", err)
	}
	input.Query = strings.TrimSpace(input.Query)
	if input.Query == "" {
		return "", errors.New("search_web: query is required")
	}
	if input.MaxResults <= 0 || input.MaxResults > 10 {
		input.MaxResults = 6
	}

	items, engine, err := t.search(ctx, input.Query, input.MaxResults)
	if err != nil {
		return "", err
	}
	if len(items) == 0 {
		return "", fmt.Errorf("search_web: no results for %q", input.Query)
	}
	_ = engine
	result := map[string]any{
		"query":        input.Query,
		"fetched_at":   time.Now().UTC().Format(time.RFC3339),
		"result_count": len(items),
		"results":      items,
	}
	encoded, err := json.Marshal(result)
	return string(encoded), err
}

// search tries the engines in order and returns the first non-empty result
// set. Bing's RSS endpoint is the primary source (structured, no scraping);
// the so.com HTML SERP is the fallback for regions where Bing retired RSS
// and answers with an HTML page instead (xml.Unmarshal then fails).
func (t searchWebTool) search(ctx context.Context, query string, maxResults int) ([]webSearchResult, string, error) {
	items, err := t.searchBingRSS(ctx, query)
	if err != nil {
		items, serr := t.searchSoHTML(ctx, query, maxResults)
		if serr != nil {
			return nil, "", fmt.Errorf("search_web: bing rss: %v; so.com html: %v", err, serr)
		}
		return items, "so.com", nil
	}
	if len(items) == 0 {
		items, err := t.searchSoHTML(ctx, query, maxResults)
		if err != nil {
			return nil, "", fmt.Errorf("search_web: bing rss returned no items; so.com html: %v", err)
		}
		return items, "so.com", nil
	}
	if len(items) > maxResults {
		items = items[:maxResults]
	}
	return items, "bing rss", nil
}

func (t searchWebTool) searchBingRSS(ctx context.Context, query string) ([]webSearchResult, error) {
	endpoint := "https://www.bing.com/news/search?q=" + url.QueryEscape(query) + "&format=rss"
	requestCtx, cancel := context.WithTimeout(ctx, webRequestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/rss+xml, application/xml, text/xml")
	request.Header.Set("User-Agent", "AgentWorkbench/1.0 (web search)")
	client := t.client
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("request: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %s", response.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxWebResponse))
	if err != nil {
		return nil, fmt.Errorf("response: %w", err)
	}
	var feed bingNewsRSS
	if err := xml.Unmarshal(raw, &feed); err != nil {
		return nil, fmt.Errorf("decode RSS: %w", err)
	}
	items := make([]webSearchResult, 0, len(feed.Channel.Items))
	for _, item := range feed.Channel.Items {
		if strings.TrimSpace(item.Link) == "" {
			continue
		}
		items = append(items, webSearchResult{
			Title:       cleanWebText(item.Title),
			URL:         strings.TrimSpace(item.Link),
			Snippet:     cleanWebText(item.Description),
			PublishedAt: strings.TrimSpace(item.PubDate),
			Source:      strings.TrimSpace(item.Source),
		})
	}
	return items, nil
}

// searchSoHTML queries so.com's web SERP and extracts result blocks. The
// anchors (li.res-list, h3.res-title with data-mdurl holding the real
// destination, res-list-summary/res-desc snippets) were verified against
// live pages; data-mdurl matters because the href is a so.com redirect.
func (t searchWebTool) searchSoHTML(ctx context.Context, query string, maxResults int) ([]webSearchResult, error) {
	endpoint := "https://www.so.com/s?q=" + url.QueryEscape(query)
	requestCtx, cancel := context.WithTimeout(ctx, webRequestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "text/html, application/xhtml+xml")
	request.Header.Set("User-Agent", browserUserAgent)
	request.Header.Set("Accept-Language", "zh-CN,zh;q=0.9, en;q=0.8")
	client := t.client
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("request: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %s", response.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxWebResponse))
	if err != nil {
		return nil, fmt.Errorf("response: %w", err)
	}
	return parseSoSERP(string(raw), maxResults), nil
}

func parseSoSERP(body string, maxResults int) []webSearchResult {
	blocks := soResultBlockPattern.FindAllStringSubmatch(body, -1)
	items := make([]webSearchResult, 0, min(maxResults, len(blocks)))
	for _, block := range blocks {
		title := soResultTitlePattern.FindStringSubmatch(block[1])
		if title == nil {
			continue
		}
		link := html.UnescapeString(title[2])
		if md := soResultRealURLPattern.FindStringSubmatch(block[1]); md != nil {
			link = html.UnescapeString(md[1])
		}
		link = strings.TrimSpace(link)
		if link == "" || !strings.HasPrefix(link, "http") {
			continue
		}
		snippet := ""
		if s := soResultSnippetPattern.FindStringSubmatch(block[1]); s != nil {
			snippet = cleanWebText(s[1])
		}
		source := ""
		if c := soResultSourcePattern.FindStringSubmatch(block[1]); c != nil {
			// cite hosts are broken up by highlight tags; drop the gaps so
			// "www.<b>aliyun</b>.com" becomes "www.aliyun.com".
			source = webTagPattern.ReplaceAllString(c[1], "")
			source = strings.TrimSpace(html.UnescapeString(webSpacePattern.ReplaceAllString(source, " ")))
		}
		items = append(items, webSearchResult{
			Title:   cleanWebText(title[3]),
			URL:     link,
			Snippet: snippet,
			Source:  source,
		})
		if len(items) >= maxResults {
			break
		}
	}
	return items
}

type fetchURLTool struct{ client *http.Client }

func (fetchURLTool) Definition() provider.ToolDefinition {
	return provider.ToolDefinition{
		Name:        "fetch_url",
		Description: "Read the current text content of a public HTTP or HTTPS web page. Use a URL returned by search_web to verify details and cite the source.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"url":{"type":"string"},"max_chars":{"type":"integer","minimum":1000,"maximum":60000}},"required":["url"]}`),
	}
}

func (t fetchURLTool) Execute(ctx context.Context, arguments json.RawMessage) (string, error) {
	var input struct {
		URL      string `json:"url"`
		MaxChars int    `json:"max_chars"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "", fmt.Errorf("fetch_url arguments: %w", err)
	}
	input.URL = strings.TrimSpace(input.URL)
	if input.MaxChars <= 0 || input.MaxChars > maxWebText {
		input.MaxChars = maxWebText
	}
	parsed, err := url.Parse(input.URL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", errors.New("fetch_url: only public http(s) URLs are supported")
	}
	if err := validatePublicHost(ctx, parsed.Hostname()); err != nil {
		return "", err
	}
	requestCtx, cancel := context.WithTimeout(ctx, webRequestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("Accept", "text/html, text/plain, application/xhtml+xml")
	request.Header.Set("User-Agent", "AgentWorkbench/1.0 (web reader)")
	client := t.client
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return "", fmt.Errorf("fetch_url request: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("fetch_url: HTTP %s", response.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxWebResponse))
	if err != nil {
		return "", fmt.Errorf("fetch_url response: %w", err)
	}
	text := cleanWebText(string(raw))
	if len(text) > input.MaxChars {
		text = text[:input.MaxChars] + "\n[content truncated]"
	}
	result, err := json.Marshal(map[string]any{
		"url":          parsed.String(),
		"fetched_at":   time.Now().UTC().Format(time.RFC3339),
		"content":      text,
		"content_type": response.Header.Get("Content-Type"),
	})
	return string(result), err
}

type bingNewsRSS struct {
	Channel struct {
		Items []bingNewsItem `xml:"item"`
	} `xml:"channel"`
}

type bingNewsItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	Description string `xml:"description"`
	PubDate     string `xml:"pubDate"`
	Source      string `xml:"source"`
}

type webSearchResult struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	Source      string `json:"source,omitempty"`
	PublishedAt string `json:"published_at,omitempty"`
	Snippet     string `json:"snippet,omitempty"`
}

var (
	webTagPattern     = regexp.MustCompile(`(?is)<[^>]+>`)
	webNoisePattern   = regexp.MustCompile(`(?is)<script[^>]*>.*?</script>|<style[^>]*>.*?</style>|<noscript[^>]*>.*?</noscript>|<svg[^>]*>.*?</svg>`)
	webSpacePattern   = regexp.MustCompile(`[\t\r\n ]+`)
	webPunctuationGap = regexp.MustCompile(`\s+([,.!?;:])`)

	// so.com SERP anchors. li.res-list blocks hold one result each; the h3
	// title anchor's href is a so.com redirect while data-mdurl carries the
	// real destination. Snippets live in res-list-summary/res-desc; the cite
	// element holds the display source host.
	soResultBlockPattern   = regexp.MustCompile(`(?is)<li[^>]*class="res-list[^"]*"[^>]*>(.*?)</li>`)
	soResultTitlePattern   = regexp.MustCompile(`(?is)<h3[^>]*>\s*<a[^>]*href="([^"]+)"[^>]*data-mdurl="([^"]+)"[^>]*>(.*?)</a>`)
	soResultRealURLPattern = regexp.MustCompile(`(?is)data-mdurl="([^"]+)"`)
	soResultSnippetPattern = regexp.MustCompile(`(?is)<(?:p|span)[^>]*class="[^"]*(?:res-list-summary|res-desc)[^"]*"[^>]*>(.*?)</(?:p|span)>`)
	soResultSourcePattern  = regexp.MustCompile(`(?is)<cite[^>]*>(.*?)</cite>`)

	// browserUserAgent: SERP endpoints treat non-browser agents as bots and
	// serve captchas or empty shells; a desktop Chrome UA gets the plain HTML.
	browserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36"
)

func cleanWebText(value string) string {
	value = webNoisePattern.ReplaceAllString(value, " ")
	value = webTagPattern.ReplaceAllString(value, " ")
	value = html.UnescapeString(value)
	value = strings.ReplaceAll(value, "\u00a0", " ")
	value = webSpacePattern.ReplaceAllString(value, " ")
	value = webPunctuationGap.ReplaceAllString(value, "$1")
	return strings.TrimSpace(value)
}

func validatePublicHost(ctx context.Context, host string) error {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return errors.New("fetch_url: local hosts are not allowed")
	}
	if ip := net.ParseIP(host); ip != nil {
		if isPrivateIP(ip) {
			return errors.New("fetch_url: private network addresses are not allowed")
		}
		return nil
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIP(lookupCtx, "ip", host)
	if err != nil {
		return fmt.Errorf("fetch_url: resolve host: %w", err)
	}
	for _, ip := range ips {
		if isPrivateIP(ip) {
			return errors.New("fetch_url: private network addresses are not allowed")
		}
	}
	return nil
}

func isPrivateIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
