package agent

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCleanWebTextRemovesMarkupAndNoise(t *testing.T) {
	value := cleanWebText(`<article><h1>标题</h1><script>alert(1)</script><p>今天&nbsp;有&nbsp;更新。</p></article>`)
	if value != "标题 今天 有 更新。" {
		t.Fatalf("cleaned text = %q", value)
	}
}

func TestSearchWebToolDecodesRSS(t *testing.T) {
	var feed bingNewsRSS
	if err := xml.Unmarshal([]byte(`<?xml version="1.0"?><rss><channel><item><title>实时标题</title><link>https://example.com/news</link><description><![CDATA[摘要 <b>内容</b>]]></description><pubDate>Sat, 14 Nov 2026 08:00:00 GMT</pubDate><source>Example</source></item></channel></rss>`), &feed); err != nil {
		t.Fatal(err)
	}
	if len(feed.Channel.Items) != 1 || feed.Channel.Items[0].Title != "实时标题" {
		t.Fatalf("decoded RSS = %#v", feed.Channel.Items)
	}
	if cleanWebText(feed.Channel.Items[0].Description) != "摘要 内容" {
		t.Fatalf("RSS description cleanup = %q", cleanWebText(feed.Channel.Items[0].Description))
	}
}

func TestDefaultToolRegistryIncludesWebTools(t *testing.T) {
	registry := DefaultToolRegistry()
	if _, ok := registry.tools["search_web"]; !ok {
		t.Fatal("search_web is not registered")
	}
	if _, ok := registry.tools["fetch_url"]; !ok {
		t.Fatal("fetch_url is not registered")
	}
}

// soSERPFixture is a trimmed copy of a live so.com results page: two
// li.res-list blocks with redirect hrefs, data-mdurl real destinations,
// res-list-summary snippets, and cite sources.
const soSERPFixture = `<html><body><ul>
<li class="res-list" data-result-type="richsum"><h3 class="res-title"><a href="https://www.so.com/link?m=abc" data-mdurl="https://www.aliyun.com/product/yunxiao" target="_blank"><em>云效</em> - 企业级一站式DevOps研发协同平台 - <em>阿里云</em></a></h3><div class="res-comm-con"><span class="res-list-summary" data-result-summary><em>云效</em>是<em>阿里云</em>企业级一站式研发协同平台,提供从需求到发布的完整DevOps工具链。</span><p class="g-linkinfo"><cite><a href="https://www.so.com/link?m=def">www.<b>aliyun</b>.com</a></cite></p></div></li>
<li class="res-list"><h3 class="res-title"><a href="https://www.so.com/link?m=ghi" data-mdurl="https://developer.aliyun.com/ask/128480" target="_blank"><em>阿里云效</em>是做什么?_问答</a></h3><p class="res-desc">一站式企业协同研发云,源于阿里巴巴的工程实践。</p></li>
<li class="res-list"><h3 class="res-title"><a href="https://www.so.com/link?m=relative" target="_blank">无真实链接的结果</a></h3></li>
</ul></body></html>`

func TestParseSoSERP(t *testing.T) {
	items := parseSoSERP(soSERPFixture, 10)
	if len(items) != 2 {
		t.Fatalf("parsed %d items, want 2: %#v", len(items), items)
	}
	first := items[0]
	if first.Title != "云效 - 企业级一站式DevOps研发协同平台 - 阿里云" {
		t.Fatalf("title = %q", first.Title)
	}
	if first.URL != "https://www.aliyun.com/product/yunxiao" {
		t.Fatalf("url should come from data-mdurl, got %q", first.URL)
	}
	if !strings.Contains(first.Snippet, "DevOps工具链") {
		t.Fatalf("snippet = %q", first.Snippet)
	}
	if first.Source != "www.aliyun.com" {
		t.Fatalf("source = %q", first.Source)
	}
	if items[1].URL != "https://developer.aliyun.com/ask/128480" {
		t.Fatalf("second url = %q", items[1].URL)
	}
	if !strings.Contains(items[1].Snippet, "工程实践") {
		t.Fatalf("second snippet (res-desc) = %q", items[1].Snippet)
	}
	if capped := parseSoSERP(soSERPFixture, 1); len(capped) != 1 {
		t.Fatalf("maxResults cap failed: %d", len(capped))
	}
}

// TestSearchWebToolFallsBackToSERP: Bing's RSS endpoint serves an HTML page
// (region-dependent), which is exactly the regression that produced
// "decode RSS: XML syntax error". The fallback must return so.com results.
func TestSearchWebToolFallsBackToSERP(t *testing.T) {
	bing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!DOCTYPE html><html><head><meta http-equiv="refresh" content="0;url=/"></head></html>`))
	}))
	defer bing.Close()
	so := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") != "云效" {
			t.Errorf("so.com query = %q", r.URL.Query().Get("q"))
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(soSERPFixture))
	}))
	defer so.Close()

	tool := searchWebTool{client: &http.Client{Transport: rewriteTransport{bingURL: bing.URL, soURL: so.URL}}}
	raw, err := tool.Execute(context.Background(), json.RawMessage(`{"query":"云效","max_results":5}`))
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		ResultCount int               `json:"result_count"`
		Results     []webSearchResult `json:"results"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.ResultCount != 2 {
		t.Fatalf("result_count = %d, want 2 (so.com fallback)", payload.ResultCount)
	}
	if payload.Results[0].URL != "https://www.aliyun.com/product/yunxiao" {
		t.Fatalf("first fallback url = %q", payload.Results[0].URL)
	}
}

func TestSearchWebToolUsesRSSWhenAvailable(t *testing.T) {
	bing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write([]byte(`<?xml version="1.0"?><rss><channel><item><title>实时标题</title><link>https://example.com/news</link><description>摘要</description><source>Example</source></item></channel></rss>`))
	}))
	defer bing.Close()
	tool := searchWebTool{client: &http.Client{Transport: rewriteTransport{bingURL: bing.URL, soURL: "http://fallback.invalid"}}}
	raw, err := tool.Execute(context.Background(), json.RawMessage(`{"query":"anything"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, "https://example.com/news") {
		t.Fatalf("expected RSS result, got %s", raw)
	}
}

// rewriteTransport rewrites the engine hosts so the fallback chain can be
// exercised against httptest servers instead of the live internet.
type rewriteTransport struct {
	bingURL, soURL string
}

func (t rewriteTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	// httptest URLs are always scheme://host with no path components.
	scheme, host, found := strings.Cut(t.soURL, "://")
	if strings.Contains(request.URL.Host, "bing.com") {
		scheme, host, _ = strings.Cut(t.bingURL, "://")
		found = true
	}
	if !found {
		return nil, errInvalidTestURL
	}
	replaced := request.Clone(request.Context())
	replaced.URL.Scheme = scheme
	replaced.URL.Host = host
	return http.DefaultTransport.RoundTrip(replaced)
}

var errInvalidTestURL = errors.New("invalid test url")
