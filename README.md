# Web Proxy Site

通过本服务的服务器网络访问其它网站。提供一个简单网页输入 URL，并通过代理获取并重写页面中的链接，继续在本代理内浏览。

## 使用

```bash
npm install
npm start
# 默认在 http://localhost:3000
```

- 访问首页输入完整 URL（含 http/https）。
- 或直接访问 `/go?url=https://example.com`

## 说明
- 基于 Node.js + Express + node-fetch。
- 对响应头做了基础清理，移除常见安全限制头与压缩相关头。
- 对 HTML 内容进行解析并重写 `a/link/script/img/form` 等资源链接为本代理地址。
- 非 HTML 内容直接透传（流式）。
- 处理 30x 跳转并重写 `Location`。

## 注意
- 仅用于学习/调试网络连通性；请遵守目标站点的使用条款与法律法规。
- 对于复杂网站（强 CSP、前端路由、复杂脚本注入等）可能存在兼容性限制。
