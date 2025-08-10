const express = require('express');
const fetch = require('node-fetch');
const morgan = require('morgan');
const cheerio = require('cheerio');
const { URL } = require('url');

const app = express();
const PORT = process.env.PORT || 3000;
const PUBLIC_BASE_URL = process.env.PUBLIC_BASE_URL || process.env.APP_BASE_URL || process.env.APP_DOMAIN || process.env.DOMAIN || '';

// Respect reverse proxy headers like X-Forwarded-Proto / X-Forwarded-Host
app.set('trust proxy', true);

app.use(morgan('dev'));
// Capture raw body for forwarding; we'll parse target URL ourselves
app.use((req, res, next) => {
  const chunks = [];
  req.on('data', (chunk) => chunks.push(chunk));
  req.on('end', () => {
    req.rawBody = Buffer.concat(chunks);
    next();
  });
});

// Simple homepage with a form
app.get('/', (req, res) => {
  res.type('html').send(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>Server Web Proxy</title>
<style>
  body { font-family: system-ui, -apple-system, Segoe UI, Roboto, Helvetica, Arial, sans-serif; margin: 0; padding: 0; background: #0f172a; color: #e2e8f0; }
  header { padding: 32px 16px; text-align: center; }
  h1 { margin: 0 0 8px; font-size: 28px; }
  p { margin: 0; color: #94a3b8; }
  main { max-width: 900px; margin: 24px auto; padding: 0 16px; }
  form { display: flex; gap: 8px; }
  input[type=url] { flex: 1; padding: 12px 14px; border-radius: 10px; border: 1px solid #334155; background: #0b1220; color: #e2e8f0; }
  button { padding: 12px 16px; border-radius: 10px; border: 0; background: #22c55e; color: #00140a; font-weight: 700; cursor: pointer; }
  button:hover { background: #16a34a; }
  .hint { margin-top: 12px; color: #94a3b8; font-size: 14px; }
  .card { background: #0b1220; border: 1px solid #334155; border-radius: 12px; padding: 16px; margin-top: 24px; }
  a { color: #60a5fa; }
</style>
</head>
<body>
<header>
  <h1>Server Web Proxy</h1>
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
</html>`);
});

// Health check for container orchestrators
app.get('/healthz', (req, res) => {
  res.type('text/plain').send('ok');
});

function sanitizeHeadersForClient(originalHeaders) {
  const headers = {};
  for (const [key, value] of originalHeaders.entries()) {
    const lower = key.toLowerCase();
    if (['content-security-policy', 'x-frame-options', 'x-content-type-options', 'strict-transport-security', 'content-encoding', 'transfer-encoding', 'content-length'].includes(lower)) {
      continue;
    }
    headers[key] = value;
  }
  // Ensure CORS for our UI usage
  headers['Access-Control-Allow-Origin'] = '*';
  headers['Access-Control-Allow-Credentials'] = 'false';
  return headers;
}

function isHtml(contentType) {
  return contentType && contentType.toLowerCase().includes('text/html');
}

function absolutizeUrl(baseUrl, relative) {
  try { return new URL(relative, baseUrl).toString(); } catch { return relative; }
}

function getSelfOrigin(req) {
  const envOriginRaw = (PUBLIC_BASE_URL || '').trim();
  if (envOriginRaw) {
    try {
      const parsed = new URL(envOriginRaw);
      // Normalize to protocol + host (drop path/query if any)
      return `${parsed.protocol}//${parsed.host}`.replace(/\/+$/, '');
    } catch {
      // Fallback: trust the provided string and trim trailing slash
      return envOriginRaw.replace(/\/+$/, '');
    }
  }

  const forwardedProto = (req.headers['x-forwarded-proto'] || '').split(',')[0].trim();
  const proto = forwardedProto || req.protocol;
  const forwardedHost = (req.headers['x-forwarded-host'] || '').split(',')[0].trim();
  const host = forwardedHost || req.get('host');
  return `${proto}://${host}`;
}

function rewriteHtml(html, baseTargetUrl, selfOrigin) {
  const $ = cheerio.load(html, { decodeEntities: false });
  const rewriteAttr = (el, attr) => {
    const val = $(el).attr(attr);
    if (!val) return;
    const abs = absolutizeUrl(baseTargetUrl, val);
    const proxied = `${selfOrigin}/go?url=${encodeURIComponent(abs)}`;
    $(el).attr(attr, proxied);
  };

  $('a[href]').each((_, el) => rewriteAttr(el, 'href'));
  $('link[href]').each((_, el) => rewriteAttr(el, 'href'));
  $('script[src]').each((_, el) => rewriteAttr(el, 'src'));
  $('img[src]').each((_, el) => rewriteAttr(el, 'src'));
  $('form[action]').each((_, el) => rewriteAttr(el, 'action'));

  // Set a base to help relative links
  if ($('base').length === 0) {
    $('head').prepend(`<base href="${selfOrigin}/go?url=${encodeURIComponent(baseTargetUrl)}">`);
  }

  return $.html();
}

function parseTargetUrl(req) {
  let urlParam = null;
  if (req.method === 'GET') {
    urlParam = req.query && req.query.url;
  } else {
    const contentType = (req.headers['content-type'] || '').toLowerCase();
    const raw = req.rawBody || Buffer.alloc(0);
    if (contentType.includes('application/x-www-form-urlencoded')) {
      const params = new URLSearchParams(raw.toString());
      urlParam = params.get('url');
    } else if (contentType.includes('application/json')) {
      try {
        const json = JSON.parse(raw.toString() || '{}');
        urlParam = json && json.url;
      } catch {
        urlParam = null;
      }
    }
  }
  if (!urlParam) return null;
  try {
    const parsed = new URL(urlParam);
    if (!['http:', 'https:'].includes(parsed.protocol)) return null;
    return parsed.toString();
  } catch {
    return null;
  }
}

async function forwardRequest(req, targetUrl) {
  const method = req.method;
  const headers = { ...req.headers };
  delete headers['host'];
  delete headers['accept-encoding'];
  delete headers['content-length'];
  delete headers['connection'];

  let body;
  if (method !== 'GET' && method !== 'HEAD') {
    body = req.rawBody && req.rawBody.length ? req.rawBody : undefined;
  }

  const response = await fetch(targetUrl, {
    method,
    headers,
    body,
    redirect: 'manual',
  });
  return response;
}

// (rawBody captured above)

app.all('/go', async (req, res) => {
  const targetUrl = parseTargetUrl(req);
  if (!targetUrl) {
    return res.status(400).type('text/plain').send('Invalid or missing url parameter');
  }

  try {
    const upstream = await forwardRequest(req, targetUrl);
    const contentType = upstream.headers.get('content-type') || '';
    const location = upstream.headers.get('location');

    // Handle redirects by rewriting Location
    if (location && upstream.status >= 300 && upstream.status < 400) {
      const absLocation = absolutizeUrl(targetUrl, location);
      const proxiedLocation = `/go?url=${encodeURIComponent(absLocation)}`;
      return res.redirect(upstream.status, proxiedLocation);
    }

    const headers = sanitizeHeadersForClient(upstream.headers);

    if (isHtml(contentType)) {
      const text = await upstream.text();
      const selfOrigin = getSelfOrigin(req);
      const rewritten = rewriteHtml(text, targetUrl, selfOrigin);
      res.set(headers);
      return res.status(upstream.status).type('html').send(rewritten);
    }

    // Stream non-HTML content as-is
    res.set(headers);
    res.status(upstream.status);
    upstream.body.pipe(res);
  } catch (err) {
    console.error(err);
    res.status(502).type('text/plain').send('Bad gateway: ' + err.message);
  }
});

app.listen(PORT, () => {
  const localUrl = `http://localhost:${PORT}`;
  if (PUBLIC_BASE_URL) {
    console.log(`Web proxy (behind proxy) public base: ${PUBLIC_BASE_URL}`);
  }
  console.log(`Web proxy running on ${localUrl}`);
});
