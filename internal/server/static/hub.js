// プロジェクト選択画面。データは /im/api/v1/projects（参加しているプロジェクトだけ。管理者も同じ）から取り、4 秒ごとに見直す。
// 値は必ず esc / attr を通して埋める（現行ビューアにあった属性値の引用符の扱いを直した）。
import { esc, attr, paint, loadTexts, fill, countText, hubCard, hubOrder } from "./render.js";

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
  g.innerHTML = projects.length
    ? hubOrder(projects, BASE).map(p => hubCard(p, BASE, TEXT)).join("")
    : document.body.dataset.admin
      ? '<div class="empty">' + esc(t("empty_admin_1"))
        + '<a href="' + attr(BASE + "/admin/projects") + '">' + esc(t("admin_projects")) + "</a>" + esc(t("empty_admin_2"))
        + '<a href="' + attr(BASE + "/admin/projects#new") + '">' + esc(t("new_project")) + "</a>" + esc(t("empty_admin_3")) + "</div>"
      : '<div class="empty">' + esc(t("empty")) + "</div>";
  paint(g);
}
function load() {
  return fetch(BASE + "/api/v1/projects", { cache: "no-store", credentials: "same-origin" })
    .then(r => { if (r.status === 401) { location.href = BASE + "/login"; throw new Error("unauthorized"); } return r.json(); })
    .then(render).catch(() => {});
}
load();
setInterval(load, 4000);
