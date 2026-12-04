// Web 画面の共通ヘッダが幅によって崩れないかを、実際のブラウザで測る。
//
//   node deploy/dev/appbar-check.mjs            （deploy/dev/appbar-check.sh から呼ぶ。サーバと利用者の準備もそちら）
//
// 環境変数: APPBAR_BASE（既定 http://127.0.0.1:18111/im）、APPBAR_LOGIN / APPBAR_PASSWORD（管理者）、
// APPBAR_SLUG（ボードを見るプロジェクト。イシューが 1 件以上あること）、APPBAR_CLIENT_ID（OAuth クライアント。接続の許可の画面）、
// APPBAR_OUT（スクリーンショットと測定値 measure.json の保存先。空なら保存しない）、
// APPBAR_WIDTHS（例 "360,375,600-1280:40"。既定は 360・375・601・605・600〜1280 を 40px 刻み）、APPBAR_SCHEMES（既定 "light,dark"）、
// APPBAR_LANGS（既定 "ja,en"。ブラウザの言語。先頭の言語で全画面を、2 つ目からはボードだけを測る）、
// APPBAR_BOARD_ONE_ROW（既定 1280。ボードの帯を 1 段に収める幅の下限）。
// Playwright は npm の global（npm i -g @playwright/test）と、端末の Google Chrome を使う。
//
// 各画面・各幅で次を確かめ、外れたら一覧を出して終了コード 1 で終わる:
//   - ヘッダが 1 つで、ブランドが左端（x = ヘッダの左余白）・1 行目の中心 y=26
//   - 利用者メニューが 1 行目の右端（中心 y=26、右端 = 幅 − 右余白）。ボードの検索・タブは 2 行目以降へ折り返してよい
//   - ページ固有の要素（パンくず・検索・タブ・レポート作成）がヘッダからはみ出さない・利用者メニューと重ならない
//   - 1 行の画面（ボード以外）はヘッダの高さが 53px
//   - 横スクロールが出ない
//   - ボードは APPBAR_BOARD_ONE_ROW 以上の幅で、帯の操作（appbar-action と「その他」の appbar-more）が 1 行目（中心 y=26）にあり、
//     プロジェクト名の下の件数と時刻の行（appbar-title の small）が省略されない（scrollWidth が clientWidth を超えない）
//   - 対照: 同じ実行の中で、ボードの帯に操作を足して件数の行を長くすると、上の 2 つを検出する。検出しなければ
//     「前提が崩れています」で落ちる（検査が何も見ずに通っていないことを確かめる）
import { createRequire } from 'node:module';
import { execSync } from 'node:child_process';
import fs from 'node:fs';

const require = createRequire(execSync('npm root -g').toString().trim() + '/');
const { chromium } = require('@playwright/test');

const env = process.env;
const B = env.APPBAR_BASE || 'http://127.0.0.1:18111/im';
const SLUG = env.APPBAR_SLUG || 'req';
const OUT = env.APPBAR_OUT || '';
const widths = (env.APPBAR_WIDTHS || '360,375,601,605,600-1280:40').split(',').flatMap(w => {
  const m = w.match(/^(\d+)-(\d+):(\d+)$/);
  if (!m) return [Number(w)];
  const r = [];
  for (let x = Number(m[1]); x <= Number(m[2]); x += Number(m[3])) r.push(x);
  return r;
});
const schemes = (env.APPBAR_SCHEMES || 'light,dark').split(',');
const langs = (env.APPBAR_LANGS || 'ja,en').split(',');
const locales = { ja: 'ja-JP', en: 'en-US' };
const ONE_ROW = Number(env.APPBAR_BOARD_ONE_ROW || 1280);
const chal = 'E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM';
const pages = [
  ['hub', '/'], ['board', `/p/${SLUG}/`], ['account', '/account'], ['account_totp', '/account/totp'],
  ['admin_users', '/admin/users'], ['admin_projects', '/admin/projects'], ['admin_security', '/admin/security'],
  ['report_requests', `/p/${SLUG}/report-requests`], ['notfound', '/nope'],
  ['oauth_error', '/oauth/authorize?response_type=code&client_id=unknown'],
];
if (env.APPBAR_CLIENT_ID) {
  pages.push(['authorize', `/oauth/authorize?response_type=code&client_id=${env.APPBAR_CLIENT_ID}` +
    `&redirect_uri=${encodeURIComponent('http://127.0.0.1:9999/cb')}&code_challenge=${chal}&code_challenge_method=S256&state=x`]);
}

// measure はヘッダの各部品の位置を返す（ブラウザの中で実行する）
const measure = () => {
  const box = el => { const r = el.getBoundingClientRect(); return { l: r.left, r: r.right, t: r.top, b: r.bottom, cy: r.top + r.height / 2 }; };
  const h = document.querySelector('header.appbar');
  if (!h) return null;
  const brand = h.querySelector('.appbar-brand'), menu = h.querySelector('.usermenu');
  const slot = [...h.querySelectorAll('.appbar-row > :not(.appbar-brand):not(.usermenu) , .appbar-slot > *')]
    .filter(e => e.getBoundingClientRect().width > 0 && !e.classList.contains('appbar-slot'))
    .map(e => ({ cls: (e.className || e.tagName).toString().split(' ')[0], ...box(e) }));
  return {
    headers: document.querySelectorAll('header').length, w: document.documentElement.clientWidth, vw: window.innerWidth,
    hscroll: document.documentElement.scrollWidth > document.documentElement.clientWidth,
    header: box(h), padL: parseFloat(getComputedStyle(h).paddingLeft), padR: parseFloat(getComputedStyle(h).paddingRight),
    brand: brand && box(brand), menu: menu && box(menu), slot,
    lang: document.documentElement.lang,
    actions: [...h.querySelectorAll('.appbar-action, .appbar-more')].filter(e => e.getBoundingClientRect().width > 0)
      .map(e => ({ cls: e.className.split(' ')[0], text: e.textContent.trim().split('\n')[0].trim(), ...box(e) })),
    sub: [...h.querySelectorAll('.appbar-title small')].map(e => ({ text: e.textContent, sw: e.scrollWidth, cw: e.clientWidth })),
  };
};

function problems(name, m) {
  const out = [];
  if (!m) return ['共通ヘッダが無い'];
  const near = (a, b) => Math.abs(a - b) <= 1;
  if (m.headers !== 1) out.push(`header が ${m.headers} 個`);
  if (m.hscroll) out.push('横スクロールが出る');
  if (!m.brand || !near(m.brand.l, m.padL) || !near(m.brand.cy, 26)) out.push(`ブランドの位置 x=${m.brand?.l} cy=${m.brand?.cy}`);
  if (!m.menu) out.push('利用者メニューが無い');
  else if (!near(m.menu.cy, 26) || !near(m.menu.r, m.w - m.padR)) out.push(`利用者メニューが 1 行目の右端に無い（右端 ${Math.round(m.menu.r)} / ${m.w - m.padR}、中心 y=${Math.round(m.menu.cy)}）`);
  if (name !== 'board' && !near(m.header.b - m.header.t, 53)) out.push(`ヘッダの高さ ${Math.round(m.header.b - m.header.t)}px`);
  if (name === 'board' && m.vw >= ONE_ROW) { // 縦のスクロールバーの分 clientWidth は狭いので、窓の幅で決める
    const low = m.actions.filter(a => !near(a.cy, 26));
    if (!m.actions.length) out.push('帯の操作（appbar-action・appbar-more）が無い');
    if (low.length) out.push(`帯の操作が 2 段に折り返す（${low.map(a => `${a.text} y=${Math.round(a.cy)}`).join('・')}）`);
    for (const t of m.sub) {
      if (!t.text.trim()) out.push('件数と時刻の行が空（ボードの JS が描いていない）');
      else if (t.sw > t.cw + 1) out.push(`件数と時刻の行が省略される（scrollWidth ${t.sw} > clientWidth ${t.cw}「${t.text}」）`);
    }
    if (!m.sub.length) out.push('件数と時刻の行（appbar-title の small）が無い');
  }
  for (const s of m.slot) {
    if (s.r > m.w - m.padR + 1 || s.l < m.padL - 1) out.push(`${s.cls} がはみ出す（${Math.round(s.l)}..${Math.round(s.r)}）`);
    if (m.menu && s.t < m.menu.b && s.b > m.menu.t && s.r > m.menu.l + 1 && s.l < m.menu.r) out.push(`${s.cls} が利用者メニューと重なる`);
  }
  return out;
}

// open は画面を開く。ボードは件数と時刻の行を JS が描くまで待つ（描く前に測ると、省略の検査が空の行を見て通る）
async function open(p, name, path) {
  await p.goto(B + path);
  await p.waitForTimeout(500); // ボードは JS で絞り込みの段を描く
  if (name === 'board') await p.waitForFunction(() => document.querySelector('.appbar-title small')?.textContent.trim(), null, { timeout: 10000 });
}

// control は対照。ボードの帯に操作を 6 個足し、件数の行を長くして、折り返しと省略の両方を検出することを確かめる
async function control(p, lang, scheme) {
  await p.setViewportSize({ width: Math.max(ONE_ROW, 1280), height: 700 });
  await p.evaluate(() => {
    const a = document.querySelector('header.appbar .appbar-action:not(button)');
    for (let i = 0; i < 6; i++) a.after(a.cloneNode(true));
    const small = document.querySelector('.appbar-title small');
    small.textContent = small.textContent.repeat(8);
  });
  await p.waitForTimeout(50);
  const bad = problems('board', await p.evaluate(measure));
  const want = ['帯の操作が 2 段に折り返す', '件数と時刻の行が省略される'];
  const missing = want.filter(w => !bad.some(b => b.startsWith(w)));
  controls.push({ lang, scheme, problems: bad, missing });
  if (missing.length) failures.push(`前提が崩れています（対照 board ${lang} ${scheme}）: 操作を足して件数の行を長くしても「${missing.join('」「')}」を検出しない`);
}

const browser = await chromium.launch({ channel: 'chrome' });
const results = [], failures = [], controls = [];
if (OUT) fs.mkdirSync(OUT, { recursive: true });
for (const [li, lang] of langs.entries()) {
  const targets = li === 0 ? pages : pages.filter(([name]) => name === 'board');
  for (const scheme of schemes) {
    const ctx = await browser.newContext({ viewport: { width: 1280, height: 700 }, colorScheme: scheme, locale: locales[lang] || lang });
    const p = await ctx.newPage();
    await p.goto(B + '/login');
    await p.fill('input[name=login]', env.APPBAR_LOGIN || 'root');
    await p.fill('input[name=password]', env.APPBAR_PASSWORD || 'root-password-12');
    await Promise.all([p.waitForNavigation(), p.click('button[type=submit]')]);
    for (const [name, path] of targets) {
      await open(p, name, path);
      for (const width of widths) {
        await p.setViewportSize({ width, height: 700 });
        await p.waitForTimeout(50);
        const m = await p.evaluate(measure);
        const bad = problems(name, m);
        // 言語が固定されていないと、英語の文面の幅を測らないまま通る
        if (m && m.lang !== lang) bad.push(`画面の言語が ${m.lang}（${lang} を求めた）`);
        results.push({ name, lang, scheme, width, ok: bad.length === 0, problems: bad, ...m });
        if (bad.length) failures.push(`${name} ${lang} ${scheme} ${width}px: ${bad.join(' / ')}`);
        if (OUT) await p.screenshot({ path: `${OUT}/${name}-${lang}-${scheme}-${width}.png`, clip: { x: 0, y: 0, width, height: Math.min(260, Math.ceil(m?.header.b ?? 60) + 20) } });
      }
      if (name === 'board') await control(p, lang, scheme);
    }
    await ctx.close();
  }
}
await browser.close();
if (OUT) fs.writeFileSync(`${OUT}/measure.json`, JSON.stringify({ results, controls }, null, 1));
console.log(`${results.length} 件（${langs[0]} は ${pages.length} 画面・ほかの言語はボード × ${widths.length} 幅 × ${schemes.length} 配色）を測定`);
console.log(`対照 ${controls.length} 件: ${controls.map(c => `${c.lang} ${c.scheme} ${c.missing.length ? '検出せず' : '検出した'}`).join('・')}`);
if (failures.length) {
  console.log(`崩れ ${failures.length} 件:\n` + failures.join('\n'));
  process.exit(1);
}
console.log('崩れなし');
