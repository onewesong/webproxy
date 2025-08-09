package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "3001"
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", handleHome)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("/go", handleProxy)

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           logging(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("Go web proxy running on http://localhost:%s", port)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start))
	})
}

func handleHome(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>Server Web Proxy (Go)</title>
<style>
body{font-family:system-ui,-apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;margin:0;padding:0;background:#0f172a;color:#e2e8f0}
header{padding:32px 16px;text-align:center}
h1{margin:0 0 8px;font-size:28px}
p{margin:0;color:#94a3b8}
main{max-width:900px;margin:24px auto;padding:0 16px}
form{display:flex;gap:8px}
input[type=url]{flex:1;padding:12px 14px;border-radius:10px;border:1px solid #334155;background:#0b1220;color:#e2e8f0}
button{padding:12px 16px;border-radius:10px;border:0;background:#22c55e;color:#00140a;font-weight:700;cursor:pointer}
button:hover{background:#16a34a}
.hint{margin-top:12px;color:#94a3b8;font-size:14px}
.card{background:#0b1220;border:1px solid #334155;border-radius:12px;padding:16px;margin-top:24px}
a{color:#60a5fa}
</style>
</head>
<body>
<header>
  <h1>Server Web Proxy (Go)</h1>
  <p>通过此服务器的网络来访问其它站点</p>
</header>
<main>
  <form action="/go" method="GET">
    <input type="url" name="url" placeholder="例如：https://example.com" required />
    <button type="submit">前往</button>
  </form>
  <div class="hint">支持 GET 和表单 POST。外链将被重写为通过本代理访问。</div>
  <div class="card">
    <strong>用法</strong>
    <ul>
      <li>在上方输入完整 URL（含 http/https）。</li>
      <li>或直接访问 <code>/go?url=https://example.com</code></li>
    </ul>
  </div>
</main>
</body>
</html>`)
}

func handleProxy(w http.ResponseWriter, r *http.Request) {
	targetURL := extractTargetURL(r)
	if targetURL == "" {
		http.Error(w, "Invalid or missing url parameter", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, r.Method, targetURL, getBodyReader(r))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	// copy headers but drop hop-by-hop and encoding/length
	for k, vv := range r.Header {
		lk := strings.ToLower(k)
		if lk == "host" || lk == "accept-encoding" || lk == "content-length" || lk == "connection" {
			continue
		}
		for _, v := range vv {
			req.Header.Add(k, v)
		}
	}

	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	// handle redirect with rewritten Location
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		loc := resp.Header.Get("Location")
		if loc != "" {
			abs := absolutize(targetURL, loc)
			proxied := "/go?url=" + url.QueryEscape(abs)
			w.Header().Set("Location", proxied)
			http.Error(w, http.StatusText(resp.StatusCode), resp.StatusCode)
			return
		}
	}

	copySafeHeaders(w, resp.Header)

	contentType := resp.Header.Get("Content-Type")
	if strings.Contains(strings.ToLower(contentType), "text/html") {
		buf, _ := io.ReadAll(resp.Body)
		rewritten := rewriteHTML(buf, targetURL, selfOrigin(r))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(resp.StatusCode)
		w.Write(rewritten)
		return
	}

	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}

func getBodyReader(r *http.Request) io.Reader {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return nil
	}
	if r.Body == nil {
		return nil
	}
	// Read-and-replay body
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	return bytes.NewReader(b)
}

func copySafeHeaders(w http.ResponseWriter, h http.Header) {
	for k, vv := range h {
		lk := strings.ToLower(k)
		if lk == "content-security-policy" || lk == "x-frame-options" || lk == "x-content-type-options" || lk == "strict-transport-security" || lk == "content-encoding" || lk == "transfer-encoding" || lk == "content-length" {
			continue
		}
		for _, v := range vv {
			w.Header().Add(k, v)
		}
	}
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Credentials", "false")
}

func extractTargetURL(r *http.Request) string {
	if r.Method == http.MethodGet {
		return r.URL.Query().Get("url")
	}
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	bodyBytes, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewBuffer(bodyBytes))
	if strings.Contains(ct, "application/x-www-form-urlencoded") {
		v, _ := url.ParseQuery(string(bodyBytes))
		return v.Get("url")
	}
	if strings.Contains(ct, "application/json") {
		// naive parse: look for "url":"..."
		s := string(bodyBytes)
		start := strings.Index(s, "\"url\"")
		if start >= 0 {
			after := s[start+5:]
			q1 := strings.Index(after, "\"")
			if q1 >= 0 {
				rest := after[q1+1:]
				q2 := strings.Index(rest, "\"")
				if q2 >= 0 {
					return rest[:q2]
				}
			}
		}
	}
	return ""
}

func absolutize(baseStr, rel string) string {
	u, err := url.Parse(rel)
	if err == nil && u.IsAbs() {
		return u.String()
	}
	base, err := url.Parse(baseStr)
	if err != nil {
		return rel
	}
	return base.ResolveReference(&url.URL{Path: rel, RawQuery: u.RawQuery, Fragment: u.Fragment}).String()
}

func rewriteHTML(html []byte, baseTargetURL, self string) []byte {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(html))
	if err != nil {
		return html
	}
	rewriter := func(i int, s *goquery.Selection, attr string) {
		if val, exists := s.Attr(attr); exists {
			abs := absolutize(baseTargetURL, val)
			proxied := self + "/go?url=" + url.QueryEscape(abs)
			s.SetAttr(attr, proxied)
		}
	}
	doc.Find("a[href]").Each(func(i int, s *goquery.Selection) { rewriter(i, s, "href") })
	doc.Find("link[href]").Each(func(i int, s *goquery.Selection) { rewriter(i, s, "href") })
	doc.Find("script[src]").Each(func(i int, s *goquery.Selection) { rewriter(i, s, "src") })
	doc.Find("img[src]").Each(func(i int, s *goquery.Selection) { rewriter(i, s, "src") })
	doc.Find("form[action]").Each(func(i int, s *goquery.Selection) { rewriter(i, s, "action") })

	// add <base> if missing
	if doc.Find("base").Length() == 0 {
		doc.Find("head").PrependHtml(fmt.Sprintf(`<base href="%s/go?url=%s">`, self, url.QueryEscape(baseTargetURL)))
	}

	buf := &bytes.Buffer{}
	doc.Find("html").Each(func(i int, s *goquery.Selection) {}) // keep doc populated
	_ = goquery.Render(buf, doc.Selection)
	return buf.Bytes()
}

func selfOrigin(r *http.Request) string {
	proto := r.Header.Get("X-Forwarded-Proto")
	if proto == "" {
		if r.TLS != nil { proto = "https" } else { proto = "http" }
	}
	host := r.Host
	return proto + "://" + host
}
