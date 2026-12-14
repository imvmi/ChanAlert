// 图表：K线 + 笔/线段/中枢/买卖点，附图 MACD（与引擎同一算法），与主图横轴联动。
// 路由 #/chart/<代码>?level=day|main|sub
"use strict";
views.chart = r => {
  const view = $("#view");
  const st = {symbol: r.args[0] || "", level: r.params.level || "main", data: null, status: []};
  const layers = JSON.parse(localStorage.getItem("chartLayers") || "null") || {pens: true, ctr: true, pts: true, segs: false, past: true, macd: true};
  view.innerHTML = `<div class="chart-page">
    <div class="chart-head">
      <a class="btn sm ghost c-back" href="#/watch" title="返回监控">${icon("back")}<span class="hide-sm">监控</span></a>
      <select id="c-sym"></select><div class="seg" id="c-levels"></div>
      <button class="btn sm layers-btn" id="c-lbtn">${icon("filter")}<span class="hide-sm">图层</span></button>
      <div class="layers" id="c-layers">
        <label><input type="checkbox" data-l="pens"><span class="sw" style="background:var(--pen)"></span>笔</label>
        <label><input type="checkbox" data-l="ctr"><span class="sw" style="background:rgba(var(--ctr),.8)"></span>中枢</label>
        <label><input type="checkbox" data-l="pts">买卖点</label>
        <label><input type="checkbox" data-l="segs"><span class="sw" style="background:var(--seg)"></span>线段</label>
        <label><input type="checkbox" data-l="past">含已失效</label>
        <label><input type="checkbox" data-l="macd">MACD</label>
      </div></div>
    <div class="chart-info" id="c-info"></div>
    <div class="card chart-box"><div id="cwrap"><div id="chart"></div><canvas id="overlay"></canvas><div id="tip"></div><div id="cmsg">加载中…</div></div>
      <div id="mwrap"><div id="macd"></div><div id="mlegend"></div></div></div></div>`;
  $$("#c-layers input").forEach(i => { i.checked = !!layers[i.dataset.l]; i.onchange = () => { layers[i.dataset.l] = i.checked; localStorage.setItem("chartLayers", JSON.stringify(layers)); renderLayers(); }; });
  $("#c-lbtn").onclick = e => { e.stopPropagation(); $("#c-layers").classList.toggle("open"); };
  view.addEventListener("click", e => { if (!e.target.closest("#c-layers,#c-lbtn")) $("#c-layers").classList.remove("open"); });
  const narrow = () => innerWidth < 600;
  if (!window.LightweightCharts) { $("#cmsg").textContent = "图表库加载失败"; return; }

  const T0 = 86400, tOf = i => T0 + i * 60, iOf = t => Math.round((t - T0) / 60);
  const label = i => st.data?.labels[i] ?? "";
  const short = s => s.length > 10 ? s.slice(5) : s;
  const visible = x => x.active || layers.past;
  const fmt = v => +v.toFixed(3);
  const LC = LightweightCharts;
  let chart, candles, penLine, segLine, mchart, histS, difS, deaS, macdData = null, cmp = null, strikes = [];

  function theme() {
    const o = {layout: {background: {color: css("--panel")}, textColor: css("--muted")}, grid: {vertLines: {color: css("--line")}, horzLines: {color: css("--line")}}};
    chart?.applyOptions({...o, rightPriceScale: {borderColor: css("--line")}, timeScale: {borderColor: css("--line")}});
    mchart?.applyOptions({...o, grid: {vertLines: {color: css("--line")}, horzLines: {visible: false}}, rightPriceScale: {borderColor: css("--line")}});
    candles?.applyOptions({upColor: css("--buy"), downColor: css("--sell"), borderUpColor: css("--buy"), borderDownColor: css("--sell"), wickUpColor: css("--buy"), wickDownColor: css("--sell")});
    penLine?.applyOptions({color: css("--pen")}); segLine?.applyOptions({color: css("--seg")});
    difS?.applyOptions({color: css("--text")}); deaS?.applyOptions({color: css("--dea")});
    renderLayers();
  }
  function build() {
    chart = LC.createChart($("#chart"), {
      autoSize: true, layout: {fontSize: 12, attributionLogo: false}, // 署名放在“设置”页底部
      rightPriceScale: {minimumWidth: 72},
      timeScale: {rightOffset: 6, tickMarkFormatter: t => short(label(iOf(t)))},
      localization: {timeFormatter: t => label(iOf(t))},
      crosshair: {mode: LC.CrosshairMode.Normal},
      handleScroll: {mouseWheel: true, pressedMouseMove: true, horzTouchDrag: true, vertTouchDrag: false},
      handleScale: {mouseWheel: true, pinch: true, axisPressedMouseMove: true},
    });
    candles = chart.addCandlestickSeries({priceLineVisible: false});
    penLine = chart.addLineSeries({lineWidth: 1, priceLineVisible: false, lastValueVisible: false, crosshairMarkerVisible: false});
    segLine = chart.addLineSeries({lineWidth: 2, priceLineVisible: false, lastValueVisible: false, crosshairMarkerVisible: false});
    mchart = LC.createChart($("#macd"), {
      autoSize: true, layout: {fontSize: 11, attributionLogo: false},
      rightPriceScale: {minimumWidth: 72, scaleMargins: {top: .14, bottom: .06}},
      timeScale: {visible: false, rightOffset: 6},
      localization: {timeFormatter: t => label(iOf(t))},
      crosshair: {mode: LC.CrosshairMode.Normal, horzLine: {visible: false}},
      handleScroll: {mouseWheel: true, pressedMouseMove: true, horzTouchDrag: true, vertTouchDrag: false},
      handleScale: {mouseWheel: true, pinch: true, axisPressedMouseMove: false},
    });
    histS = mchart.addHistogramSeries({priceLineVisible: false, lastValueVisible: false, base: 0});
    difS = mchart.addLineSeries({lineWidth: 1, priceLineVisible: false, lastValueVisible: false, crosshairMarkerVisible: false});
    deaS = mchart.addLineSeries({lineWidth: 1, priceLineVisible: false, lastValueVisible: false, crosshairMarkerVisible: false});
    let syncing = false;
    const sync = (a, b) => a.timeScale().subscribeVisibleLogicalRangeChange(rg => {
      if (syncing || !rg) return;
      syncing = true; b.timeScale().setVisibleLogicalRange(rg); syncing = false;
    });
    sync(chart, mchart); sync(mchart, chart);
    mchart.subscribeCrosshairMove(p => {
      legend(p.time ? iOf(p.time) : null);
      if (p.time && st.data?.bars[iOf(p.time)]) chart.setCrosshairPosition(st.data.bars[iOf(p.time)][3], p.time, candles);
      else chart.clearCrosshairPosition();
    });
    chart.subscribeCrosshairMove(p => {
      legend(p.time ? iOf(p.time) : null);
      if (p.time && macdData?.[iOf(p.time)] && layers.macd) mchart.setCrosshairPosition(macdData[iOf(p.time)].dif, p.time, difS);
      else mchart.clearCrosshairPosition();
      const tip = $("#tip");
      if (!st.data || !p.time) { tip.style.display = "none"; return; }
      const i = iOf(p.time), b = st.data.bars[i];
      if (!b) { tip.style.display = "none"; return; }
      const pts = st.data.points.filter(x => x.i === i && visible(x));
      tip.innerHTML = `<b>${esc(label(i))}</b> 开 ${b[0]} 高 ${b[1]} 低 ${b[2]} 收 ${b[3]}` +
        pts.map(x => `<div style="color:${x.buy ? css("--buy") : css("--sell")}">${esc(x.point)}：${esc(x.state)}${x.short ? "，" + esc(x.short) : ""}</div>`).join("");
      tip.style.display = "block";
    });
    theme();
  }

  async function loadSymbols() {
    try { const d = await api("/api/status"); mergeNames(d.names); st.status = d.symbols || []; } catch { return; }
    if (!st.symbol && st.status.length) st.symbol = st.status[0].symbol;
    const sel = $("#c-sym");
    sel.innerHTML = st.status.map(s => `<option value="${esc(s.symbol)}">${esc(nameOf(s.symbol) || s.symbol)}</option>`).join("");
    if (st.symbol && !st.status.some(s => s.symbol === st.symbol)) sel.add(new Option(st.symbol, st.symbol));
    sel.value = st.symbol;
    drawLevels();
  }
  function drawLevels() {
    const s = st.status.find(x => x.symbol === st.symbol);
    const o = [];
    if (!s || s.main < 1440) o.push(["day", "日线"]);
    o.push(["main", s ? pname(s.main) : "主周期"]);
    o.push(["sub", s ? pname(s.sub) : "次周期"]);
    $("#c-levels").innerHTML = o.map(([k, n]) => `<button data-l="${k}" class="${k === st.level ? "on" : ""}">${esc(n)}</button>`).join("");
    $$("#c-levels button").forEach(b => b.onclick = () => { st.level = b.dataset.l; drawLevels(); load(true); });
  }
  async function load(fit) {
    if (!st.symbol) { $("#cmsg").innerHTML = `还没有监控的品种，先在 <a href="#/watch">监控</a> 里添加。`; return; }
    history.replaceState(null, "", `#/chart/${encodeURIComponent(st.symbol)}?level=${st.level}`);
    let d;
    try { d = await api(`/api/chart?symbol=${encodeURIComponent(st.symbol)}&level=${st.level}`); }
    catch (e) { $("#cmsg").style.display = "flex"; $("#cmsg").textContent = e.message; return; }
    const range = fit ? null : chart.timeScale().getVisibleLogicalRange();
    st.data = d;
    $("#cmsg").style.display = "none";
    candles.setData(d.bars.map((b, i) => ({time: tOf(i), open: b[0], high: b[1], low: b[2], close: b[3]})));
    renderLayers();
    if (fit) {
      // 默认显示最近 100（手机）/ 240 根；最近一个买卖点在这之外时往左扩到包含它，最多 400 根
      let n = innerWidth < 700 ? 100 : 240;
      const lastPt = Math.max(-1, ...d.points.filter(visible).map(x => x.i));
      if (layers.pts && lastPt >= 0 && d.bars.length - lastPt + 15 > n) n = Math.min(400, d.bars.length - lastPt + 15);
      chart.timeScale().setVisibleLogicalRange({from: Math.max(0, d.bars.length - n), to: d.bars.length + 4});
    }
    else if (range) chart.timeScale().setVisibleLogicalRange(range);
    const last = d.centers[d.centers.length - 1];
    $("#c-info").innerHTML = `<span class="more">${esc(d.level)}${d.main ? "（主级别）" : ""}</span><span>走势 <b>${esc(d.trend)}</b></span>` +
      (d.position ? `<span>位置 <b>${esc(d.position)}</b></span>` : "") +
      (last ? `<span>中枢 <b>${fmt(last.zd)}–${fmt(last.zg)}</b><i class="more">（${esc(short(label(last.a)))} – ${esc(short(label(last.b)))}，${last.n} ${esc(d.unit || "笔")}${last.note ? "，" + esc(last.note) : ""}）</i></span>` : "") +
      `<span class="more">判断 <b>${esc(d.brief)}</b></span><span class="more">最新 K 线 ${esc(label(d.bars.length - 1))}${st.symbol.startsWith("US.") ? "（美东时间）" : ""}</span><a class="info-more" href="#">详情</a>`;
    $("#c-info .info-more").onclick = e => { e.preventDefault(); const o = $("#c-info").classList.toggle("open"); e.target.textContent = o ? "收起" : "详情"; };
  }

  // MACD(12,26,9)，与引擎同一算法（DEA 从 0 起算），用于背驰面积比较
  function macdOf(bars) {
    let fast = 0, slow = 0, dea = 0;
    return bars.map((b, i) => {
      const c = b[3];
      if (i === 0) fast = slow = c; else { fast += 2 / 13 * (c - fast); slow += 2 / 27 * (c - slow); }
      const dif = fast - slow;
      dea += 2 / 10 * (dif - dea);
      return {dif, dea, hist: 2 * (dif - dea)};
    });
  }
  // 背驰比较：最后中枢的进入笔（中枢前一笔）与同向的离开段（中枢之后到最新K线），按方向累计柱面积
  function compareAreas(d) {
    cmp = null;
    const c = d.centers[d.centers.length - 1];
    if (!c) return;
    const k = d.pens.findIndex(p => p.i === c.a);
    if (k < 1) return;
    const enter = [d.pens[k - 1].i, c.a], leave = [c.b, d.bars.length - 1];
    const down = d.pens[k - 1].p > d.pens[k].p;
    const area = ([a, b]) => { let s = 0; for (let i = a; i <= b; i++) s += down ? Math.max(-macdData[i].hist, 0) : Math.max(macdData[i].hist, 0); return s; };
    const same = d.position === (down ? "向下离开中枢" : "向上离开中枢");
    cmp = {enter, leave: same ? leave : null, down, ea: area(enter), la: same ? area(leave) : 0, same, pos: d.position};
  }
  const inRange = (i, rg) => rg && i >= rg[0] && i <= rg[1];
  function legend(i) {
    if (!macdData) return;
    const m = macdData[i ?? macdData.length - 1];
    if (!m) return;
    const f = v => Math.abs(v) >= 100 ? v.toFixed(1) : Math.abs(v) >= 1 ? v.toFixed(2) : v.toFixed(3);
    let s = `MACD(12,26,9) DIF <b style="color:${css("--text")}">${f(m.dif)}</b> DEA <b style="color:${css("--dea")}">${f(m.dea)}</b> 柱 <b>${f(m.hist)}</b>`;
    if (cmp && cmp.same) s += `<span class="cmp"><br>背驰比较（加深的柱）：进入笔${cmp.down ? "绿" : "红"}柱面积 ${f(cmp.ea)}，离开段 ${f(cmp.la)}` + (cmp.ea > 0 ? `，比 ${(cmp.la / cmp.ea).toFixed(2)}${cmp.la < cmp.ea ? "（力度减弱）" : "（力度未减）"}` : "") + "</span>";
    else if (cmp) s += `<span class="cmp"><br>最后中枢进入笔${cmp.down ? "向下" : "向上"}，现在${esc(cmp.pos || "在中枢内")}，不做背驰比较（加深的柱为进入笔）</span>`;
    $("#mlegend").innerHTML = s;
  }
  function renderMacd() {
    const d = st.data;
    $("#mwrap").style.display = layers.macd ? "" : "none";
    if (!d || !layers.macd) return;
    macdData = macdOf(d.bars);
    compareAreas(d);
    const up = css("--buy"), dn = css("--sell");
    const alpha = c => c.startsWith("#") && c.length === 7 ? c + "66" : c;
    histS.setData(macdData.map((m, i) => {
      const base = m.hist >= 0 ? up : dn;
      return {time: tOf(i), value: m.hist, color: cmp && (inRange(i, cmp.enter) || inRange(i, cmp.leave)) ? base : alpha(base)};
    }));
    difS.setData(macdData.map((m, i) => ({time: tOf(i), value: m.dif})));
    deaS.setData(macdData.map((m, i) => ({time: tOf(i), value: m.dea})));
    legend(null);
    const rg = chart.timeScale().getVisibleLogicalRange();
    if (rg) mchart.timeScale().setVisibleLogicalRange(rg);
  }
  function renderLayers() {
    const d = st.data;
    if (!d) return;
    renderMacd();
    penLine.setData(layers.pens ? d.pens.map(p => ({time: tOf(p.i), value: p.p})) : []);
    segLine.setData(layers.segs ? d.segs.map(p => ({time: tOf(p.i), value: p.p})) : []);
    // 标记带状态：确认/成立用实心箭头，待定/疑似/观察窗口用圆点，失效用灰色方块，窗口关闭用灰色箭头；
    // 已关闭 / 失效 / 撤销的点只写点名，再在覆盖层上给这段文字画一条删除线（图表库的标记文字不支持样式）；
    // 同一根 K 线同一方向的多个点合并成一个标记，文字用“ / ”隔开
    const SHORT = {"观察窗口": "观察", "窗口关闭": "关闭"};
    const shortState = x => { const t = x.state.replace(/（.*$/, ""); return /失效/.test(t) ? "失效" : /撤销/.test(t) ? "撤销" : /关闭/.test(t) ? "关闭" : SHORT[t] || t; };
    const groups = new Map();
    for (const x of d.points.filter(visible)) {
      const k = x.i + (x.buy ? "b" : "s");
      if (!groups.has(k)) groups.set(k, []);
      groups.get(k).push(x);
    }
    const ended = y => /^(失效|撤销|关闭)$/.test(shortState(y));
    const marks = [];
    strikes = [];
    for (const xs of groups.values()) {
      xs.sort((a, b) => b.active - a.active);
      const x = xs[0], st = shortState(x), dead = st === "失效" || st === "撤销";
      const pending = x.active && !/确认|成立|走强|走弱/.test(st);
      // 每段文字：[内容, 是否画删除线]；手机上同名点只写一次，全部结束了才画线
      const parts = narrow()
        ? [...new Set(xs.map(y => y.point))].map(n => [n, xs.filter(y => y.point === n).every(ended)])
        : xs.map(y => ended(y) ? [y.point, true] : [y.point + "·" + shortState(y), false]);
      const sep = narrow() ? "/" : " / ";
      const m = {
        time: tOf(x.i), position: x.buy ? "belowBar" : "aboveBar",
        shape: dead ? "square" : pending ? "circle" : x.buy ? "arrowUp" : "arrowDown",
        color: x.active ? (x.buy ? css("--buy") : css("--sell")) : css("--faint"),
        size: narrow() ? (pending || dead ? 1 : 1.4) : pending || dead ? 0.6 : 1,
        text: parts.map(p => p[0]).join(sep),
        _i: x.i,
      };
      marks.push(m);
      if (layers.pts && parts.some(p => p[1])) strikes.push({i: x.i, buy: x.buy, size: m.size, color: m.color, parts, sep});
    }
    candles.setMarkers(layers.pts ? marks.sort((a, b) => a._i - b._i).map(({_i, ...m}) => m) : []);
  }

  // 中枢方框画在覆盖层上：核心 ZD–ZG 填充，波动区间 DD–GG 虚线
  const ov = $("#overlay"), ctx = ov.getContext("2d");
  let raf = 0;
  function drawBoxes() {
    raf = requestAnimationFrame(drawBoxes);
    const dpr = devicePixelRatio || 1, w = ov.clientWidth, h = ov.clientHeight;
    if (ov.width !== w * dpr || ov.height !== h * dpr) { ov.width = w * dpr; ov.height = h * dpr; }
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, w, h);
    const d = st.data;
    if (!d || !chart) return;
    const plotW = chart.timeScale().width();
    ctx.save(); ctx.beginPath(); ctx.rect(0, 0, plotW, h - 28); ctx.clip();
    const sets = [];
    if (layers.ctr) sets.push([d.centers, css("--ctr")]);
    if (layers.segs) sets.push([d.segCenters, "147,51,234"]);
    for (const [boxes, rgb] of sets) for (const c of boxes) {
      const x1 = chart.timeScale().logicalToCoordinate(c.a), x2 = chart.timeScale().logicalToCoordinate(c.b);
      if (x1 == null || x2 == null || x2 < 0 || x1 > plotW) continue;
      const yg = candles.priceToCoordinate(c.zg), yd = candles.priceToCoordinate(c.zd);
      const yG = candles.priceToCoordinate(c.gg), yD = candles.priceToCoordinate(c.dd);
      if (yg == null || yd == null) continue;
      ctx.fillStyle = `rgba(${rgb},.16)`; ctx.strokeStyle = `rgba(${rgb},.9)`; ctx.lineWidth = 1; ctx.setLineDash([]);
      ctx.fillRect(x1, yg, x2 - x1, yd - yg); ctx.strokeRect(x1, yg, x2 - x1, yd - yg);
      ctx.setLineDash([4, 3]); ctx.strokeStyle = `rgba(${rgb},.45)`;
      ctx.strokeRect(x1, yG, x2 - x1, yD - yG);
      if (c.note) {
        ctx.setLineDash([]); ctx.fillStyle = `rgba(${rgb},1)`; ctx.font = (narrow() ? "10" : "11") + "px sans-serif";
        const t = c.n + (c.note.includes("升级") ? "·升级" : "·扩张");
        if (narrow()) { ctx.textAlign = "right"; ctx.fillText(t, x2 - 3, yG + 11); ctx.textAlign = "left"; } else ctx.fillText(t, x1 + 3, yG - 3);
      }
    }
    drawStrikes(plotW, h - 28);
    ctx.restore();
  }
  // 按图表库（v4.2）摆放标记文字的规则算出文字中心，画删除线：
  // 形状边长 = 偶数化(barSpacing 夹在 12–30)×size，间距 m = max(barSpacing×0.1 取奇数, 3)，
  // 上方：形状中心 = 最高价 y − 边长/2 − m，文字中心 = 形状中心 − 边长/2 − 0.6×字号；下方对称再多一个 m
  function drawStrikes(plotW, plotH) {
    if (!strikes.length) return;
    const ts = chart.timeScale(), bars = st.data.bars, lay = chart.options().layout;
    const odd = v => { const c = Math.ceil(v); return c % 2 === 0 ? c - 1 : c; };
    const clamp = v => Math.min(Math.max(v, 12), 30);
    const x0 = ts.logicalToCoordinate(0), x1 = ts.logicalToCoordinate(1);
    if (x0 == null || x1 == null) return;
    const bs = x1 - x0, base = (c => c % 2 ? c - 1 : c)(Math.ceil(odd(clamp(bs)))), gap = Math.max(odd(clamp(bs) * .1), 3), fs = lay.fontSize;
    ctx.font = `${fs}px ${lay.fontFamily}`; ctx.setLineDash([]); ctx.lineWidth = 1;
    for (const s of strikes) {
      const x = ts.logicalToCoordinate(s.i), b = bars[s.i];
      if (x == null || !b || x < -50 || x > plotW + 50) continue;
      const d = base * Math.max(s.size, 0), f = d / 2;
      const yp = candles.priceToCoordinate(s.buy ? b[2] : b[1]);
      if (yp == null) continue;
      const y = Math.round(s.buy ? yp + f + gap + f + gap + .6 * fs : yp - f - gap - f - .6 * fs) + .5;
      if (y < 0 || y > plotH) continue;
      const w = ctx.measureText(s.parts.map(p => p[0]).join(s.sep)).width;
      let cx = x - w / 2;
      ctx.strokeStyle = s.color; ctx.beginPath();
      s.parts.forEach(([t, on], k) => {
        const tw = ctx.measureText(t).width;
        if (on) { ctx.moveTo(cx - 1, y); ctx.lineTo(cx + tw + 1, y); }
        cx += tw + (k < s.parts.length - 1 ? ctx.measureText(s.sep).width : 0);
      });
      ctx.stroke();
    }
  }

  $("#c-sym").onchange = e => { st.symbol = e.target.value; drawLevels(); load(true); };
  // 手机上从屏幕左边缘（20px 内）右滑返回监控；在图表中间拖动不受影响
  let sw = null;
  const page = $(".chart-page");
  const tStart = e => { const t = e.touches[0]; sw = e.touches.length === 1 && t.clientX < 20 && narrow() ? {x: t.clientX, y: t.clientY, dx: 0} : null; };
  const tMove = e => {
    if (!sw) return;
    const t = e.touches[0]; sw.dx = t.clientX - sw.x;
    if (Math.abs(t.clientY - sw.y) > Math.max(40, sw.dx)) { sw = null; page.style.transform = ""; return; }
    e.stopPropagation(); if (e.cancelable) e.preventDefault();
    page.style.transition = "none"; page.style.transform = `translateX(${Math.max(0, sw.dx) * .6}px)`;
  };
  const tEnd = () => {
    if (!sw) return;
    const go = sw.dx > 80; sw = null;
    page.style.transition = "transform .18s"; page.style.transform = go ? "translateX(60%)" : "";
    if (go) setTimeout(() => { location.hash = "#/watch"; }, 120);
  };
  document.addEventListener("touchstart", tStart, {capture: true, passive: true});
  document.addEventListener("touchmove", tMove, {capture: true, passive: false});
  document.addEventListener("touchend", tEnd, {capture: true});
  document.addEventListener("touchcancel", tEnd, {capture: true});
  let wasNarrow = narrow();
  const onResize = () => { if (narrow() !== wasNarrow) { wasNarrow = narrow(); renderLayers(); } };
  window.addEventListener("resize", onResize);
  const mq = matchMedia("(prefers-color-scheme: dark)");
  const onTheme = () => setTimeout(theme, 0);
  mq.addEventListener("change", onTheme);
  window.addEventListener("themechange", onTheme);
  build();
  (async () => { await loadSymbols(); await load(true); drawBoxes(); })();
  const timer = setInterval(() => load(false), 60000);
  return () => {
    clearInterval(timer); cancelAnimationFrame(raf);
    window.removeEventListener("resize", onResize);
    document.removeEventListener("touchstart", tStart, {capture: true}); document.removeEventListener("touchmove", tMove, {capture: true});
    document.removeEventListener("touchend", tEnd, {capture: true}); document.removeEventListener("touchcancel", tEnd, {capture: true});
    mq.removeEventListener("change", onTheme); window.removeEventListener("themechange", onTheme);
    chart.remove(); mchart.remove();
  };
};
