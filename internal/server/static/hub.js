// プロジェクト選択画面。データは /im/api/v1/projects（参加しているプロジェクトだけ。管理者も同じ）から取り、4 秒ごとに見直す。
// カードの上の横断の要約（4 区画）は /im/api/v1/overview から取り、OVERVIEW_INTERVAL ごとに見直す。
// 見直しは前の取得が終わってから次を予約する（makePoller。setInterval は前の完了を待たず、遅い回線で要求が重なる）。
// 値は必ず esc / attr を通して埋める（現行ビューアにあった属性値の引用符の扱いを直した）。
import { esc, attr, paint, loadTexts, fill, countText, hubCard, hubOrder, hubOverview, hubFailed } from "./render.js";
import { makePoller } from "./board_data.js";

const BASE = document.body.dataset.base;
// この画面の文面（サーバが <script type="application/json" id="i18n"> で返す。JS には文面を持たない）。
const TEXT = loadTexts();
const t = (key, kv) => fill(TEXT[key] || "", kv);
function render(d) {
  const g = document.getElementById("grid");
  const projects = d.projects || [];
  document.getElementById("sub").textContent = countText(TEXT, "sub", projects.length, {
    open: projects.reduce((a, p) => a + p.counts.open, 0),
    at: d.generated || ""
  });
  // 読み取れなかったプロジェクトはカードの上に知らせる（全部失敗してカードが 0 件でも、空の案内より先に出す）
  g.innerHTML = hubFailed(d.failed, TEXT) + (projects.length
    ? hubOrder(projects, BASE).map(p => hubCard(p, BASE, TEXT)).join("")
    : document.body.dataset.admin
      ? '<div class="empty">' + esc(t("empty_admin_1"))
        + '<a href="' + attr(BASE + "/admin/projects") + '">' + esc(t("admin_projects")) + "</a>" + esc(t("empty_admin_2"))
        + '<a href="' + attr(BASE + "/admin/projects#new") + '">' + esc(t("new_project")) + "</a>" + esc(t("empty_admin_3")) + "</div>"
      : '<div class="empty">' + esc(t("empty")) + "</div>");
  paint(g);
}
function load() {
  return fetch(BASE + "/api/v1/projects", { cache: "no-store", credentials: "same-origin" })
    .then(r => { if (r.status === 401) { location.href = BASE + "/login"; throw new Error("unauthorized"); } return r.json(); })
    .then(render).catch(() => {});
}
makePoller(load, 4000).poll(true);

// 横断の要約は全プロジェクトのイシュー・判断の依頼・在席を読むので、カードより重い。カードの 5 倍の間隔を空け、
// カードと同じく前の取得が終わってから次を予約する。
export const OVERVIEW_INTERVAL = 20000;
function renderOverview(d) {
  const el = document.getElementById("overview");
  if (!el) return;
  el.innerHTML = hubOverview(d, BASE, TEXT);
}
function loadOverview() {
  return fetch(BASE + "/api/v1/overview", { cache: "no-store", credentials: "same-origin" })
    .then(r => { if (r.status === 401) { location.href = BASE + "/login"; throw new Error("unauthorized"); } if (!r.ok) throw new Error("HTTP " + r.status); return r.json(); })
    .then(renderOverview).catch(() => {});
}
makePoller(loadOverview, OVERVIEW_INTERVAL).poll(true);
