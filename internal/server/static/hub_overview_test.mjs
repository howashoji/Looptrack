// ハブの横断の要約（4 区画）の検査（node --test internal/server/static/hub_overview_test.mjs）。
// 描画は render.js の hubOverview を直に呼び、取り直しは実物の hub.js を DOM と fetch と時計を差し替えた中で読み込んで確かめる。
import { test } from "node:test";
import assert from "node:assert/strict";
import { hubOverview, hubFailed } from "./render.js";

const T = {
  ov_yours_h: "あなたの作業", ov_yours_total: "対応が要るもの {count} 件", ov_yours_none: "いま対応が要るものはありません。",
  ov_inbox: "全プロジェクトの判断の依頼を見る", ov_progress_h: "進行中の作業", ov_progress_none: "進行中のイシューはありません。",
  ov_sessions_h: "動いているセッション", ov_sessions_none: "動いているセッションはありません。",
  ov_bugs_h: "未解決の bug", ov_bugs_none: "未解決の bug はありません。", ov_recent_h: "最近の動き", ov_recent_none: "まだイシューがありません。",
  ov_count: "{count} 件", ov_more: "ほか {count} 件", ov_failed: "読み込めなかったプロジェクトがあります: {names}",
  need_decisions: "判断待ち {count} 件", need_in_review: "レビュー待ち {count} 件", need_feedback: "未応答のフィードバック {count} 件"
};

function issue(slug, name, id, title, extra) {
  return Object.assign({ slug, name, id, title, type: "task", status: "In Progress", priority: "P1", updated: "2026-12-06 08:00" }, extra);
}

const DATA = {
  generated: "2026-12-06 08:10", projects: 2, failed: [],
  yours: { decisions: 2, in_review: 1, feedback: 0, total: 3, more: 0,
    rows: [{ slug: "alpha", name: "アルファ", decisions: 2, in_review: 1, feedback: 0, total: 3 }] },
  in_progress: { count: 1, more: 0, issues: [issue("alpha", "アルファ", "ALP-0001", "進めているもの")],
    sessions: [{ slug: "alpha", name: "アルファ", user: "ed", machine: "box-a", agent: "claude", branch: "feature/x", state: "waiting",
      state_text: "返答待ち（1 件）", issues: ["ALP-0001"], seen: "2026-12-06 08:09" }], sessions_more: 0 },
  bugs: { count: 12, more: 4, issues: [issue("beta", "ベータ", "BET-0003", "落ちる", { type: "bug", status: "Todo", priority: "P0" })] },
  recent: { count: 2, more: 0, issues: [issue("beta", "ベータ", "BET-0003", "落ちる", { status: "Todo" }), issue("alpha", "アルファ", "ALP-0001", "進めているもの")] }
};

test("4 区画を描き、各行がプロジェクトの名前とイシューへのリンクを持つ", () => {
  const html = hubOverview(DATA, "/im", T);
  for (const key of ["yours", "progress", "bugs", "recent"]) {
    assert.ok(html.includes('data-ov="' + key + '"'), key + " の区画が無い");
  }
  assert.ok(html.includes("対応が要るもの 3 件"), "あなたの作業の合計");
  assert.ok(html.includes('href="/im/p/alpha/decisions" data-need="decisions" data-n="2"'), "あなたの作業の行から受信箱へ");
  assert.ok(html.includes('data-progress="ALP-0001"') && html.includes('href="/im/p/alpha/#ALP-0001"'), "進行中のイシューへのリンク");
  assert.ok(html.includes('data-session="alpha" data-state="waiting"') && html.includes('href="/im/p/alpha/decisions">返答待ち（1 件）'), "返答待ちのセッションは受信箱へ");
  assert.ok(html.includes('data-bug="BET-0003"') && html.includes('href="/im/p/beta/">ベータ</a>'), "bug の行にプロジェクトの名前とリンク");
  assert.ok(html.includes("ほか 4 件"), "切り詰めた件数");
  assert.ok(html.indexOf('data-recent="BET-0003"') < html.indexOf('data-recent="ALP-0001"'), "最近の動きはサーバの並びのまま");
  assert.ok(!html.includes("ovfailed"), "失敗が無ければ知らせを出さない（対照）");
});

test("あなたの作業から全プロジェクトの受信箱 /decisions へ辿れる", () => {
  const html = hubOverview(DATA, "/im", T);
  assert.ok(html.includes('<a href="/im/decisions" data-link="decisions">全プロジェクトの判断の依頼を見る</a>'));
  // 対応が要るものが無くても入口は残す
  const empty = hubOverview({ yours: { total: 0, rows: [] } }, "/im", T);
  assert.ok(empty.includes('href="/im/decisions"'));
  assert.ok(empty.includes("いま対応が要るものはありません。") && empty.includes("進行中のイシューはありません。")
    && empty.includes("未解決の bug はありません。") && empty.includes("まだイシューがありません。"));
});

test("値は esc / attr を通して埋める", () => {
  const evil = '<img src=x onerror="alert(1)">';
  const d = {
    failed: [{ slug: "z", name: evil }],
    yours: { total: 1, rows: [{ slug: 'a"b', name: evil, decisions: 1, in_review: 0, feedback: 0, total: 1 }] },
    in_progress: { count: 1, issues: [issue('a"b', evil, 'X"1', evil)],
      sessions: [{ slug: "a", name: evil, user: evil, machine: evil, branch: evil, state: '"x', state_text: evil, issues: [evil], seen: evil }] },
    bugs: { count: 1, issues: [issue("a", evil, "B-1", evil, { priority: evil })] },
    recent: { count: 1, issues: [issue("a", evil, "R-1", evil, { status: evil, updated: evil })] }
  };
  const html = hubOverview(d, "/im", T);
  assert.ok(!html.includes("<img"), "タグがそのまま入った");
  assert.ok(!html.includes('onerror="'), "属性がそのまま入った");
  assert.ok(html.includes("&lt;img src=x onerror=&quot;alert(1)&quot;&gt;"), "エスケープした値が出る（対照）");
  assert.ok(html.includes('data-progress="X&quot;1"') && html.includes('data-state="&quot;x"'), "属性値の引用符をエスケープする");
  assert.ok(html.includes('href="/im/p/a%22b/#X%221"'), "URL の部分は encodeURIComponent を通す");
  assert.ok(html.includes("ovfailed"), "読み込めなかったプロジェクトを知らせる");
});

// 最小の要素（hub.js と render.js の paint が触る分だけ）。
function el() {
  return { textContent: "", innerHTML: "", dataset: {}, style: {}, querySelectorAll: () => [] };
}

test("要約の取り直しは前の取得が終わってから予約し、カードより間隔を空ける", async () => {
  const saved = {
    document: globalThis.document, fetch: globalThis.fetch,
    setTimeout: globalThis.setTimeout, clearTimeout: globalThis.clearTimeout,
    setInterval: globalThis.setInterval, location: globalThis.location
  };
  const timers = [];
  let intervals = 0;
  const calls = [];   // 要約の取得ごとの { resolve }
  const els = { grid: el(), sub: el(), overview: el() };
  try {
    globalThis.document = { body: { dataset: { base: "/im" } }, getElementById: id => els[id] || null };
    globalThis.location = { href: "" };
    // カードの取得は終わらせない（その予約は timers に入らない）。要約の取得だけを数える
    globalThis.fetch = url => new Promise(resolve => { if (String(url).endsWith("/api/v1/overview")) calls.push({ resolve }); });
    globalThis.setTimeout = (fn, ms) => { timers.push({ fn, ms }); return timers.length; };
    globalThis.clearTimeout = () => {};
    globalThis.setInterval = () => { intervals++; return 0; };

    const hub = await import("./hub.js?overview-test");
    assert.ok(hub.OVERVIEW_INTERVAL > 4000, "要約の間隔はカード（4 秒）より長い");
    assert.equal(calls.length, 1, "読み込んだ直後に 1 回取る");
    assert.equal(intervals, 0, "setInterval は前の取得の完了を待たないので使わない");
    assert.equal(timers.length, 0, "取得が終わる前に次を予約しない");

    await new Promise(r => saved.setTimeout(r, 0));
    assert.equal(calls.length, 1, "前の取得の途中で次の取得を始めない");

    calls[0].resolve({ status: 200, ok: true, json: async () => DATA });
    for (let i = 0; i < 10 && timers.length === 0; i++) await new Promise(r => saved.setTimeout(r, 0));
    assert.equal(timers.length, 1, "取得が終わったら次を 1 件予約する");
    assert.equal(timers[0].ms, hub.OVERVIEW_INTERVAL);
    assert.ok(els.overview.innerHTML.includes('data-ov="yours"'), "応答で 4 区画を描いた（対照）");

    timers.shift().fn();
    await new Promise(r => saved.setTimeout(r, 0));
    assert.equal(calls.length, 2, "予約の時刻に次を取る");
    assert.equal(timers.length, 0, "2 回目の取得が終わるまで次を予約しない");
  } finally {
    Object.assign(globalThis, saved);
  }
});

test("カードの上に、読み取れなかったプロジェクトを要約と同じ見た目で示す", () => {
  const html = hubFailed([{ slug: "a", name: "アルファ" }, { slug: "b", name: "" }], T);
  assert.ok(html.includes('class="ovfailed" data-failed="2"'), "要約と同じ ovfailed の段落");
  assert.ok(html.includes("読み込めなかったプロジェクトがあります: アルファ, b"), "名前（無ければ slug）を並べる");
  assert.equal(html, hubOverview({ failed: [{ slug: "a", name: "アルファ" }, { slug: "b", name: "" }] }, "/im", T).split('<div class="ovgrid">')[0], "要約の failed と同じ文面");
  assert.equal(hubFailed([], T), "", "失敗が無ければ何も出さない（対照）");
  assert.equal(hubFailed(undefined, T), "");
});

test("ハブはカードの応答の failed をカードの上に描く", async () => {
  const saved = {
    document: globalThis.document, fetch: globalThis.fetch,
    setTimeout: globalThis.setTimeout, clearTimeout: globalThis.clearTimeout,
    setInterval: globalThis.setInterval, location: globalThis.location
  };
  const els = { grid: el(), sub: el(), overview: el(), i18n: { textContent: JSON.stringify(T) } };
  try {
    globalThis.document = { body: { dataset: { base: "/im" } }, getElementById: id => els[id] || null };
    globalThis.location = { href: "" };
    const timers = []; globalThis.setTimeout = (fn, ms) => { timers.push({ fn, ms }); return timers.length; };   // 次の取得は予約だけして走らせない
    globalThis.clearTimeout = () => {};
    globalThis.setInterval = () => 0;
    const card = { slug: "ok", name: "OK", prefix: "OK", counts: { open: 1, in_progress: 0, ready: 0, open_bugs: 0, total: 1, closed: 0, updated: "" }, attention: { decisions: 0, in_review: 0, feedback: 0 } };
    // 要約の取得は終わらせない（カードの応答だけを見る）
    globalThis.fetch = url => String(url).endsWith("/api/v1/projects")
      ? Promise.resolve({ status: 200, ok: true, json: async () => ({ projects: [card], failed: [{ slug: "ng", name: "壊れた" }], generated: "x" }) })
      : new Promise(() => {});
    await import("./hub.js?failed-test");
    for (let i = 0; i < 10 && timers.length === 0; i++) await new Promise(r => saved.setTimeout(r, 0));
    const h = els.grid.innerHTML;
    assert.ok(h.includes('class="ovfailed"') && h.includes("壊れた"), "failed を示す");
    assert.ok(h.indexOf("ovfailed") < h.indexOf('data-slug="ok"') || h.indexOf("ovfailed") < h.indexOf("OK"), "カードより上");
  } finally {
    Object.assign(globalThis, saved);
  }
});
