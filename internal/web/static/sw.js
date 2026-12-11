// 听缠 Service Worker：页面和接口都走“网络优先、离线用缓存”。
// - 静态文件服务端是 no-cache + ETag，在线时总拿最新版本，不需要手动升级版本号；
// - GET /api/* 在线时把成功结果存一份，离线时返回最近一次的结果，并加上 X-SW-Cache 头（缓存时间）；
// - 非 GET 请求（保存、刷新、回放等）不经过缓存，离线时直接失败。
const SHELL = "tc-shell", API = "tc-api";
const FILES = ["./", "index.html", "app.css", "app.js", "chart.js", "vendor/lightweight-charts.js", "manifest.webmanifest", "icon.svg", "icon-192.png"];

self.addEventListener("install", e => {
  e.waitUntil(caches.open(SHELL).then(c => c.addAll(FILES)).then(() => self.skipWaiting()));
});
self.addEventListener("activate", e => e.waitUntil(self.clients.claim()));

self.addEventListener("message", e => {
  if (e.data === "clear-api") caches.delete(API); // 退出登录时清掉接口缓存
});

self.addEventListener("fetch", e => {
  const r = e.request, u = new URL(r.url);
  if (r.method !== "GET" || u.origin !== location.origin) return;
  const api = u.pathname.includes("/api/");
  e.respondWith(fetch(r).then(res => {
    if (res.ok) {
      const copy = res.clone();
      if (api) {
        // 记下缓存时间，离线时告诉页面数据是什么时候的
        copy.blob().then(b => caches.open(API).then(c => c.put(r, new Response(b, {headers: {"Content-Type": res.headers.get("Content-Type") || "application/json", "X-SW-Time": new Date().toISOString()}}))));
      } else {
        caches.open(SHELL).then(c => c.put(r.mode === "navigate" ? "./" : r, copy));
      }
    }
    return res;
  }).catch(async () => {
    if (api) {
      const hit = await caches.match(r, {cacheName: API});
      if (hit) {
        const h = new Headers(hit.headers);
        h.set("X-SW-Cache", hit.headers.get("X-SW-Time") || "");
        return new Response(await hit.blob(), {status: 200, headers: h});
      }
      return new Response(JSON.stringify({error: "离线，且没有缓存的数据"}), {status: 503, headers: {"Content-Type": "application/json"}});
    }
    return (await caches.match(r.mode === "navigate" ? "./" : r, {cacheName: SHELL})) || (await caches.match(r)) || Response.error();
  }));
});
