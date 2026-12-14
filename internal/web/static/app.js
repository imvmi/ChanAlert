// 听缠 ChanAlert 前端：单页应用，hash 路由。模块：监控、信号、回放、设置（图表从监控卡片进入）。
"use strict";
const $ = (s, el = document) => el.querySelector(s);
const $$ = (s, el = document) => [...el.querySelectorAll(s)];
const esc = s => String(s ?? "").replace(/[&<>"']/g, c => ({"&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;"}[c]));
const css = n => getComputedStyle(document.documentElement).getPropertyValue(n).trim();

// ---------- 图标（线条风格） ----------
const ICONS = {
  watch: '<path d="M3 3v18h18"/><path d="m7 15 4-4 3 3 6-7"/>',
  signals: '<path d="M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9"/><path d="M10.3 21a1.94 1.94 0 0 0 3.4 0"/>',
  replay: '<path d="M3 12a9 9 0 1 0 3-6.7L3 8"/><path d="M3 3v5h5"/><path d="M12 7v5l3 2"/>',
  settings: '<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06A1.65 1.65 0 0 0 4.68 15a1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06A1.65 1.65 0 0 0 9 4.68a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06A1.65 1.65 0 0 0 19.4 9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  refresh: '<path d="M21 12a9 9 0 0 1-15.5 6.2L3 16"/><path d="M3 12a9 9 0 0 1 15.5-6.2L21 8"/><path d="M21 3v5h-5M3 21v-5h5"/>',
  logout: '<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><path d="m16 17 5-5-5-5M21 12H9"/>',
  x: '<path d="M18 6 6 18M6 6l12 12"/>',
  search: '<circle cx="11" cy="11" r="7"/><path d="m21 21-4.3-4.3"/>',
  chart: '<path d="M8 4v16M8 7H6v9h2M16 4v16M16 9h-2v6h2"/>',
  trash: '<path d="M3 6h18M8 6V4h8v2M19 6l-1 14H6L5 6"/>',
  edit: '<path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4z"/>',
  back: '<path d="m15 18-6-6 6-6"/>',
  inbox: '<path d="M22 12h-6l-2 3h-4l-2-3H2"/><path d="M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z"/>',
  play: '<path d="m6 3 14 9-14 9z"/>',
  filter: '<path d="M3 5h18M6 12h12M10 19h4"/>',
};
const icon = n => `<svg class="i" viewBox="0 0 24 24">${ICONS[n] || ""}</svg>`;

// ---------- 通用 ----------
function toast(msg) {
  const t = $("#toast");
  t.textContent = msg;
  t.classList.add("on");
  clearTimeout(t._h);
  t._h = setTimeout(() => t.classList.remove("on"), 3200);
}
async function api(path, opt = {}) {
  const r = await fetch(path.replace(/^\//, ""), {headers: {"Content-Type": "application/json"}, credentials: "same-origin", ...opt, body: opt.body ? JSON.stringify(opt.body) : undefined});
  const j = await r.json().catch(() => ({}));
  offline(r.headers.get("X-SW-Cache"));
  if (r.status === 401 && path !== "/api/login") { showLogin(); throw new Error("需要登录"); }
  if (!r.ok) throw new Error(j.error || r.statusText);
  return j;
}
// 离线提示：接口结果来自 Service Worker 缓存时显示数据时间，恢复在线后自动收起
function offline(at) {
  let b = $("#offline-bar");
  if (at === null) { if (b) b.hidden = true; return; }
  if (!b) {
    b = document.createElement("div");
    b.id = "offline-bar";
    document.body.appendChild(b);
  }
  const t = at ? new Date(at).toLocaleString("zh-CN", {timeZone: "Asia/Shanghai", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false}) : "";
  b.textContent = `连不上服务器，显示的是${t ? " " + t + "（北京时间）" : "上次"}缓存的数据`;
  b.hidden = false;
}
addEventListener("online", () => offline(null));

function sheet(title, html, onMount) {
  const s = $("#sheet"), box = $(".sheet-box", s);
  box.innerHTML = `<h3>${esc(title)}<button class="icon-btn" data-close aria-label="关闭">${icon("x")}</button></h3>${html}`;
  s.hidden = false;
  const close = () => { s.hidden = true; box.innerHTML = ""; };
  $(".sheet-bg", s).onclick = close;
  $("[data-close]", box).onclick = close;
  onMount?.(box, close);
  return close;
}

const NAMES = {sh000001: "上证指数", sz399001: "深证成指", sz399006: "创业板指", sh000300: "沪深300", sh000905: "中证500", sh000016: "上证50", sh000688: "科创50"};
const nameOf = s => NAMES[s] || "";
const mergeNames = m => Object.assign(NAMES, m || {});
const symLabel = s => NAMES[s] ? `${NAMES[s]} ${s}` : s;
const pname = p => p >= 1440 ? "日线" : p + "分钟";
const periods = (m, s) => `${pname(m)} + ${pname(s)}`;
const sideOf = p => !p ? "" : p.endsWith("买") ? "buy" : "sell";
const ptBadge = p => p ? `<span class="badge ${sideOf(p)}">${esc(p)}</span>` : "";
const keyTime = k => k.split(":").slice(1).join(":").replace(/^(L0|H0|L2|H2) /, "").replace(/^\d{4}-/, "");
const bjNow = () => new Date(Date.now() + 8 * 3600e3);
const today = () => bjNow().toISOString().slice(0, 10);
const daysAgo = d => new Date(Date.now() + 8 * 3600e3 - d * 86400e3).toISOString().slice(0, 10);

const MARKETS = {
  a: {name: "A股 / 指数", short: "A股", tag: "通达信 · 实时", ph: "600000、000001；指数 sh000001",
      hint: "A股填 6 位代码（沪市 6 开头、深市 0/3 开头自动加前缀）；指数须带前缀，如 sh000001 上证指数、sz399006 创业板指。"},
  f: {name: "期货", short: "期货", tag: "通达信扩展 · 实时 · 不复权", ph: "M2705、RB2705、IF2612；主连 ML8",
      hint: "品种字母 + 4 位年月，如 M2705 豆粕、RB2705 螺纹；主连加 L8（ML8）。夜盘归入下一交易日，显示为“夜21:30”。"},
  us: {name: "美股", short: "美股", tag: "长桥 · 实时 · 前复权", ph: "AAPL、NVDA、BRK.B",
       hint: "行情来自长桥，K线时间为美东时间（常规时段 09:30–16:00）。"},
};
const marketOf = s => /^US\./.test(s) ? "us" : /^(sh|sz)/.test(s) ? "a" : "f";
function toSymbol(v, m) {
  v = v.trim();
  if (m === "us") return /^us\./i.test(v) ? v.toUpperCase() : "US." + v.toUpperCase().replace(/\.US$/, "");
  if (m === "f") return v.toUpperCase();
  return v;
}
const PERIOD_MAIN = [[5, "5分钟"], [15, "15分钟"], [30, "30分钟"], [60, "60分钟"], [1440, "日线"]];
const PERIOD_SUB = [[1, "1分钟"], [5, "5分钟"], [15, "15分钟"], [30, "30分钟"]];
const opts = (list, sel) => list.map(([v, n]) => `<option value="${v}"${v == sel ? " selected" : ""}>${n}</option>`).join("");

// ---------- 路由 ----------
const MODULES = [
  {id: "watch", name: "监控", icon: "watch"},
  {id: "signals", name: "信号", icon: "signals"},
  {id: "replay", name: "回放", icon: "replay"},
  {id: "settings", name: "设置", icon: "settings"},
];
// 通知页“其他”各项的说明
const OTHER_HELP = [
  ["health", "数据拉取异常", `<p class="scope">适用：所有监控品种 · 按次级别拉取次数计</p>同一品种<b>连续 3 次</b>拉取行情（或初始化、计算）失败时推送一条“[异常]”，写明原因；之后恢复时再推一条“[恢复]”，写明中断了多久。<br>
    每轮拉取会依次尝试所有行情服务器，全部失败才算一次失败。拉取按次级别K线进行，所以次级别 1 分钟约 3 分钟、5 分钟约 15 分钟后推送。中断期间不重复推送；非交易时段不拉取，不会误报。`],
  ["intraday", "盘中预警", `<p class="scope">适用：一二三买 / 一二三卖 · 主级别，K线未走完时</p>主级别当前这根K线还没收盘，按已有数据计算出某个买卖点<b>进入</b>待定、疑似、确认或观察窗口时，提前推送一次，标题为“[盘中预警]”，并注明“以该K线收盘确认为准”。<br>
    同一根K线上同一个预警只推一次；收盘后若成立，会再推一条正式的“[信号]”。仍受上面“买卖点”和“状态变化”的勾选限制。`],
  ["stage", "走势阶段变化", `<p class="scope">适用：走势阶段（不分买卖点） · 主级别</p>主级别的走势阶段判断发生变化时推送，例如“下跌可能结束”“上涨可能结束”“背驰待定，可能出一买”“二买窗口”等。<br>
    阶段由主级别的中枢位置、一二三买卖点状态综合得出，是对当前走势的概括，不是单独的买卖信号。`],
  ["background", "日线背景变化", `<p class="scope">适用：日线背景 · 日线级别（主级别不是日线时）</p>每天日线收盘后，用日线重新判断走势（上涨 / 下跌 / 盘整）、相对中枢的位置和阶段，与前一天不同时推送一次。<br>
    主级别本身就是日线的品种不会推送这一项。用于了解大级别方向，不是买卖信号。`],
];

// 通知页“状态变化”各项：短说明 + 悬停显示的判断条件（与 2026-12-10 确定的规则一致；卖点为买点镜像）
const STATE_HELP = [
  ["待定", "", `<p class="scope">适用：一买 / 一卖 · 主级别判断</p><b>一买</b>：主级别最新笔底 L0 刚被确认，且同时满足：<ol>
    <li>L0 之后的K线没有再触及 L0；</li><li>L0 是 Q 笔（最后一笔下跌）的最低价，Q 起点是 Q 区间最高价（容差千分之一）；</li>
    <li>Q 前面紧挨一个中枢 Z2（与图表同一套中枢：任意三笔重叠），并与前一个同级别中枢 Z1 构成下跌链（Z2 的 GG 低于 Z1 的 DD）；已确认的一买 L0、一卖 H0 处中枢切断，中枢不跨过它们；</li>
    <li>进入 Z2 的笔 P 从 ZG 上方进入，L0 低于 Z2 的 ZD，且是整段下跌的新低；</li>
    <li>背驰：Q 的绿柱面积小于 Z1 结束到 P 结束之间面积最大的那一笔下跌。</li></ol>
    <b>一卖</b>：镜像——H0 为上涨新高，上涨链，比较红柱面积。DIF 是否背离只在详情里显示，不参与判断。`],
  ["疑似", "", `<p class="scope">适用：一买 / 一卖 · 看次级别</p>主级别一买处于“待定”时，<b>次级别</b>（如 5 分钟）出现以下任一信号，就标为疑似：<ol>
    <li>次级别一买：在同一低点或其后回调中出现一买形态（条件同“待定”，换到次级别判断）；</li>
    <li>次级别二买：其 L0 不早于主级别 L0 所在的K线、且不低于主级别 L0；</li>
    <li>次级别三买：其中枢在主级别 L0 之后形成，ZG 高于主级别 L0。</li></ol>
    都要求出现在主级别 L0 之后，且主级别 L0 未被跌破。<b>一卖</b>镜像：次级别出现一卖、二卖或三卖。`],
  ["确认", "", `<p class="scope">适用：一买 / 一卖、三买 / 三卖 · 主级别判断</p><b>一买</b>：主级别上同一个 L0 开出了二买窗口；<b>一卖</b>：同一个 H0 开出了二卖窗口。<br>
    <b>三买</b>：主级别K线突破离开笔的高点；<b>三卖</b>：跌破离开笔的低点。`],
  ["观察窗口", "", `<p class="scope">适用：二买 / 二卖、三买 / 三卖 · 主级别判断</p><b>二买</b>：主级别 L2 被确认为笔底时开窗，要求 L0→H1→L2 中 L2 高于 L0、H1 之后未触及 L0 且 L2 是最低点、开窗时价格未超过 H1，并且 L0 满足一买的全部条件。<br>
    <b>二卖</b>：镜像（H2 低于 H0，未升破 H0）。<br>
    <b>三买</b>：主级别中枢（与图表、一买同一套中枢）之后，先一笔上涨离开、再一笔下跌回抽，两笔端点都高于 ZG；回抽底确认后K线未回到 ZG。<br>
    <b>三卖</b>：镜像，两笔端点都低于 ZD。`],
  ["成立", "", `<p class="scope">适用：一买 / 一卖 · 主级别判断</p><b>一买</b>：二买窗口内从 L2 起的上涨笔已确认，停止跟踪；或 L0 之后三笔（L0→H1→L2→H2）走完仍无二买，但底抬高、顶抬高（L2&gt;L0、H2&gt;H1），记为“走强”。<br>
    <b>一卖</b>：二卖后从 H2 起的下跌笔确认；或顶降低、底降低，记为“走弱”。`],
  ["失效", "", `<p class="scope">适用：一二三买 / 一二三卖 · 主级别判断</p><b>一买</b>：触及或跌破 L0；笔结构修正后 L0 不再是笔端点；三笔走完既无二买也不是走强。<b>一卖</b>镜像（触及或升破 H0）。<br>
    <b>二买</b>：触及 L0、跌破 L2，或笔结构修正；<b>二卖</b>：触及 H0、升破 H2，或结构修正。<br>
    <b>三买</b>：K线回到 ZG；<b>三卖</b>：回到 ZD。<br>
    <b>撤销</b>（归入失效，只有三买 / 三卖）：笔结构修正后这组结构不存在了；只有已“确认”过的才推送，未确认的只记录。`],
  ["窗口关闭", "", `<p class="scope">适用：二买 / 二卖、三买 / 三卖 · 主级别判断</p><b>二买</b>：从 L2 起的上涨笔已确认（好结果）；<b>二卖</b>：从 H2 起的下跌笔已确认。<br>
    <b>三买</b>：回抽之后的上涨笔已确认，分“已突破”和“未突破离开段”两种；<b>三卖</b>：反抽后的下跌笔确认，分“已跌破 / 未跌破”。`],
];

const views = {}; // id → (params) => cleanup
let cleanup = null;
let me = {required: false, loggedIn: true};

function route() {
  const [path, query] = (location.hash.slice(1) || "/watch").split("?");
  const parts = path.split("/").filter(Boolean).map(decodeURIComponent);
  const params = Object.fromEntries(new URLSearchParams(query || ""));
  return {id: parts[0] || "watch", args: parts.slice(1), params};
}
function go(hash) { if (location.hash === hash) render(); else location.hash = hash; }

function render() {
  if (me.required && !me.loggedIn) return showLogin();
  document.body.classList.remove("login-mode");
  if (!$("#sheet").hidden) $(".sheet-bg").click(); // 换页时关掉弹出层
  cleanup?.(); cleanup = null;
  const r = route();
  const mod = r.id === "chart" ? "watch" : r.id;
  $$("#nav a, #tabbar a").forEach(a => a.classList.toggle("on", a.dataset.id === mod));
  const v = views[r.id] || views.watch;
  window.scrollTo(0, 0);
  cleanup = v(r) || null;
}

function shell() {
  const links = MODULES.map(m => `<a href="#/${m.id}" data-id="${m.id}">${icon(m.icon)}<span>${m.name}</span></a>`).join("");
  $("#nav").innerHTML = links;
  $("#tabbar").innerHTML = links;
  $("#top-actions").innerHTML = ""; // 退出登录统一放在“设置 → 账户”
  $("#side-foot").innerHTML = "";
}

function showLogin() {
  me.loggedIn = false;
  cleanup?.(); cleanup = null;
  document.body.classList.add("login-mode");
  $("#view").innerHTML = `<div class="login"><form class="panel" id="login-form">
      <img src="icon.svg" alt=""><h1>听缠</h1><p>缠论买卖点监控</p>
      <div class="form"><input type="password" id="pw" placeholder="访问密码" autocomplete="current-password" autofocus>
      <button class="btn primary" type="submit">登录</button></div></form></div>`;
  $("#login-form").onsubmit = async e => {
    e.preventDefault();
    try {
      await api("/api/login", {method: "POST", body: {password: $("#pw").value}});
      me = await api("/api/me");
      shell(); render();
    } catch (err) { toast(err.message); $("#pw").select(); }
  };
}

window.addEventListener("hashchange", render);
document.addEventListener("keydown", e => { if (e.key === "Escape" && !$("#sheet").hidden) $(".sheet-bg").click(); });

// ================= 监控 =================
const openLv = new Set(); // 记住展开的级别，自动刷新后保持
let lastStatus = null;
views.watch = () => {
  const view = $("#view");
  let filter = sessionStorage.getItem("mkt") || "all";
  view.innerHTML = `
    <div class="page-head"><div><h1>监控</h1><p id="w-sub">实时跟踪缠论买卖点，每走完一根次周期 K 线更新。</p></div>
      <div class="actions"><button class="btn" id="w-refresh" title="立即拉取">${icon("refresh")}<span class="hide-sm">刷新</span></button>
      <button class="btn primary" id="w-add" title="添加品种">${icon("plus")}<span class="hide-sm">添加品种</span></button></div></div>
    <div class="stats" id="w-stats"></div>
    <div class="toolbar"><div class="chips" id="w-chips"></div></div>
    <div id="w-cards"><div class="empty">加载中…</div></div>`;
  $("#w-add").onclick = () => addSheet();
  $("#w-refresh").onclick = async () => { await api("/api/refresh", {method: "POST"}); toast("已触发一轮拉取"); setTimeout(load, 3000); };

  function stats(d) {
    const s = d.stats || {};
    $("#w-stats").innerHTML = [
      ["监控品种", s.watching, ""], ["有效信号", s.active, "buy"], ["今日新增", s.today, "accent"], ["需要关注", s.errors, s.errors ? "err" : ""],
    ].map(([n, v, c]) => `<div class="card stat"><small>${n}</small><b class="${c}">${v ?? 0}</b></div>`).join("");
  }
  function card(s) {
    const st = s.state === "运行中" ? "" : `<span class="badge dot ${s.state === "出错" ? "err" : "warn"}">${esc(s.state)}</span>`;
    const pt = (a, past) => `<div class="pt${past ? " past" : ""}" title="${esc(a.desc)}">${ptBadge(a.point)}<div><span class="t">${esc(keyTime(a.key))}</span> · ${past ? esc(a.value) : `<b>${esc(a.value)}</b>`}${a.short ? `<div class="d">${esc(a.short)}</div>` : ""}</div></div>`;
    const points = s.alerts.length ? s.alerts.map(a => pt(a, false)).join("")
      : `<div class="d muted" style="font-size:12.5px">暂无有效买卖点，最近 2 个：</div>` + (s.recent || []).map(a => pt(a, true)).join("");
    const level = l => {
      const body = `<dl class="kv"><dt>走势</dt><dd>${esc(l.trend)}</dd>
        ${l.center ? `<dt>中枢</dt><dd>${esc(l.center)}</dd><dt>时间</dt><dd>${esc(l.span)}（${l.segs} 笔）</dd>${l.note ? `<dt>级别</dt><dd>${esc(l.note)}</dd>` : ""}` : ""}
        ${l.position ? `<dt>位置</dt><dd>${esc(l.position)}</dd>` : ""}
        ${l.main ? `<dt>买卖点</dt><dd class="pts">${points}</dd>` : ""}</dl>`;
      const isSub = !l.main && l.name === pname(s.sub);
      const head = `${esc(l.name)}${l.main ? ` <span class="badge ok">主级别</span>` : isSub ? ` <span class="badge">次级别</span>` : ""}<span class="sum">${esc(l.trend)}${l.position ? " · " + esc(l.position) : ""}</span>`;
      const k = s.symbol + "|" + l.name;
      return l.main ? `<div class="lvl"><div class="lvl-h" style="cursor:default">${head}</div>${body}</div>`
        : `<details class="lvl" data-k="${esc(k)}"${openLv.has(k) ? " open" : ""}><summary class="lvl-h">${head}</summary>${body}</details>`;
    };
    const us = marketOf(s.symbol) === "us";
    const rank = l => l.main ? 0 : l.name === pname(s.sub) ? 1 : 2; // 主级别、次级别、其余
    return `<div class="card sym">
      <div class="sym-h"><div class="name">${esc(nameOf(s.symbol) || s.symbol)}${nameOf(s.symbol) ? `<span class="code inline">${esc(s.symbol.replace(/^US\./, ""))}</span>` : ""}</div>
        <div class="right">${st}${s.alerts.length ? `<span class="badge dot buy">${s.alerts.length} 个有效</span>` : ""}<span class="badge mkt"${us ? ` title="行情时间（K线、中枢、买卖点）为美东时间；更新时间为北京时间"` : ""}>${MARKETS[marketOf(s.symbol)].short}${us ? " · 美东时间" : ""}</span></div></div>
      ${s.error ? `<div class="err-box">${esc(s.error)}</div>` : ""}
      ${s.bar ? `<div class="brief">${esc(s.brief || s.phase)}</div>${[...(s.levels || [])].sort((a, b) => rank(a) - rank(b)).map(level).join("")}` : ""}
      <div class="sym-f">${s.bar ? `<span>K线 ${esc(s.bar.slice(5))} · 更新 ${esc(s.lastPoll.slice(11, 16))}</span>` : `<span>${esc(s.state)}</span>`}
        <a class="btn sm" href="#/chart/${encodeURIComponent(s.symbol)}">${icon("chart")}图表</a>
        <button class="btn sm ghost" data-edit="${esc(s.symbol)}" title="修改周期">${icon("edit")}</button>
        <button class="btn sm ghost danger" data-del="${esc(s.symbol)}" title="移除">${icon("trash")}</button></div>
    </div>`;
  }
  function draw(d) {
    lastStatus = d;
    stats(d);
    const count = m => d.symbols.filter(s => m === "all" || marketOf(s.symbol) === m).length;
    const present = Object.keys(MARKETS).filter(m => count(m));
    if (filter !== "all" && !present.includes(filter)) filter = "all";
    $("#w-chips").innerHTML = present.length > 1 ? [["all", "全部"], ...present.map(m => [m, MARKETS[m].short])]
      .map(([k, n]) => `<button class="chip${k === filter ? " on" : ""}" data-m="${k}">${n} <small>${count(k)}</small></button>`).join("") : "";
    $$("#w-chips .chip").forEach(c => c.onclick = () => { filter = c.dataset.m; sessionStorage.setItem("mkt", filter); draw(lastStatus); });
    $("#w-sub").textContent = d.nextPoll ? `北京时间 ${d.now.slice(11, 16)} · 下一轮拉取 ${d.nextPoll.slice(5, 16)}` : "实时跟踪缠论买卖点，每走完一根次周期 K 线更新。";
    if (!d.symbols.length) {
      $("#w-cards").innerHTML = `<div class="card empty">${icon("inbox")}还没有监控的品种<div style="margin-top:14px"><button class="btn primary" id="w-add2">${icon("plus")}添加第一个品种</button></div></div>`;
      $("#w-add2").onclick = () => addSheet();
      return;
    }
    // 所有卡片放在同一个网格里并排流式排列（按市场顺序），市场用卡片上的小标签区分
    const order = Object.keys(MARKETS);
    const list = d.symbols.filter(s => filter === "all" || marketOf(s.symbol) === filter)
      .map((s, i) => [s, i]).sort((a, b) => order.indexOf(marketOf(a[0].symbol)) - order.indexOf(marketOf(b[0].symbol)) || a[1] - b[1]).map(x => x[0]);
    $("#w-cards").innerHTML = `<div class="cards">${list.map(card).join("")}</div>`;
    $$("#w-cards details[data-k]").forEach(el => el.ontoggle = () => el.open ? openLv.add(el.dataset.k) : openLv.delete(el.dataset.k));
    $$("#w-cards [data-del]").forEach(b => b.onclick = async () => {
      if (!confirm(`停止监控 ${b.dataset.del}？已有的买卖点记录会保留。`)) return;
      await api("/api/symbols/" + encodeURIComponent(b.dataset.del), {method: "DELETE"}); load();
    });
    $$("#w-cards [data-edit]").forEach(b => b.onclick = () => addSheet(d.symbols.find(s => s.symbol === b.dataset.edit)));
  }
  async function load() { try { const d = await api("/api/status"); mergeNames(d.names); draw(d); } catch (e) { if (e.message !== "需要登录") $("#w-cards").innerHTML = `<div class="card empty">${esc(e.message)}</div>`; } }
  function addSheet(edit) {
    const lbOK = lastStatus?.longbridgeOK;
    const m0 = edit ? marketOf(edit.symbol) : (sessionStorage.getItem("addMkt") || "a");
    sheet(edit ? "修改周期" : "添加品种", `<form class="form" id="add-form">
      <div class="field"><span>市场</span><div class="seg" id="a-mkt" style="width:100%">${Object.entries(MARKETS).map(([k, v]) =>
        `<button type="button" data-m="${k}" class="grow${k === m0 ? " on" : ""}"${edit ? " disabled" : ""}>${v.short}</button>`).join("")}</div></div>
      <div class="field"><span>代码</span><input id="a-sym" autocomplete="off" ${edit ? `value="${esc(edit.symbol)}" disabled` : ""}><div class="hint" id="a-hint"></div></div>
      <div class="field-row"><label class="field"><span>主周期</span><select id="a-main">${opts(PERIOD_MAIN, edit?.main || 30)}</select></label>
        <label class="field"><span>次周期</span><select id="a-sub">${opts(PERIOD_SUB, edit?.sub || 5)}</select></label></div>
      <div class="hint note">主周期判断买卖点，次周期用于一买“疑似”和盘中预警；交易时段每走完一根次周期 K 线拉取一次。可以一次添加多个，用逗号或空格隔开。</div>
      <button class="btn primary" type="submit" id="a-go">${edit ? "保存" : "添加"}</button></form>`, (box, close) => {
      let m = m0;
      const set = () => {
        $$("#a-mkt button", box).forEach(b => b.classList.toggle("on", b.dataset.m === m));
        const blocked = m === "us" && !lbOK && !edit;
        $("#a-sym", box).placeholder = MARKETS[m].ph;
        $("#a-hint", box).innerHTML = blocked ? `<span style="color:var(--err)">美股行情需要长桥凭证，请先到 <a href="#/settings/source">设置 → 数据源</a> 填写。</span>` : esc(MARKETS[m].hint);
        $("#a-go", box).disabled = blocked;
        $("#a-sym", box).disabled = blocked || !!edit;
      };
      $$("#a-mkt button", box).forEach(b => b.onclick = () => { m = b.dataset.m; sessionStorage.setItem("addMkt", m); set(); $("#a-sym", box).focus(); });
      $("a[href]", box)?.addEventListener("click", close);
      set();
      $("#a-hint", box).addEventListener("click", e => { if (e.target.tagName === "A") close(); });
      if (!edit) setTimeout(() => $("#a-sym", box).focus(), 50);
      $("#add-form", box).onsubmit = async e => {
        e.preventDefault();
        const raw = edit ? edit.symbol : $("#a-sym", box).value.trim();
        if (!raw) return;
        const v = edit ? raw : raw.split(/[,，\s]+/).filter(Boolean).map(x => toSymbol(x, m)).join(",");
        try {
          const r = await api("/api/symbols", {method: "POST", body: {symbol: v, main: +$("#a-main", box).value, sub: +$("#a-sub", box).value}});
          const msg = [r.added?.length ? "已添加 " + r.added.join("、") : "", r.updated?.length ? "已修改 " + r.updated.join("、") : ""].filter(Boolean).join("；");
          toast(msg ? msg + "，正在加载数据" : "没有变化");
          close(); load();
        } catch (err) { toast(err.message); }
      };
    });
  }
  load();
  const t = setInterval(load, 15000);
  return () => clearInterval(t);
};

// ================= 信号 =================
views.signals = () => {
  const view = $("#view");
  const DEF = {q: "", symbol: "", point: "points", source: "", kind: "", range: "all", from: "", to: "", active: false};
  const f = Object.assign({}, DEF, JSON.parse(sessionStorage.getItem("sigf2") || "null") || {});
  let offset = 0, more = false;
  const RANGES = [["today", "今天"], ["7", "近 7 天"], ["30", "近 30 天"], ["all", "全部"], ["custom", "自定义"]];
  const sel = (id, list, v) => `<select id="${id}">${list.map(([k, n]) => `<option value="${k}"${k === v ? " selected" : ""}>${n}</option>`).join("")}</select>`;
  view.innerHTML = `
    <div class="page-head"><div><h1>信号</h1><p>买卖点每一次状态变化都记录在这里，包括历史回放的结果。</p></div></div>
    <div class="card filters">
      <div class="frow">
        <div class="search grow">${icon("search")}<input id="s-q" placeholder="搜索代码、名称、买卖点或说明…" value="${esc(f.q)}"></div>
        <span class="fwide">${sel("s-symbol", [["", "全部品种"]], f.symbol)}</span>
        <span class="fwide">${sel("s-point", [["points", "全部买卖点"], ["buy", "只看买点"], ["sell", "只看卖点"], ...["一买", "二买", "三买", "一卖", "二卖", "三卖"].map(x => [x, x]), ["", "全部事件"]], f.point)}</span>
        <button class="btn" id="s-more-btn">${icon("filter")}<span>筛选</span><b class="fcount" id="s-fc"></b></button>
      </div>
      <div class="chips" id="s-range">${RANGES.map(([k, n]) => `<button class="chip${k === f.range ? " on" : ""}" data-r="${k}">${n}</button>`).join("")}</div>
      <div class="daterow" id="s-dates"${f.range === "custom" ? "" : " hidden"}><input type="date" id="s-from" value="${f.from}"><span class="muted">至</span><input type="date" id="s-to" value="${f.to}"></div>
      <div class="fmore" id="s-fmore" hidden>
        <span class="fnarrow">${sel("s-symbol2", [["", "全部品种"]], f.symbol)}</span>
        <span class="fnarrow">${sel("s-point2", [["points", "全部买卖点"], ["buy", "只看买点"], ["sell", "只看卖点"], ...["一买", "二买", "三买", "一卖", "二卖", "三卖"].map(x => [x, x]), ["", "全部事件"]], f.point)}</span>
        ${sel("s-source", [["", "实时和回放"], ["live", "只看实时"], ["replay", "只看回放"]], f.source)}
        ${sel("s-kind", [["", "信号和盘中预警"], ["信号", "只看信号"], ["盘中预警", "只看盘中预警"], ["阶段", "走势阶段"], ["背景", "日线背景"], ["异常", "数据异常"]], f.kind)}
        <label class="switch"><input type="checkbox" id="s-active"${f.active ? " checked" : ""}><span class="muted" style="font-size:13px">只看进入有效状态</span></label>
        <button class="btn sm ghost" id="s-reset">重置</button>
      </div>
    </div>
    <div class="card list"><div class="list-h">记录 <span class="badge" id="s-total">…</span><button class="icon-btn" id="s-reload" style="margin-left:auto" title="刷新">${icon("refresh")}</button></div><div id="s-list"></div><div class="more" id="s-more" hidden><button class="btn">加载更多</button></div></div>`;
  const range = () => {
    switch (f.range) {
      case "today": return [today(), ""];
      case "7": return [daysAgo(6), ""];
      case "30": return [daysAgo(29), ""];
      case "custom": return [f.from, f.to];
    }
    return ["", ""];
  };
  const save = () => {
    sessionStorage.setItem("sigf2", JSON.stringify(f));
    const n = [f.source, f.kind, f.active].filter(Boolean).length + (more ? 0 : [f.symbol, f.point !== "points"].filter(Boolean).length);
    $("#s-fc").textContent = n || "";
  };
  const LEVEL = l => l === "daily" ? "日线背景" : l === "30m" ? "30分钟" : l;
  const row = r => `<div class="item">
      <div class="item-t">${r.point ? ptBadge(r.point) : `<span class="badge">${esc(r.kind)}</span>`}<span>${esc(nameOf(r.symbol) || r.symbol)}</span>${nameOf(r.symbol) ? `<span class="muted" style="font-weight:400;font-size:12px">${esc(r.symbol)}</span>` : ""}
        <span class="badge dot ${r.active ? sideOf(r.point) || "ok" : ""}">${esc(r.to)}</span></div>
      <div class="item-m"><span>${esc(LEVEL(r.level))}</span><span>·</span><span>${r.kind === "盘中预警" ? `<span style="color:var(--warn)">盘中预警</span>` : r.kind === "异常" ? `<span style="color:var(--err)">数据异常</span>` : r.kind === "恢复" ? `<span style="color:var(--sell)">数据恢复</span>` : esc(r.kind)}</span><span>·</span><span>${r.source === "replay" ? "回放" : "实时"}</span>
        <span>·</span><span>${esc(r.from || "新出现")} → ${esc(r.to)}</span>${r.notify === "failed" ? `<span class="badge err">推送失败</span>` : r.notify === "sent" ? `<span>· 已推送</span>` : ""}<span class="time">${esc(r.time.slice(5, 16))}${r.symbol.startsWith("US.") ? " 美东" : ""}</span></div>
      <div class="item-x">${esc(r.key)}<br>依据 K 线 ${esc(r.bar)}${r.message ? "<br>" + esc(r.message) : ""}${r.notifyMsg ? `<br><span style="color:${r.notify === "failed" ? "var(--err)" : "var(--muted)"}">推送：${esc(r.notifyMsg)}</span>` : ""}</div></div>`;
  async function load(append) {
    if (!append) offset = 0;
    const [from, to] = range();
    const q = new URLSearchParams({q: f.q, symbol: f.symbol, point: f.point, source: f.source, kind: f.kind, from, to, active: f.active ? "1" : "", limit: 100, offset});
    let d;
    try { d = await api("/api/events?" + q); } catch { return; }
    mergeNames(d.names);
    for (const id of ["#s-symbol", "#s-symbol2"]) {
      const el = $(id);
      el.innerHTML = `<option value="">全部品种</option>` + d.symbols.map(s => `<option value="${esc(s)}">${esc(nameOf(s) ? nameOf(s) + " " + s : s)}</option>`).join("");
      if (f.symbol && !d.symbols.includes(f.symbol)) el.add(new Option(f.symbol, f.symbol));
      el.value = f.symbol;
    }
    let rows = d.events;
    if (!f.kind && f.point !== "") rows = rows.filter(r => r.kind === "信号" || r.kind === "盘中预警");
    $("#s-total").textContent = d.total;
    const html = rows.map(row).join("");
    if (append) $("#s-list").insertAdjacentHTML("beforeend", html);
    else $("#s-list").innerHTML = html || `<div class="empty">${icon("inbox")}${d.total === 0 && !f.q && f.range === "all" && !f.symbol && !f.source && !f.active
      ? "还没有记录。监控启动时的现状不算记录，之后每当买卖点出现、确认、失效等状态变化时才会记下一条；也可以去“回放”重演一段历史。" : "没有符合条件的记录"}</div>`;
    offset += d.events.length;
    $("#s-more").hidden = offset >= d.total;
    save();
  }
  const set = (k, v) => { f[k] = v; save(); load(); };
  $("#s-list").onclick = e => e.target.closest(".item")?.classList.toggle("open");
  let deb;
  $("#s-q").oninput = () => { clearTimeout(deb); deb = setTimeout(() => set("q", $("#s-q").value.trim()), 300); };
  for (const [id, k] of [["#s-symbol", "symbol"], ["#s-symbol2", "symbol"], ["#s-point", "point"], ["#s-point2", "point"], ["#s-source", "source"], ["#s-kind", "kind"], ["#s-from", "from"], ["#s-to", "to"]])
    $(id).onchange = e => { if (id.endsWith("2") || id === "#s-symbol" || id === "#s-point") { $("#s-" + k).value = $("#s-" + k + "2").value = e.target.value; } set(k, e.target.value); };
  $("#s-active").onchange = e => set("active", e.target.checked);
  $$("#s-range .chip").forEach(c => c.onclick = () => {
    $$("#s-range .chip").forEach(x => x.classList.toggle("on", x === c));
    $("#s-dates").hidden = c.dataset.r !== "custom";
    if (c.dataset.r === "custom" && !f.from) { f.from = daysAgo(30); $("#s-from").value = f.from; }
    set("range", c.dataset.r);
  });
  $("#s-more-btn").onclick = () => { more = !($("#s-fmore").hidden = !$("#s-fmore").hidden); save(); };
  $("#s-reset").onclick = () => { sessionStorage.removeItem("sigf2"); views.signals(); };
  $("#s-reload").onclick = () => load();
  $("#s-more button").onclick = () => load(true);
  load();
};

// ================= 回放 =================
views.replay = () => {
  const view = $("#view");
  view.innerHTML = `
    <div class="page-head"><div><h1>回放</h1><p>用当时能看到的数据重演一遍监控，结果存入信号记录，不发送通知。</p></div></div>
    <div class="panel"><form class="form" id="r-form">
      <div class="field"><span>从监控中的品种选</span><div class="chips" id="r-watch"><span class="muted" style="font-size:13px">加载中…</span></div></div>
      <div class="field"><span>或者输入代码</span><div class="seg" id="r-mkt" style="width:100%;max-width:420px">${Object.entries(MARKETS).map(([k, v]) =>
        `<button type="button" data-m="${k}" class="grow">${v.short}</button>`).join("")}</div>
        <input id="r-sym" autocomplete="off"><div class="hint" id="r-hint"></div></div>
      <div class="field-row"><label class="field"><span>主周期</span><select id="r-main">${opts(PERIOD_MAIN, 30)}</select></label>
        <label class="field"><span>次周期</span><select id="r-sub">${opts(PERIOD_SUB, 5)}</select></label></div>
      <div class="field"><span>区间</span><div class="chips" id="r-range">${[["30", "近 1 月"], ["91", "近 3 月"], ["182", "近 6 月"], ["custom", "自定义"]].map(([k, n]) =>
        `<button type="button" class="chip${k === "30" ? " on" : ""}" data-r="${k}">${n}</button>`).join("")}</div>
        <div class="daterow" id="r-dates" hidden><input type="date" id="r-from" value="${daysAgo(30)}"><span class="muted">至</span><input type="date" id="r-to" value="${today()}"></div></div>
      <div class="row"><span class="note grow">回放比较耗时，半年大约十几到几十分钟；一次只跑一个任务，其余排队。同一代码重复回放同一区间会替换旧结果。</span>
        <button class="btn primary" type="submit" id="r-go">${icon("play")}开始回放</button></div></form></div>
    <div class="card list"><div class="list-h">任务</div><div id="r-jobs"></div></div>`;
  let timer;
  async function load() {
    clearTimeout(timer);
    let jobs;
    try { jobs = await api("/api/replays"); } catch { return; }
    const done = j => ["完成", "失败", "已取消"].includes(j.state);
    $("#r-jobs").innerHTML = !jobs.length ? `<div class="empty">${icon("replay")}还没有回放任务</div>` : jobs.map(j => {
      const pct = j.total ? Math.round(j.done * 100 / j.total) : 0;
      const cls = j.state === "失败" ? "err" : j.state === "完成" ? "ok" : done(j) ? "" : "warn";
      return `<div class="job"><div class="job-t"><b>${esc(nameOf(j.symbol) || j.symbol)}</b>${nameOf(j.symbol) ? `<span class="muted" style="font-size:12px">${esc(j.symbol)}</span>` : ""}<span class="badge dot ${cls}">${esc(j.state)}</span>
          <div class="right">${done(j) && j.done ? `<button class="btn sm" data-view="${esc(j.symbol)}|${j.from}|${j.to}">查看信号</button>` : ""}
          ${!done(j) && j.state !== "取消中" ? `<button class="btn sm ghost danger" data-cancel="${j.id}">取消</button>` : ""}</div></div>
        <div class="item-m"><span>${periods(j.main, j.sub)}</span><span>·</span><span>${esc(j.from)} 至 ${esc(j.to)}</span><span>·</span><span>买卖点 ${j.points}</span>
          <span class="time">${j.total ? pct + "%" : ""}${j.elapsed ? " · 用时 " + esc(j.elapsed) : ""}</span></div>
        ${j.error ? `<div class="err-box" style="margin-top:8px">${esc(j.error)}</div>` : ""}
        ${!done(j) || j.state === "已取消" ? `<div class="bar"><i style="width:${pct}%"></i></div>` : ""}</div>`;
    }).join("");
    $$("#r-jobs [data-view]").forEach(b => b.onclick = () => {
      const [s, from, to] = b.dataset.view.split("|");
      sessionStorage.setItem("sigf2", JSON.stringify({q: "", symbol: s, point: "points", source: "replay", kind: "", range: "custom", from, to, active: false}));
      go("#/signals");
    });
    $$("#r-jobs [data-cancel]").forEach(b => b.onclick = async () => {
      if (!confirm("取消这个回放任务？已回放部分的结果会保留。")) return;
      try { await api(`/api/replays/${b.dataset.cancel}/cancel`, {method: "POST"}); load(); } catch (e) { toast(e.message); }
    });
    if (jobs.some(j => !done(j))) timer = setTimeout(load, 3000);
  }
  // 市场和代码：与“添加品种”一致；也可以直接点监控中的品种
  let mkt = sessionStorage.getItem("addMkt") || "a", lbOK = false, days = "30";
  const setMkt = m => {
    mkt = m;
    $$("#r-mkt button").forEach(b => b.classList.toggle("on", b.dataset.m === m));
    const blocked = m === "us" && !lbOK;
    $("#r-sym").placeholder = MARKETS[m].ph.split("；")[0].split("、").slice(0, 2).join("、");
    $("#r-hint").innerHTML = blocked ? `<span style="color:var(--err)">美股行情需要长桥凭证，请先到 <a href="#/settings/source">设置 → 数据源</a> 填写。</span>` : esc(MARKETS[m].hint);
    $("#r-sym").disabled = $("#r-go").disabled = blocked;
  };
  $$("#r-mkt button").forEach(b => b.onclick = () => { setMkt(b.dataset.m); $$("#r-watch .chip").forEach(c => c.classList.remove("on")); $("#r-sym").focus(); });
  $("#r-sym").oninput = () => $$("#r-watch .chip").forEach(c => c.classList.remove("on"));
  api("/api/status").then(d => {
    mergeNames(d.names);
    lbOK = d.longbridgeOK;
    setMkt(mkt);
    $("#r-watch").innerHTML = d.symbols.length ? d.symbols.map(x => `<button type="button" class="chip" data-s="${esc(x.symbol)}" data-main="${x.main}" data-sub="${x.sub}">${esc(nameOf(x.symbol) || x.symbol)}</button>`).join("")
      : `<span class="muted" style="font-size:13px">还没有监控的品种</span>`;
    $$("#r-watch .chip").forEach(c => c.onclick = () => {
      $$("#r-watch .chip").forEach(x => x.classList.toggle("on", x === c));
      const sym = c.dataset.s, m = marketOf(sym);
      setMkt(m);
      $("#r-sym").value = m === "us" ? sym.replace(/^US\./, "") : sym;
      $("#r-main").value = c.dataset.main; $("#r-sub").value = c.dataset.sub;
    });
  }).catch(() => {});
  setMkt(mkt);
  $$("#r-range .chip").forEach(c => c.onclick = () => {
    $$("#r-range .chip").forEach(x => x.classList.toggle("on", x === c));
    days = c.dataset.r;
    $("#r-dates").hidden = days !== "custom";
  });
  $("#r-form").onsubmit = async e => {
    e.preventDefault();
    const raw = $("#r-sym").value.trim();
    if (!raw) return toast("请选择或输入代码");
    const from = days === "custom" ? $("#r-from").value : daysAgo(+days), to = days === "custom" ? $("#r-to").value : today();
    try {
      await api("/api/replays", {method: "POST", body: {symbol: toSymbol(raw, mkt), main: +$("#r-main").value, sub: +$("#r-sub").value, from, to}});
      toast("回放已开始"); load();
    } catch (err) { toast(err.message); }
  };
  load();
  return () => clearTimeout(timer);
};

// ================= 设置 =================
const SETTING_PAGES = [["source", "数据源"], ["notify", "通知"], ["look", "外观"], ["account", "账户"], ["update", "更新"]];
views.settings = r => {
  const page = SETTING_PAGES.some(([k]) => k === r.args[0]) ? r.args[0] : "source";
  const view = $("#view");
  view.innerHTML = `<div class="settings"><div class="page-head"><div><h1>设置</h1></div></div>
    <div class="tabs">${SETTING_PAGES.map(([k, n]) => `<a href="#/settings/${k}" class="${k === page ? "on" : ""}">${n}</a>`).join("")}</div>
    <div id="set-body"></div>
    ${page === "look" ? `<p class="credit">K 线图表使用 <a href="https://www.tradingview.com/" target="_blank" rel="noopener">TradingView</a> 的 Lightweight Charts™（Apache 2.0），版权归 TradingView, Inc. 所有。</p>` : ""}</div>`;
  settingPages[page]($("#set-body"));
};
const fmtBytes = b => b > 1 << 20 ? (b / (1 << 20)).toFixed(1) + " MB" : (b / 1024).toFixed(0) + " KB";
const settingPages = {
  async source(el) {
    let d;
    const draw = () => {
      const lb = d.longbridge;
      el.innerHTML = `
      <div class="panel"><h2>通达信行情</h2><p class="sub">A股、指数和期货的行情来源。每行一个服务器（IP:端口），留空使用内置列表；期货自动使用扩展行情服务器。</p>
        <div class="form"><textarea id="d-servers" rows="4" placeholder="${esc(d.defaultServers.join("\n"))}">${esc((d.servers || []).join("\n"))}</textarea>
        <div class="row"><span class="note grow">保存后所有品种会重新加载数据。</span><button class="btn primary" id="d-save-srv">保存</button></div></div></div>
      <div class="panel"><h2>长桥 OpenAPI <span class="badge dot ${d.longbridgeOK ? "ok" : ""}" style="margin-left:6px;vertical-align:2px">${d.longbridgeOK ? (d.longbridgeEnv ? "已配置（环境变量）" : "已配置") : "未配置"}</span></h2>
        <p class="sub">美股行情来源（实时、前复权）。在长桥开放平台创建应用后获取；Access Token 约 90 天过期，到期需要更新。未配置时不能添加美股。</p>
        <form class="form" id="d-lb" autocomplete="off">
          <label class="field"><span>App Key</span><input id="lb-key" value="${esc(lb.appKey)}" spellcheck="false"></label>
          <label class="field"><span>App Secret</span><input id="lb-secret" value="${esc(lb.appSecret)}" spellcheck="false" placeholder="${lb.appSecret ? "" : "未填写"}"></label>
          <label class="field"><span>Access Token</span><input id="lb-token" value="${esc(lb.accessToken)}" spellcheck="false"></label>
          <label class="field"><span>接入点</span><select id="lb-region"><option value=""${d.lbRegion ? "" : " selected"}>海外（longbridge.com）</option><option value="cn"${d.lbRegion === "cn" ? " selected" : ""}>国内（longbridge.cn）</option></select></label>
          <p class="note">在国内网络里，海外接入点的连接可能被直接断开（报错里有 “forcibly closed” 或 “connection reset”），这时选“国内”。改接入点立即生效，不用重新填凭证。</p>
          ${d.tokenKnown ? `<div class="kvline"><span>Token 到期</span><span>${esc(d.tokenExpires)}</span><span class="badge dot ${d.tokenDays < 0 ? "err" : d.tokenDays < 14 ? "warn" : "ok"}" style="margin-left:auto">${d.tokenDays < 0 ? "已过期" : "还剩 " + d.tokenDays + " 天"}</span></div>` : ""}
          <div id="lb-result"></div>
          <div class="row"><span class="note grow">已保存的密钥只显示首尾几位；不改就原样保留。</span>
            ${lb.appKey ? `<button type="button" class="btn ghost danger" id="lb-clear">清除</button>` : ""}
            ${d.longbridgeOK ? `<button type="button" class="btn" id="lb-test">测试连接</button>` : ""}<button class="btn primary">保存</button></div></form></div>
      <div class="panel"><h2>交易时段</h2><p class="sub">按各市场交易时段自动拉取：每根次周期 K 线收盘后拉一次，休市日和非交易时间自动跳过，不需要设置。以下为北京时间，仅供核对。</p>
        <div class="kv sessions">${d.sessions.map(x => `<span>${esc(x.market)}</span><span>${esc(x.hours)}</span>`).join("")}
          <span>近期休市（A股/期货）</span><span>${esc(d.cnHolidays.join("、") || "—")}</span>
          <span>近期休市（美股）</span><span>${esc(d.usHolidays.join("、") || "—")}</span></div>
        <p class="note" style="margin-top:10px">节假日前最后一个交易日的晚上没有夜盘。国内休市表已录入到 ${d.calendarUntil} 年；美股休市日按 NYSE 规则推算，提前收盘日按全天处理。</p></div>
      <div class="panel"><h2>本地缓存</h2><p class="sub">把拉取过的 K 线存在本地数据库，重启后只补拉缺的部分，启动快很多。</p>
        <label class="switch"><input type="checkbox" id="d-cache"${d.cache ? " checked" : ""}><span>启用本地行情缓存</span></label>
        <div style="margin-top:12px">
          <div class="kvline"><span>已缓存</span><span>${d.cacheInfo.symbols} 个品种，${d.cacheInfo.bars.toLocaleString()} 根 K 线</span></div>
          <div class="kvline"><span>数据库大小</span><span>${fmtBytes(d.cacheInfo.bytes)}</span><button class="btn sm ghost danger" id="d-clear" style="margin-left:auto">清空缓存</button></div>
        </div></div>`;
      const put = async (body, msg) => { try { d = await api("/api/settings/source", {method: "PUT", body}); draw(); toast(msg); } catch (e) { toast(e.message); } };
      $("#d-save-srv").onclick = () => put({servers: $("#d-servers").value.split(/\n|,/)}, "已保存，正在重新加载");
      $("#lb-region").onchange = e => put({lbRegion: e.target.value}, e.target.value ? "已改用国内接入点" : "已改用海外接入点");
      $("#d-lb").onsubmit = e => { e.preventDefault(); put({longbridge: {appKey: $("#lb-key").value, appSecret: $("#lb-secret").value, accessToken: $("#lb-token").value}}, "长桥凭证已保存"); };
      $("#lb-test")?.addEventListener("click", async e => {
        const b = e.currentTarget, box = $("#lb-result");
        b.disabled = true; b.textContent = "测试中…";
        try {
          const t = await api("/api/settings/longbridge/test", {method: "POST"});
          const exp = t.expires ? `Token 到期 ${esc(t.expires)}（${t.expired ? "已过期" : "还剩 " + t.daysLeft + " 天"}）` : "Token 到期时间读不出来";
          box.innerHTML = t.ok ? `<div class="kvline" style="color:var(--sell)">连接正常${t.quote ? "，取到报价 " + esc(t.quote) : ""}。${exp}</div>`
            : `<div class="err-box">连接失败：${esc(t.error)}<br>${exp}</div>`;
        } catch (err) { box.innerHTML = `<div class="err-box">${esc(err.message)}</div>`; }
        b.disabled = false; b.textContent = "测试连接";
      });
      $("#lb-clear")?.addEventListener("click", () => { if (confirm("清除长桥凭证？美股品种将无法取数。")) put({longbridge: {clear: true}}, "已清除"); });
      $("#d-cache").onchange = e => put({cache: e.target.checked}, e.target.checked ? "已启用缓存" : "已关闭缓存（已有缓存保留，不再读写）");
      $("#d-clear").onclick = async () => { if (!confirm("清空全部 K 线缓存？下次启动会全量拉取。")) return; try { d = await api("/api/cache/clear", {method: "POST"}); draw(); toast("已清空"); } catch (e) { toast(e.message); } };
    };
    try { d = await api("/api/settings/source"); draw(); } catch {}
  },
  async notify(el) {
    let d;
    try { d = await api("/api/settings/notify"); } catch { return; }
    const r = d.rules || {points: [], states: []};
    const tools = n => `<span class="grp-tools"><a href="#" data-group="${n}" data-v="1">全选</a><a href="#" data-group="${n}" data-v="0">清空</a></span>`;
    const box = (name, v, label, on, hint, tip) => `<label class="check${tip ? " has-tip" : ""}"><input type="checkbox" name="${name}" value="${esc(v)}"${on ? " checked" : ""}><span>${esc(label)}${hint ? `<small>${esc(hint)}</small>` : ""}</span>${tip ? `<button type="button" class="tip-btn" aria-label="判断条件" title="">?</button><div class="tip">${tip}</div>` : ""}</label>`;
    el.innerHTML = `<div class="panel"><h2>Webhook</h2><p class="sub">买卖点状态变化时以 POST 发送 JSON：{"title": "…", "description": "…"}。历史回放不推送。</p>
      <form class="form" id="n-form">
        <label class="field"><span>地址</span><input id="n-url" placeholder="https://…" value="${esc(d.webhook)}" autocomplete="off" spellcheck="false"></label>
        <div class="row"><label class="switch grow"><input type="checkbox" id="n-on"${d.paused ? "" : " checked"}><span>推送开启</span></label>
          <button type="button" class="btn sm ghost" data-set="all">全选</button><button type="button" class="btn sm ghost" data-set="default">恢复默认</button></div>
        <div class="hint" id="n-warn"></div>
        <div id="n-rules" class="form">
        <div class="field"><span class="grp-h">买卖点${tools("pt")}</span><div class="checks">
          ${["一买", "二买", "三买", "一卖", "二卖", "三卖"].map(p => box("pt", p, p, r.points.includes(p))).join("")}</div>
          <div class="hint"><a href="#" data-pick="pt" data-v="买">只选买点</a> · <a href="#" data-pick="pt" data-v="卖">只选卖点</a></div></div>
        <div class="field"><span class="grp-h">状态变化${tools("st")}</span><div class="checks">
          ${STATE_HELP.map(([v, , t]) => box("st", v, v, r.states.includes(v), "", t)).join("")}</div>
          <div class="hint">进入哪些状态时推送。前四项是值得关注的有效状态，后三项是结束。把鼠标移到 ? 上（或点一下）查看具体判断条件。</div></div>
        <div class="field"><span class="grp-h">其他${tools("x")}</span><div class="checks">
          ${OTHER_HELP.map(([v, label, t]) => box("x", v, label, v === "health" ? r.health !== false : r[v], "", t)).join("")}</div></div>
        </div>
        <div class="row" style="justify-content:flex-end"><button type="button" class="btn" id="n-test">发送测试消息</button><button class="btn primary">保存</button></div></form></div>`;
    const vals = n => $$(`input[name=${n}]:checked`, el).map(i => i.value);
    $$(".tip-btn", el).forEach(b => b.onclick = e => {
      e.preventDefault(); e.stopPropagation();
      const c = b.closest(".check"), open = !c.classList.contains("tip-open");
      $$(".check.tip-open", el).forEach(x => x.classList.remove("tip-open"));
      c.classList.toggle("tip-open", open);
    });
    // 鼠标：移到 ? 上即显示，移出卡片和说明即收起（点击过的保持打开）
    $$(".tip-btn", el).forEach(b => {
      const c = b.closest(".check");
      b.addEventListener("pointerenter", e => { if (e.pointerType === "mouse") c.classList.add("tip-hover"); });
      c.addEventListener("pointerleave", e => { if (e.pointerType === "mouse") c.classList.remove("tip-hover"); });
    });
    $$(".check .tip", el).forEach(t => t.onclick = e => { e.preventDefault(); e.stopPropagation(); });
    document.addEventListener("click", e => { if (!e.target.closest(".check.tip-open")) $$(".check.tip-open", el).forEach(x => x.classList.remove("tip-open")); });
    // 暂停用总开关：关掉时保留勾选、下面变灰，再打开即恢复；全部不勾而开关开着时提示不会推送任何事件
    const sync = () => {
      const on = $("#n-on").checked, x = vals("x");
      $("#n-rules").style.opacity = on ? "" : ".45";
      const none = !(vals("pt").length && vals("st").length) && !x.includes("stage") && !x.includes("background") && !x.includes("health");
      $("#n-warn").innerHTML = !on ? "推送已暂停，勾选项保留，重新打开即恢复。" : none ? `<span style="color:var(--warn)">当前勾选不会推送任何事件（买卖点和状态变化各至少要选一项）。</span>` : "";
    };
    const DEF = {pt: ["一买", "二买", "三买"], st: ["疑似", "确认", "观察窗口"], x: ["intraday", "health"]};
    const setAll = (name, fn) => $$(`input[name=${name}]`, el).forEach(i => i.checked = fn(i.value));
    $$("[data-group]", el).forEach(b => b.onclick = e => { e.preventDefault(); setAll(b.dataset.group, () => b.dataset.v === "1"); sync(); });
    $$("[data-pick]", el).forEach(a => a.onclick = e => { e.preventDefault(); setAll(a.dataset.pick, v => v.endsWith(a.dataset.v)); sync(); });
    $$("[data-set]", el).forEach(b => b.onclick = () => {
      for (const n of ["pt", "st", "x"]) setAll(n, v => b.dataset.set === "all" || DEF[n].includes(v));
      $("#n-on").checked = true; sync();
    });
    el.addEventListener("change", sync); sync();
    $("#n-form").onsubmit = async e => {
      e.preventDefault();
      const x = vals("x");
      const body = {webhook: $("#n-url").value, paused: !$("#n-on").checked,
        rules: {points: vals("pt"), states: vals("st"), intraday: x.includes("intraday"), stage: x.includes("stage"), background: x.includes("background"), health: x.includes("health")}};
      try { await api("/api/settings/notify", {method: "PUT", body}); toast("已保存"); } catch (err) { toast(err.message); }
    };
    $("#n-test").onclick = async () => {
      if (!confirm("向已保存的 webhook 地址发送一条测试消息？（未保存的修改请先保存）")) return;
      try { await api("/api/webhook/test", {method: "POST"}); toast("测试消息已发送"); } catch (e) { toast(e.message); }
    };
  },
  look(el) {
    const cur = localStorage.getItem("theme") || "auto";
    el.innerHTML = `<div class="panel"><h2>主题</h2><p class="sub">跟随系统时，手机或电脑切换深色模式后自动跟着变。只对当前设备生效。</p>
      <div class="radio-cards">${[["auto", "跟随系统", ""], ["light", "浅色", "l"], ["dark", "深色", "d"]].map(([k, n, c]) =>
        `<label class="${k === cur ? "on" : ""}"><input type="radio" name="theme" value="${k}"${k === cur ? " checked" : ""}><span class="theme-prev ${c}"><i></i><i></i></span>${n}</label>`).join("")}</div></div>
      <div class="panel"><h2>安装到主屏 / 桌面</h2><div id="install-box"></div></div>`;
    const box = $("#install-box", el);
    const draw = () => {
      const standalone = matchMedia("(display-mode: standalone)").matches || navigator.standalone;
      const ios = /iphone|ipad|ipod/i.test(navigator.userAgent) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
      box.innerHTML = standalone ? `<p class="sub" style="margin:0">已经是安装后的 App 窗口。断网时也能打开，显示最近一次的数据。</p>`
        : installEvt ? `<div class="row"><p class="sub grow" style="margin:0">安装后像 App 一样从桌面图标打开，独立窗口，断网时也能看到最近一次的数据。</p><button class="btn primary" id="install-btn">安装</button></div>`
        : ios ? `<p class="sub" style="margin:0">iPhone / iPad：用 Safari 打开本页，点底部的分享按钮，选“添加到主屏幕”。</p>`
        : `<p class="sub" style="margin:0">在浏览器菜单里选“安装应用”或“添加到主屏幕”。如果没有这一项，可能是已经安装过，或者当前浏览器不支持。</p>`;
      $("#install-btn", box)?.addEventListener("click", async () => {
        installEvt.prompt();
        const r = await installEvt.userChoice.catch(() => null);
        installEvt = null;
        if (r?.outcome === "accepted") toast("已安装");
        draw();
      });
    };
    draw();
    window.onbeforeinstallprompt_redraw = draw;
    $$("input[name=theme]", el).forEach(i => i.onchange = () => {
      localStorage.setItem("theme", i.value);
      document.documentElement.dataset.theme = i.value;
      $$(".radio-cards label", el).forEach(l => l.classList.toggle("on", $("input", l).checked));
      window.dispatchEvent(new Event("themechange"));
    });
  },
  async account(el) {
    let m;
    try { m = await api("/api/me"); } catch { return; }
    el.innerHTML = `<div class="panel"><h2>访问密码</h2>
      <p class="sub">${m.env ? "密码由启动时的环境变量 CHANALERT_PASSWORD 设置，这里不能修改。" : m.required ? "已设置访问密码，打开页面需要先登录（每台设备 30 天内免登录）。" : "当前没有设置密码，任何能访问这个地址的人都能查看和修改。通过公网访问时，强烈建议设置。"}</p>
      ${m.env ? "" : `<form class="form" id="p-form" autocomplete="off">
        ${m.required ? `<label class="field"><span>当前密码</span><input type="password" id="p-old" autocomplete="current-password"></label>` : ""}
        <label class="field"><span>${m.required ? "新密码" : "设置密码"}</span><input type="password" id="p-new" autocomplete="new-password" placeholder="至少 6 位"></label>
        <label class="field"><span>再输一次</span><input type="password" id="p-new2" autocomplete="new-password"></label>
        <div class="row" style="justify-content:flex-end">${m.required ? `<button type="button" class="btn ghost danger" id="p-remove">取消密码</button>` : ""}<button class="btn primary">保存</button></div></form>`}</div>
      ${m.required ? `<div class="panel"><div class="row"><div class="grow"><h2>退出登录</h2><p class="sub" style="margin:0">退出当前设备。</p></div><button class="btn" id="p-logout">${icon("logout")}退出</button></div></div>` : ""}`;
    const submit = async (nw) => {
      try {
        await api("/api/settings/password", {method: "PUT", body: {old: $("#p-old")?.value || "", new: nw}});
        me = await api("/api/me"); shell(); toast(nw ? "密码已保存" : "已取消密码"); settingPages.account(el);
      } catch (e) { toast(e.message); }
    };
    $("#p-form")?.addEventListener("submit", e => {
      e.preventDefault();
      if ($("#p-new").value !== $("#p-new2").value) return toast("两次输入的密码不一样");
      if (!$("#p-new").value) return toast("请输入新密码");
      submit($("#p-new").value);
    });
    $("#p-remove")?.addEventListener("click", () => { if (confirm("取消访问密码？之后任何能访问这个地址的人都能打开。")) submit(""); });
    $("#p-logout")?.addEventListener("click", async () => { await api("/api/logout", {method: "POST"}); navigator.serviceWorker?.controller?.postMessage("clear-api"); me.loggedIn = false; showLogin(); });
  },
  async update(el) {
    let v, rel = null, busy = false;
    try { v = await api("/api/update"); } catch { return; }
    const fmtDate = t => t ? new Date(t).toLocaleString("zh-CN", {timeZone: "Asia/Shanghai", year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false}) : "";
    const draw = (msg = "") => {
      const dev = !/^v\d+\.\d+\.\d+/.test(v.version);
      el.innerHTML = `<div class="panel"><h2>程序更新</h2>
        <p class="sub">从 GitHub Release 下载与本机系统匹配的最新版本（${esc(v.asset)}），校验 SHA256 后替换程序文件并自动重启。${v.samePID ? "重启用 exec 原地替换进程，进程号不变，systemd 等守护程序不会察觉。" : "Windows 上重启会启动一个新进程，进程号会变。"}</p>
        <div class="kvline"><span>当前版本</span><span>${esc(v.version)}${dev ? "（本地编译）" : ""}</span></div>
        <div class="kvline"><span>系统</span><span>${esc(v.os)}/${esc(v.arch)}，进程号 ${v.pid}</span></div>
        ${rel ? `<div class="kvline"><span>最新版本</span><span><a href="${esc(rel.url)}" target="_blank" rel="noopener">${esc(rel.latest)}</a>${rel.published ? "，" + fmtDate(rel.published) + " 发布" : ""}</span>
          <span class="badge dot ${rel.newer ? "warn" : "ok"}" style="margin-left:auto">${rel.newer ? "有新版本" : "已是最新"}</span></div>
          ${rel.notes ? `<p class="note" style="white-space:pre-wrap;margin:8px 0 0">${esc(rel.notes)}</p>` : ""}` : ""}
        <div id="u-msg" style="margin-top:12px">${msg}</div>
        <div class="row" style="justify-content:flex-end;margin-top:12px">
          <button class="btn" id="u-check"${busy ? " disabled" : ""}>检查更新</button>
          ${rel?.newer ? `<button class="btn primary" id="u-apply"${busy ? " disabled" : ""}>更新到 ${esc(rel.latest)} 并重启</button>` : ""}</div>
        <p class="note" style="margin-top:10px">需要能访问 github.com（会使用 HTTPS_PROXY 环境变量里的代理）。程序所在目录必须可写。${dev ? "本地编译的版本没有版本号，更新会换成正式发布版。" : ""}更新前建议备份数据目录。</p></div>`;
      $("#u-check", el).onclick = async e => {
        busy = true; e.currentTarget.textContent = "检查中…"; e.currentTarget.disabled = true;
        try { rel = await api("/api/update/check", {method: "POST"}); busy = false; draw(); }
        catch (err) { busy = false; draw(`<div class="err-box">${esc(err.message)}</div>`); }
      };
      $("#u-apply", el)?.addEventListener("click", async e => {
        if (!confirm(`下载 ${rel.latest} 并重启程序？重启期间（通常几秒）监控暂停。`)) return;
        busy = true; e.currentTarget.textContent = "下载中…"; e.currentTarget.disabled = true; $("#u-check", el).disabled = true;
        let r;
        try { r = await api("/api/update/apply", {method: "POST", body: {}}); }
        catch (err) { busy = false; draw(`<div class="err-box">更新失败：${esc(err.message)}</div>`); return; }
        $("#u-msg", el).innerHTML = `<div class="kvline">已安装 ${esc(r.version)}，正在重启…</div>`;
        // 等新进程起来（版本号变了）再刷新页面，最多等 1 分钟
        const until = Date.now() + 60000;
        const poll = async () => {
          try { const n = await api("/api/update"); if (n.version === r.version) { toast(`已更新到 ${r.version}`); setTimeout(() => location.reload(), 400); return; } } catch {}
          if (Date.now() < until) setTimeout(poll, 1500);
          else { busy = false; draw(`<div class="err-box">1 分钟内没等到新版本启动，请检查程序日志。</div>`); }
        };
        setTimeout(poll, 1500);
      });
    };
    draw();
  },
};

// ---------- PWA ----------
let installEvt = null; // Chrome / Edge / 安卓：浏览器允许安装时先存下，设置页的“安装”按钮再弹出
addEventListener("beforeinstallprompt", e => { e.preventDefault(); installEvt = e; window.onbeforeinstallprompt_redraw?.(); });
addEventListener("appinstalled", () => { installEvt = null; window.onbeforeinstallprompt_redraw?.(); });
if ("serviceWorker" in navigator && isSecureContext) navigator.serviceWorker.register("sw.js").catch(() => {});

// ---------- 启动 ----------
(async () => {
  try { me = await api("/api/me"); } catch { me = {required: false, loggedIn: true}; }
  shell();
  // 图表模块在 chart.js 里注册，等它加载完再渲染
  if (document.readyState === "complete") render(); else window.addEventListener("load", render);
})();

// 手机上向下滚动时收起顶部标题栏和底部导航，向上滚动或滚到底时再出现（图表页不收起）
(() => {
  let lastY = scrollY;
  addEventListener("scroll", () => {
    const y = scrollY, dy = y - lastY;
    if (Math.abs(dy) < 6) return;
    lastY = y;
    const bottom = y + innerHeight >= document.documentElement.scrollHeight - 4;
    const hide = innerWidth < 900 && !location.hash.startsWith("#/chart") && dy > 0 && y > 60 && !bottom;
    document.body.classList.toggle("bars-hidden", hide);
  }, {passive: true});
  addEventListener("hashchange", () => document.body.classList.remove("bars-hidden"));
})();
