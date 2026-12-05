// hub.js の取り直しの検査（node --test internal/server/static/hub_poll_test.mjs）。
// 実物の hub.js を、DOM と fetch と時計を差し替えた中で読み込み、前の取得が終わるまで次の取得を始めないことを確かめる。
import { test } from "node:test";
import assert from "node:assert/strict";

// 最小の要素（hub.js と render.js の paint が触る分だけ）。
function el() {
  return { textContent: "", innerHTML: "", dataset: {}, style: {}, querySelectorAll: () => [] };
}

test("ハブの取り直しは前の取得が終わってから 4 秒後に次を予約する", async () => {
  const saved = {
    document: globalThis.document, fetch: globalThis.fetch,
    setTimeout: globalThis.setTimeout, clearTimeout: globalThis.clearTimeout,
    setInterval: globalThis.setInterval, location: globalThis.location
  };
  const timers = [];
  let intervals = 0;
  const calls = [];   // 取得ごとの { resolve }
  const els = { grid: el(), sub: el() };
  try {
    globalThis.document = { body: { dataset: { base: "/im" } }, getElementById: id => els[id] || null };
    globalThis.location = { href: "" };
    // カードの取得（/api/v1/projects）だけを数える。横断の要約（/api/v1/overview）の取り直しは hub_overview_test.mjs が見る。
    // 要約の取得は終わらせないので、その予約は timers に入らない
    globalThis.fetch = url => new Promise(resolve => { if (String(url).endsWith("/api/v1/projects")) calls.push({ resolve }); });
    globalThis.setTimeout = (fn, ms) => { timers.push({ fn, ms }); return timers.length; };
    globalThis.clearTimeout = () => {};
    globalThis.setInterval = () => { intervals++; return 0; };

    await import("./hub.js?poll-test");
    assert.equal(calls.length, 1, "読み込んだ直後に 1 回取る");
    assert.equal(intervals, 0, "setInterval は前の取得の完了を待たないので使わない");
    assert.equal(timers.length, 0, "取得が終わる前に次を予約しない");

    // 遅い取得が終わる前に 4 秒以上たっても、次の取得は始まらない（予約が無い）
    await new Promise(r => saved.setTimeout(r, 0));
    assert.equal(calls.length, 1, "前の取得の途中で次の取得を始めない");

    // 取得が終わると描き直し、4 秒後の見直しを 1 件だけ予約する
    calls[0].resolve({ status: 200, ok: true, json: async () => ({ projects: [], generated: "2026-12-05 16:00" }) });
    for (let i = 0; i < 10 && timers.length === 0; i++) await new Promise(r => saved.setTimeout(r, 0));
    assert.equal(timers.length, 1, "取得が終わったら次を 1 件予約する");
    assert.equal(timers[0].ms, 4000);
    assert.equal(els.grid.innerHTML.includes("empty"), true, "応答で描き直した（対照）");

    // 予約が来たら 2 回目を取る
    timers.shift().fn();
    await new Promise(r => saved.setTimeout(r, 0));
    assert.equal(calls.length, 2, "予約の時刻に次を取る");
    assert.equal(timers.length, 0, "2 回目の取得が終わるまで次を予約しない");
  } finally {
    Object.assign(globalThis, saved);
  }
});
