// 表示用の変換（エスケープ・簡易 Markdown）。board.js から使い、Node でそのまま検査できるように分けてある。
// 以前のビューア（1.0.0 より前）から移すときに直した点:
//   - esc が " と ' を落としていなかった（属性値に入れると閉じられる）
//   - Markdown のリンク先を検査していなかった（javascript: が書けた）
//   - ID・ステータス・型を属性値に生のまま入れていた
export function esc(s) {
  return String(s === null || s === undefined ? "" : s)
    .replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;").replace(/'/g, "&#39;");
}
export const attr = esc;

// paint は data-color / data-w を style に当てる。CSP の style-src 'self' では innerHTML で入れた
// style 属性が捨てられる（本番で色・幅が出なかった）ため、描画後に CSSOM で設定する。
export function paint(root) {
  for (const el of root.querySelectorAll("[data-color]")) el.style.background = el.dataset.color;
  for (const el of root.querySelectorAll("[data-w]")) el.style.width = el.dataset.w + "%";
}

// safeURL は表示してよいリンク先だけを返す（それ以外は無効なリンクにする）。
export function safeURL(raw) {
  const s = String(raw || "").trim();
  if (/^\/\//.test(s)) return "#";                          // //example.com（スキーム相対）は外部扱いで通さない
  if (/^(https?:|mailto:)/i.test(s)) return s;
  if (/^#/.test(s)) return s;                               // 同じページ内
  if (/^\//.test(s)) return s;                              // 絶対パス
  if (/^[^:?#]*(?:[?#]|$)/.test(s)) return s;               // 相対パス（スキームを含まない）
  return "#";
}

const CODE_MARK = "\uE000";   // 私用領域の 1 文字（本文に現れない目印）

/* ---------------- 画面の文面 ---------------- */
// 文面は JS に持たない。サーバが、その画面で使うぶんだけを
// <script type="application/json" id="i18n"> に入れて返し、ここで読む（対訳表を API では配らない）。
// Node の検査からは、同じ形のオブジェクトを引数（t）で渡す。
export function loadTexts(doc) {
  try {
    const el = (doc || document).getElementById("i18n");
    return el ? JSON.parse(el.textContent) : {};
  } catch (err) {
    return {};   // 文面が読めなくても画面は動く（空文字で出る）
  }
}

// fill は文面の {名前} を値に置き換える（Go の i18n.T と同じ書き方）。
export function fill(s, kv) {
  let out = String(s === null || s === undefined ? "" : s);
  for (const k in kv || {}) out = out.split("{" + k + "}").join(String(kv[k]));
  return out;
}

// tx は文面の取り出し（無ければ空文字）。t は loadTexts が返す形のオブジェクト。
function tx(t, key, kv) { return fill((t && t[key]) || "", kv); }

// countText は件数 n で単数と複数を分ける文面を返す。n が 1 で key + "_one" の文面があればそれを、無ければ key を使う。
// 英語は "1 project" と "2 projects" を分け、日本語は両方に同じ文面を置くので結果は変わらない。
export function countText(t, key, n, kv) {
  const one = Number(n) === 1 && t && t[key + "_one"];
  return tx(t, one ? key + "_one" : key, Object.assign({ n }, kv));
}

export function makeRenderer(prefix) {
  const PREFIX = String(prefix || "REQ");
  const PREFIX_ESC = PREFIX.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const ID_RE = new RegExp("\\b(" + PREFIX_ESC + "-\\d{3,4})\\b", "g");
  const ID_HEAD_RE = new RegExp("^" + PREFIX_ESC + "-", "i");

  // decorateIds は**エスケープ済みの断片**に対して働く（ID は接頭辞 + 数字なので追加の加工は要らない）
  function decorateIds(s) {
    return s.split(/(<[^>]+>)/).map(part => {
      if (part.charAt(0) === "<") return part;
      part = part.replace(ID_RE, '<a class="ilink" href="#$1" data-issue="$1">$1</a>');
      part = part.replace(/\b((?:FR|NFR|UC|ISS|DEC)-(?:[A-Z]{2,4}-)?\d{2,3})\b/g, '<span class="docid">$1</span>');
      return part;
    }).join("");
  }

  function inline(src) {
    const codes = [];
    let s = esc(src);
    s = s.replace(/`([^`]+)`/g, (m, c) => { codes.push(c); return CODE_MARK + (codes.length - 1) + CODE_MARK; });
    s = s.replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>");
    s = s.replace(/(^|[^*])\*([^*\s][^*]*)\*/g, "$1<em>$2</em>");
    // リンク先は safeURL を通す（esc 済みなので実体参照を戻してから検査する）
    s = s.replace(/\[([^\]]+)\]\(([^)\s]+)\)/g, (m, text, url) => {
      const raw = String(url).replace(/&quot;/g, '"').replace(/&#39;/g, "'")
        .replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&amp;/g, "&");
      return '<a href="' + attr(safeURL(raw)) + '" target="_blank" rel="noreferrer noopener">' + text + "</a>";
    });
    s = decorateIds(s);
    // codes は esc 済みなので、ここでは戻すだけ
    s = s.replace(new RegExp(CODE_MARK + "(\\d+)" + CODE_MARK, "g"), (m, i) => "<code>" + codes[+i] + "</code>");
    return s;
  }

  function md(src) {
    const lines = String(src || "").replace(/\r\n/g, "\n").split("\n");
    const out = [];
    let i = 0, para = [];
    const flush = () => { if (para.length) { out.push("<p>" + inline(para.join(" ")) + "</p>"); para = []; } };
    const isItem = l => /^\s*([-*+]|\d+\.)\s+/.test(l);
    while (i < lines.length) {
      const ln = lines[i];
      if (/^```/.test(ln)) {
        flush(); i++;
        const buf = [];
        while (i < lines.length && !/^```/.test(lines[i])) buf.push(lines[i++]);
        i++;
        out.push("<pre><code>" + esc(buf.join("\n")) + "</code></pre>");
        continue;
      }
      if (!ln.trim()) { flush(); i++; continue; }
      const h = ln.match(/^(#{1,6})\s+(.*)$/);
      if (h) { flush(); const lv = h[1].length; out.push("<h" + lv + ">" + inline(h[2]) + "</h" + lv + ">"); i++; continue; }
      if (/^\s*(-{3,}|\*{3,})\s*$/.test(ln)) { flush(); out.push("<hr>"); i++; continue; }
      if (/^>\s?/.test(ln)) {
        flush();
        const buf = [];
        while (i < lines.length && /^>\s?/.test(lines[i])) buf.push(lines[i++].replace(/^>\s?/, ""));
        out.push("<blockquote>" + md(buf.join("\n")) + "</blockquote>");
        continue;
      }
      if (/^\s*\|.*\|\s*$/.test(ln)) {
        flush();
        const buf = [];
        while (i < lines.length && /^\s*\|.*\|\s*$/.test(lines[i])) buf.push(lines[i++]);
        const rows = buf.map(r => r.trim().replace(/^\||\|$/g, "").split("|").map(c => c.trim()));
        let head = null, body = rows;
        if (rows.length > 1 && rows[1].every(c => /^:?-{2,}:?$/.test(c))) { head = rows[0]; body = rows.slice(2); }
        let t = "<table>";
        if (head) t += "<thead><tr>" + head.map(c => "<th>" + inline(c) + "</th>").join("") + "</tr></thead>";
        t += "<tbody>" + body.map(r => "<tr>" + r.map(c => "<td>" + inline(c) + "</td>").join("") + "</tr>").join("") + "</tbody></table>";
        out.push(t);
        continue;
      }
      if (isItem(ln)) {
        flush();
        const ordered = /^\s*\d+\.\s+/.test(ln);
        const items = [];
        while (i < lines.length && isItem(lines[i])) {
          let txt = lines[i].replace(/^\s*([-*+]|\d+\.)\s+/, "");
          i++;
          while (i < lines.length && lines[i].trim() && !isItem(lines[i])
            && !/^#{1,6}\s/.test(lines[i]) && !/^\s*\|/.test(lines[i]) && !/^```/.test(lines[i])) {
            txt += " " + lines[i].trim(); i++;
          }
          const box = txt.match(/^\[([ xX])\]\s*(.*)$/);
          if (box) {
            items.push('<li class="task">' + (box[1].toLowerCase() === "x" ? "☑" : "☐") + " " + inline(box[2]) + "</li>");
          } else {
            items.push("<li>" + inline(txt) + "</li>");
          }
        }
        out.push((ordered ? "<ol>" : "<ul>") + items.join("") + (ordered ? "</ol>" : "</ul>"));
        continue;
      }
      para.push(ln.trim()); i++;
    }
    flush();
    return out.join("\n");
  }

  return { md, inline, isIssueID: x => ID_HEAD_RE.test(x) };
}

/* ---------------- 担当者 ---------------- */
// 一覧・カードの担当の表記。未設定は空、権限を外された担当には t.assignee_inactive を付ける。
export function assigneeLabel(it, t) {
  if (!it || !it.assignee) return "";
  return it.assignee + (it.assignee_inactive ? tx(t, "assignee_inactive") : "");
}

// 担当の絞り込み。want は ""（すべて）・"me"・"-"（未設定）・login。
export function matchAssignee(it, want, me) {
  if (!want) return true;
  const a = (it && it.assignee) || "";
  if (want === "me") return a !== "" && a === me;
  if (want === "-") return a === "";
  return a === want;
}

// 詳細ドロワーの担当変更フォーム（JS を使わない通常の POST・CSRF。DESIGN.md §7 の閲覧のみの例外）。
// 変更できない（viewer・クローズ済み）ときは空文字。値は必ず esc / attr を通す。
export function assignForm(opt) {
  const { base, slug, csrf, it, members, me, canEdit, closed, t } = opt;
  if (!canEdit || closed || !it) return "";
  const cur = it.assignee || "";
  const seen = new Set();
  const opts = ['<option value="-"' + (cur === "" ? " selected" : "") + ">" + esc(tx(t, "unassigned")) + "</option>"];
  const add = (login, label) => {
    if (!login || seen.has(login)) return;
    seen.add(login);
    opts.push('<option value="' + attr(login) + '"' + (cur === login ? " selected" : "") + ">" + esc(label) + "</option>");
  };
  if (me) add(me, tx(t, "assign_self", { login: me }));
  (members || []).forEach(m => add(m.login, m.name ? tx(t, "assign_member", { name: m.name, login: m.login }) : m.login));
  if (cur) add(cur, assigneeLabel(it, t));   // 権限を外された担当も選択肢に残す（今の値を表示するため）
  const other = cur !== "" && cur !== me && !it.assignee_inactive;
  return '<form class="assign" method="post" action="' + attr(base + "/p/" + encodeURIComponent(slug) + "/issues/" + encodeURIComponent(it.id) + "/assign") + '">'
    + '<input type="hidden" name="csrf" value="' + attr(csrf || "") + '">'
    + '<select name="assignee" aria-label="' + attr(tx(t, "row_assignee")) + '">' + opts.join("") + "</select>"
    + (other
      ? ' <input name="override_reason" maxlength="500" placeholder="' + attr(tx(t, "assign_reason_placeholder"))
        + '" aria-label="' + attr(tx(t, "assign_reason")) + '">'
      : "")
    + ' <button type="submit">' + esc(tx(t, "assign_submit")) + "</button></form>";
}

/* ---------------- 外からの反応（DESIGN.md §9-3-6） ---------------- */
// 未応答のフィードバック（先頭「フィードバック:」のコメントで、その後に先頭語の無いコメントも状態変更も無いもの）の件数は
// サーバが board の各項目に feedback_pending として付ける（判定は SQL。画面では数え直さない）。
export function feedbackPending(it) {
  const n = Number(it && it.feedback_pending);
  return n > 0 ? Math.floor(n) : 0;
}

// カードの印（t.feedback_count）。未応答が無ければ空文字。
export function feedbackTag(it, t) {
  const n = feedbackPending(it);
  return n ? '<span class="tag feedback" title="' + attr(tx(t, "feedback_title")) + '">'
    + esc(tx(t, "feedback_count", { n })) + "</span>" : "";
}

// 絞り込み「未応答の反応」。on のときは未応答のあるものだけ（クローズ済みも含む。list --has-feedback と同じ集合）。
export function matchFeedback(it, on) {
  return !on || feedbackPending(it) > 0;
}

/* ---------------- 本文のコメント節の見出し ---------------- */
// COMMENT_SECTION はサーバの本文でコメント節を始める見出しの行（mdformat.CommentSection と同じ綴り）。
// 本文とコメントを分ける構造の目印なので、保存した本文では言語に関わらずこの綴りのまま訳さない。
export const COMMENT_SECTION = "## コメント";

// localizeCommentHeading は、描画する前の本文のコメント節の見出しを画面の言語の見出し（t.comments_heading）に置き換える。
// 置き換えるのは mdformat.Parse が節の区切りとみなす行だけ（最初の 1 行で、コードブロックの外にあるもの）。
// コメントの中やコードブロックの中の同じ行は、書かれたとおりに残す。文面が無ければ本文をそのまま返す。
export function localizeCommentHeading(body, t) {
  const label = tx(t, "comments_heading");
  if (!label) return body;
  const lines = String(body || "").split("\n");
  let fenced = false, marker = "";
  for (let i = 0; i < lines.length; i++) {
    const s = lines[i].replace(/^\s+/, "");
    if (s.startsWith("```") || s.startsWith("~~~")) {
      if (!fenced) { fenced = true; marker = s.slice(0, 3); }
      else if (s.replace(/\s+$/, "").startsWith(marker)) fenced = false;
      continue;
    }
    if (!fenced && lines[i] === COMMENT_SECTION) {
      lines[i] = "## " + label;
      return lines.join("\n");
    }
  }
  return body;
}

/* ---------------- 画面からの起票・状態の変更・コメント ---------------- */
// フォームは既存の REST API（POST …/issues・…/status・…/comments）を Cookie のセッション + X-CSRF-Token で呼ぶ。
// 出すかどうかはサーバが board に付ける can_edit（editor 以上）で決める。viewer には出さない（API も 403 を返す）。

// buildIssueBody は起票フォームの「本文」と「受け入れ条件」から、API の body（「## 内容」節に入る文）を作る。
// サーバは CLI の new と同じ雛形（## 背景 / ## 内容 / ## 受け入れ条件 / ## コメント）に body を差し込み、
// body が受け入れ条件の見出しを持てば雛形の受け入れ条件節を外す（domain.NewDocument）。
// 受け入れ条件は 1 行 1 項目で、行頭に「- [ ] 」を補う（既にチェックボックスならそのまま、箇条書きならチェックボックスにする）。
// 見出しと「未記入」の文面は、サーバの雛形（domain.template.*）と同じ語を t（作成者＝見ている人の言語）から取る。
// 本文として DB に残るので、雛形の見出しと言語を揃える（英語の雛形の中に日本語の見出しが混ざらないように）。
// t に無いとき（文面が読めなかったとき）は英語の見出しにする。サーバは日英どちらの見出しも受ける（domain.AcceptanceHeading）。
export function buildIssueBody(content, criteria, t) {
  const text = String(content || "").replace(/\r\n/g, "\n").trim();
  const items = String(criteria || "").replace(/\r\n/g, "\n").split("\n").map(l => l.trim()).filter(Boolean)
    .map(l => /^[-*+]\s+\[[ xX]\]\s/.test(l) ? l : "- [ ] " + l.replace(/^[-*+]\s+/, ""));
  if (!items.length) return text;
  const empty = tx(t, "body_empty") || "(not written yet)";
  const heading = tx(t, "body_acceptance") || "## Acceptance criteria";
  return (text || empty) + "\n\n" + heading + "\n\n" + items.join("\n");
}

// apiErrorMessage は API の失敗応答（{"error":{"message":…}}）から画面に出す文を作る。
// usage / verify の require_on_close・担当者などのルールで拒否されたときの文言は、サーバのものをそのまま出す（握りつぶさない）。
export function apiErrorMessage(status, data, t) {
  const e = data && data.error;
  const msg = e && typeof e.message === "string" ? e.message : "";
  if (msg) return msg;
  if (status === 403) return tx(t, "err_forbidden");
  return tx(t, "err_failed", { status });
}

// overrideField は「上書きの理由」の欄。サーバが上書きを許すルール違反（overridable）で拒否したときだけ表示する。
function overrideField(t) {
  return '<label class="override" hidden>' + esc(tx(t, "override"))
    + '<input name="override_reason" maxlength="500" autocomplete="off"></label>';
}

const formError = '<p class="form-error" role="alert" hidden></p>';

// newIssueForm は起票フォーム（詳細ドロワーに出す）。canEdit でなければ空文字。既定は CLI の new と同じ task / P2。
export function newIssueForm(opt) {
  const { canEdit, types, priorities, typeLabel, t } = opt || {};
  if (!canEdit) return "";
  const label = typeLabel || (t => t);
  const sel = (name, list, def, fmt) => '<select name="' + attr(name) + '">'
    + (list || []).map(v => '<option value="' + attr(v) + '"' + (v === def ? " selected" : "") + ">" + esc(fmt(v)) + "</option>").join("")
    + "</select>";
  return '<form class="issue-form" id="newIssueForm" data-action="create">'
    + "<label>" + esc(tx(t, "form_title")) + '<input name="title" required maxlength="200" autocomplete="off"></label>'
    + '<div class="row"><label>' + esc(tx(t, "form_type")) + sel("type", types, "task", label) + "</label>"
    + "<label>" + esc(tx(t, "form_priority")) + sel("priority", priorities, "P2", v => v) + "</label></div>"
    + "<label>" + esc(tx(t, "form_content")) + '<textarea name="content" rows="6"></textarea></label>'
    + "<label>" + esc(tx(t, "form_criteria")) + '<textarea name="criteria" rows="4"></textarea></label>'
    + overrideField(t) + formError
    + '<div class="actions"><button type="submit">' + esc(tx(t, "form_submit")) + "</button></div></form>";
}

// statusForm は詳細ドロワーの状態の変更フォーム。canEdit でなければ空文字。
// notice は直前の変更の応答が載せた注意（受け入れ条件が雛形のままの着手など。止めずに知らせるもの）。空なら出さない。
export function statusForm(opt) {
  const { canEdit, it, statuses, t, notice } = opt || {};
  if (!canEdit || !it) return "";
  const note = notice ? '<p class="form-notice" role="status">' + esc(notice) + "</p>" : "";
  return '<form class="issue-form inline" data-action="status" data-id="' + attr(it.id) + '">'
    + '<select name="status" aria-label="' + attr(tx(t, "status_label")) + '">'
    + (statuses || []).map(s => '<option value="' + attr(s) + '"' + (s === it.status ? " selected" : "") + ">" + esc(s) + "</option>").join("")
    + "</select>"
    + ' <input name="comment" maxlength="2000" placeholder="' + attr(tx(t, "status_comment_placeholder"))
    + '" aria-label="' + attr(tx(t, "status_comment")) + '" autocomplete="off">'
    + ' <button type="submit">' + esc(tx(t, "status_submit")) + "</button>"
    + overrideField(t) + formError + note + "</form>";
}

// commentForm は詳細ドロワーのコメントの追記フォーム。canEdit でなければ空文字（viewer には添付の操作も出さない）。
// 添付はファイルの選択・ドラッグ&ドロップ・クリップボードの画像の貼り付けで「送る前の一覧」（pending）に積み、
// 送信のときに 1 つずつ添付の REST へ送ってから、返った ID をコメントに付ける。本文が空なら添付だけを送る。
// notice は直前の追記の応答が載せた注記（秘密らしい文字列を拒まずに保存した。止めずに知らせるもの）。空なら出さない。
export function commentForm(opt) {
  const { canEdit, it, t, pending, notice } = opt || {};
  if (!canEdit || !it) return "";
  const note = notice ? '<p class="form-notice" role="status">' + esc(notice) + "</p>" : "";
  return '<form class="issue-form" data-action="comment" data-id="' + attr(it.id) + '">'
    + "<label>" + esc(tx(t, "comment_label")) + '<textarea name="text" rows="3"></textarea></label>'
    + '<div class="att-drop" data-attach-drop>'
    + '<label class="att-pick">' + esc(tx(t, "att_pick")) + '<input type="file" multiple data-attach-input></label>'
    + '<span class="att-hint">' + esc(tx(t, "att_hint")) + "</span></div>"
    + '<ul class="att-pending" data-attach-pending>' + pendingList(pending, t) + "</ul>"
    + '<p class="att-status" role="status" hidden></p>'
    + formError + note
    + '<div class="actions"><button type="submit">' + esc(tx(t, "comment_submit")) + "</button></div></form>";
}

/* ---------------- 添付 ---------------- */

// formatSize はバイト数を短く描く（単位の記号は言語に依らない）。
export function formatSize(n) {
  let v = Number(n) || 0, i = 0;
  const units = ["B", "KiB", "MiB", "GiB"];
  while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
  return (i === 0 || Number.isInteger(v) ? String(Math.round(v)) : v.toFixed(1)) + " " + units[i];
}

// pendingList は送る前の添付の一覧（li の並び）。items は {name, size, sent}。sent は送り終えてコメント待ちのもの（外せない）。
export function pendingList(items, t) {
  return (items || []).map((f, i) => '<li class="att-item' + (f.sent ? " sent" : "") + '"><span class="att-name">' + esc(f.name) + "</span>"
    + ' <span class="att-meta">' + esc(formatSize(f.size)) + (f.sent ? " · " + esc(tx(t, "att_sent")) : "") + "</span>"
    + (f.sent ? "" : ' <button type="button" class="att-remove" data-attach-remove="' + i + '" aria-label="'
      + attr(tx(t, "att_remove", { name: f.name })) + '">×</button>')
    + "</li>").join("");
}

// showInline は添付を画像として埋め込むかを返す。決めるのはサーバ（一覧の inline。本体の GET が inline で返すときだけ true）で、
// ここでは形式を判定し直さない。SVG だけは、サーバの値に関わらずどの経路でも img にしない（スクリプトを持てる形式のため）。
export function showInline(a) {
  return !!a && a.inline === true && !a.purged && !/^image\/svg/i.test(String(a.media_type || "").trim());
}

// attachmentList はドロワーの添付の一覧。消去済みは名前と「消去済み」だけ、画像はその場で表示し、ほかはダウンロードのリンクにする。
// list は GET …/attachments の attachments（古い順）。値は必ず esc / attr を通す。
export function attachmentList(list, t) {
  if (!list || !list.length) return '<p class="att-none">' + esc(tx(t, "att_none")) + "</p>";
  return '<ul class="att-list">' + list.map(a => {
    const name = String(a.filename || "");
    if (a.purged) {
      return '<li class="att-item purged" data-attachment="' + attr(a.id) + '"><span class="att-name">' + esc(name) + "</span>"
        + ' <span class="tag">' + esc(tx(t, "att_purged")) + "</span></li>";
    }
    const url = safeURL(a.url);
    const meta = ' <span class="att-meta">' + esc(formatSize(a.size)) + "</span>";
    if (showInline(a)) {
      return '<li class="att-item image" data-attachment="' + attr(a.id) + '">'
        + '<a href="' + attr(url) + '" target="_blank" rel="noopener noreferrer"><img class="att-img" src="' + attr(url) + '" alt="' + attr(name) + '" loading="lazy"></a>'
        + '<span class="att-name">' + esc(name) + "</span>" + meta + "</li>";
    }
    return '<li class="att-item" data-attachment="' + attr(a.id) + '"><a href="' + attr(url) + '" download="' + attr(name) + '">' + esc(name) + "</a>"
      + meta + ' <span class="att-meta">' + esc(a.media_type || "") + "</span></li>";
  }).join("") + "</ul>";
}

// uploadRequest は添付 1 つを送る要求（fetch の引数）を作る。本文はファイルそのもの、名前は X-Looptrack-Filename に
// パーセントで符号化して入れる（CLI の issue attach と同じ経路）。画面のセッション（Cookie）と X-CSRF-Token で送る。
export function uploadRequest(base, id, slug, file, csrf) {
  return {
    url: base + "/api/v1/issues/" + encodeURIComponent(id) + "/attachments?project=" + encodeURIComponent(slug),
    init: {
      method: "POST", credentials: "same-origin", cache: "no-store", body: file,
      headers: {
        "Content-Type": (file && file.type) || "application/octet-stream",
        "X-Looptrack-Filename": encodeURIComponent((file && file.name) || "file"),
        "X-CSRF-Token": csrf || ""
      }
    }
  };
}

// sendComment はコメントのフォームの送信の本体（board.js が画面の表示を受け持ち、Node の検査はここを直接呼ぶ）。
// 送る前の添付（pending.files）を 1 つずつ添付の REST へ送り、返った ID を pending.uploaded に積んでからコメントに付ける。
// 本文（前後の空白を除く）も添付も無ければ何も送らない。サーバは空のコメントを拒まず、追記したコメントは消せないからだ。
// 本文が空で添付だけがあるときは、コメントを書かずに添付だけを送る。途中で失敗したら、送り終えた添付は uploaded に残す
// （もう一度送るとコメントに付く）。戻り値は {ok} か {ok: false, error} か {ok: false, login: true}（セッション切れ）。
// 通信そのものの失敗は投げる。
export async function sendComment(opt) {
  const { fetch: f, base, slug, id, csrf, pending, t, onProgress, onUploaded } = opt;
  const text = String(opt.text || "").trim();
  if (!text && !pending.files.length && !pending.uploaded.length) return { ok: false, error: tx(t, "att_empty") };
  while (pending.files.length) {
    const file = pending.files[0];
    if (onProgress) onProgress(tx(t, "att_sending", { name: file.name, n: pending.uploaded.length + 1, total: pending.uploaded.length + pending.files.length }));
    const req = uploadRequest(base, id, slug, file, csrf);
    const r = await f(req.url, req.init);
    const data = await r.json().catch(() => null);
    if (r.status === 401) return { ok: false, login: true };
    if (!r.ok || !data || !data.attachment) {
      return { ok: false, error: tx(t, "att_upload_failed", { name: file.name, reason: apiErrorMessage(r.status, data, t) }) };
    }
    pending.files.shift();
    pending.uploaded.push({ id: data.attachment.id, name: file.name, size: file.size });
    if (onUploaded) onUploaded();
  }
  if (!text) return { ok: true };
  const req = formRequest("comment", id, slug, { text, attachments: pending.uploaded.map(u => u.id) }, t);
  const r = await f(base + req.path, {
    method: "POST", credentials: "same-origin", cache: "no-store",
    headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf || "" },
    body: JSON.stringify(req.body)
  });
  const data = await r.json().catch(() => null);
  if (r.status === 401) return { ok: false, login: true };
  if (!r.ok) return { ok: false, error: apiErrorMessage(r.status, data, t) };
  // secret_notice は、秘密らしい文字列を拒まずに保存したプロジェクト（comment.reject_secret が切）の注記。フォームの下に出す
  return { ok: true, notice: data && typeof data.secret_notice === "string" ? data.secret_notice : "" };
}

// pastedName は貼り付けた画像の名前を決める。ブラウザが付ける名前が無い・汎用の「image.png」のときだけ、日時の名前に替える
// （貼り付けのたびに同じ名前が並ばないように）。
export function pastedName(name, type, now) {
  const n = String(name || "").trim();
  if (n && !/^image\.[a-z0-9]+$/i.test(n)) return n;
  const ext = ({ "image/png": "png", "image/jpeg": "jpg", "image/gif": "gif", "image/webp": "webp" })[String(type || "").toLowerCase()] || "png";
  const d = now instanceof Date ? now : new Date();
  const p = v => String(v).padStart(2, "0");
  return "paste-" + d.getFullYear() + p(d.getMonth() + 1) + p(d.getDate()) + "-" + p(d.getHours()) + p(d.getMinutes()) + p(d.getSeconds()) + "." + ext;
}

// formRequest はフォームの値（name → 値）から API の要求（base からのパスと JSON）を作る。t は画面の文面（起票の本文の見出しに使う）。
export function formRequest(action, id, slug, v, t) {
  const s = k => String((v && v[k]) || "").trim();
  const withOverride = body => { if (s("override_reason")) body.override_reason = s("override_reason"); return body; };
  if (action === "create") {
    return { path: "/api/v1/projects/" + encodeURIComponent(slug) + "/issues",
      body: withOverride({ title: s("title"), type: s("type"), priority: s("priority"), body: buildIssueBody(s("content"), s("criteria"), t) }) };
  }
  if (action === "status") {
    const body = { status: s("status") };
    if (s("comment")) body.comment = s("comment");
    return { path: "/api/v1/issues/" + encodeURIComponent(id) + "/status", body: withOverride(body) };
  }
  if (action === "comment") {
    const body = { text: s("text") };
    const ids = (v && v.attachments) || [];
    if (ids.length) body.attachments = ids.slice();
    return { path: "/api/v1/issues/" + encodeURIComponent(id) + "/comments", body };
  }
  return null;
}

/* ---------------- 判断の依頼（イシュー詳細） ---------------- */
// loadData は画面に埋め込んだ JSON（<script type="application/json" id="…">）を読む。読めなければ fallback を返す。
export function loadData(id, fallback, doc) {
  try {
    const el = (doc || document).getElementById(id);
    const v = el ? JSON.parse(el.textContent) : null;
    return v === null || v === undefined ? fallback : v;
  } catch (err) {
    return fallback;
  }
}

// issueDecisions はイシュー詳細の上に出す回答待ちの判断の依頼の欄。list はボードの画面に埋め込んだ依頼
// （{id, issue, kind, question}）。issueID の依頼が無ければ空文字を返し、欄を出さない。ID は大小を区別しない。
export function issueDecisions(list, issueID, base, slug, t) {
  const want = String(issueID || "").toUpperCase();
  const mine = (list || []).filter(d => String(d.issue || "").toUpperCase() === want && want !== "");
  if (!mine.length) return "";
  const href = base + "/p/" + encodeURIComponent(slug) + "/decisions";
  return '<section class="ddecision" role="status" data-issue-decisions="' + attr(issueID) + '">'
    + "<h3>" + esc(tx(t, "decision_h3")) + "</h3>"
    + '<p class="ddecision-intro">' + esc(tx(t, "decision_intro")) + "</p>"
    + "<ul>" + mine.map(d => '<li data-decision="' + attr(d.id) + '">'
      + esc(tx(t, d.kind === "approval" ? "kind_approval" : "kind_decision")) + " #" + esc(d.id) + ": " + esc(d.question) + "</li>").join("")
    + "</ul>"
    + '<p><a class="ddecision-link" href="' + attr(href) + '">' + esc(tx(t, "decision_link")) + "</a></p>"
    + "</section>";
}

/* ---------------- ハブのカード ---------------- */
export const STATUS_COLOR = {
  "Backlog": "#8b8f97", "Todo": "#5c9bd6", "In Progress": "#e0a52b",
  "In Review": "#a26cd6", "Done": "#1f9254", "Canceled": "#8b8f97"
};
const HUB_ORDER = ["Backlog", "Todo", "In Progress", "In Review", "Done", "Canceled"];

function hubNum(n) { return String(Number(n) || 0); }
function hubStat(cls, n, label) {
  return '<div class="' + attr(cls) + '"><b>' + hubNum(n) + "</b>" + esc(label) + "</div>";
}

// hubCard はハブのプロジェクト 1 件のカード。p は GET /api/v1/projects の projects の 1 件。
// カード全体はボードへのリンク（名前のリンクを全面に広げる）で、その上にダッシュボードへのリンクを重ねる
// （a の入れ子は HTML で許されないため）。
// hubNeeds は人の対応が要るもの（サーバの attention。数え方はダッシュボードのタイルと同じ）の件数。
// 1 件以上の種類だけを、リンク先と一緒に返す。attention が無い（読めなかった）ときは空。
export function hubNeeds(p, base) {
  const a = p.attention || {};
  const root = base + "/p/" + encodeURIComponent(p.slug) + "/";
  return [
    { key: "decisions", n: a.decisions || 0, href: root + "decisions" },
    { key: "in_review", n: a.in_review || 0, href: root },
    { key: "feedback", n: a.feedback || 0, href: root + "dashboard#feedback" }
  ].filter(x => x.n > 0);
}

// hubOrder は対応の要るプロジェクトを先に並べる（それぞれの中ではサーバの並びのまま）。元の配列は変えない。
export function hubOrder(projects, base) {
  const needs = [], rest = [];
  for (const p of projects || []) (hubNeeds(p, base || "").length ? needs : rest).push(p);
  return needs.concat(rest);
}

export function hubCard(p, base, t) {
  const c = p.counts || {};
  const needs = hubNeeds(p, base);
  const total = c.total || 1;
  const bar = HUB_ORDER.map(s => {
    const n = (c.by_status || {})[s] || 0;
    if (!n) return "";
    return '<i data-w="' + (n * 100 / total) + '" data-color="' + attr(STATUS_COLOR[s] || "#8b8f97")
      + '" title="' + attr(s + ": " + n) + '"></i>';
  }).join("");
  const root = base + "/p/" + encodeURIComponent(p.slug) + "/";
  const needsHTML = needs.length
    ? '<ul class="cneeds" aria-label="' + attr(tx(t, "needs_label")) + '">' + needs.map(x =>
      '<li><a class="clink cneed cneed-' + attr(x.key) + '" href="' + attr(x.href) + '" data-need="' + attr(x.key) + '" data-n="' + x.n + '">'
      + esc(countText(t, "need_" + x.key, x.n, { count: hubNum(x.n) })) + "</a></li>").join("") + "</ul>"
    : "";
  return '<div class="card' + (needs.length ? " needs" : "") + '" data-project="' + attr(p.slug) + '"' + (needs.length ? ' data-needs="1"' : "") + ">"
    + '<div class="ctop"><a class="cname" href="' + attr(root) + '">' + esc(p.name) + "</a>"
    + '<span class="cpre">' + esc(p.prefix) + "-nnnn</span></div>"
    + needsHTML
    + (p.description ? '<p class="cdesc">' + esc(p.description) + "</p>" : "")
    + '<div class="bar">' + bar + "</div>"
    + '<div class="stats">'
    + hubStat("", c.open, tx(t, "open"))
    + hubStat("warn", c.in_progress, tx(t, "in_progress"))
    + hubStat("ok", c.ready, tx(t, "ready"))
    + hubStat("bug", c.open_bugs, tx(t, "bugs"))
    + "</div>"
    + '<div class="cfoot"><span>' + esc(tx(t, "foot", { closed: hubNum(c.closed), updated: c.updated || "—" }))
    + '</span><span class="clinks"><a class="clink" href="' + attr(root + "dashboard") + '" data-link="dashboard">' + esc(tx(t, "dashboard")) + "</a>"
    + '<span class="go">' + esc(tx(t, "go")) + "</span></span></div>"
    + "</div>";
}

/* ---------------- ハブの横断の要約 ---------------- */
// hubOverview はハブのカードの上に置く 4 区画（あなたの作業・進行中の作業・未解決の bug・最近の動き）。
// d は GET /api/v1/overview の応答、t は loadTexts の形の文面。数え方と並びはサーバが決め、ここでは描くだけにする。
// 値は必ず esc / attr を通して埋める。
function ovIssueHref(base, slug, id) {
  return base + "/p/" + encodeURIComponent(slug) + "/#" + encodeURIComponent(id);
}
function ovMore(t, n) {
  return n > 0 ? '<p class="ovmore">' + esc(countText(t, "ov_more", n, { count: hubNum(n) })) + "</p>" : "";
}
function ovProject(base, slug, name) {
  return '<a class="ovproj" href="' + attr(base + "/p/" + encodeURIComponent(slug) + "/") + '">' + esc(name) + "</a>";
}
function ovIssues(list, base, t, none, key) {
  if (!list || !list.length) return '<p class="ovnone">' + esc(tx(t, none)) + "</p>";
  return '<ul class="ovlist">' + list.map(it =>
    '<li data-' + key + '="' + attr(it.id) + '" data-slug="' + attr(it.slug) + '">'
    + '<a class="ovid" href="' + attr(ovIssueHref(base, it.slug, it.id)) + '">' + esc(it.id) + "</a>"
    + '<span class="ovtitle">' + esc(it.title) + "</span>"
    + '<span class="ovmeta">' + ovProject(base, it.slug, it.name)
    + (it.priority ? '<span class="ovprio">' + esc(it.priority) + "</span>" : "")
    + (key === "recent" ? '<span class="ovstatus">' + esc(it.status) + "</span>" : "")
    + '<span class="ovtime">' + esc(it.updated) + "</span></span></li>").join("") + "</ul>";
}
function ovHead(t, key, count) {
  return "<h2>" + esc(tx(t, key)) + (count === undefined ? "" : ' <span class="ovn">' + esc(countText(t, "ov_count", count, { count: hubNum(count) })) + "</span>") + "</h2>";
}
// hubFailed は読み取れなかったプロジェクトの知らせ（カードの上と要約の上で同じ見た目・同じ文面）。無ければ空。
export function hubFailed(list, t) {
  const failed = (list || []).map(p => p.name || p.slug).filter(Boolean);
  return failed.length ? '<p class="ovfailed" data-failed="' + failed.length + '">' + esc(tx(t, "ov_failed", { names: failed.join(", ") })) + "</p>" : "";
}
export function hubOverview(d, base, t) {
  const y = d.yours || {}, pg = d.in_progress || {}, bugs = d.bugs || {}, recent = d.recent || {};
  const rows = y.rows || [];
  const yours = '<section class="ovbox" data-ov="yours">'
    + "<h2>" + esc(tx(t, "ov_yours_h")) + ' <span class="ovn">' + esc(countText(t, "ov_yours_total", y.total || 0, { count: hubNum(y.total) })) + "</span></h2>"
    + (rows.length
      ? '<ul class="ovlist">' + rows.map(r => {
        const needs = hubNeeds({ slug: r.slug, attention: r }, base);
        return '<li data-yours="' + attr(r.slug) + '">' + ovProject(base, r.slug, r.name)
          + '<span class="cneeds">' + needs.map(x =>
            '<a class="cneed cneed-' + attr(x.key) + '" href="' + attr(x.href) + '" data-need="' + attr(x.key) + '" data-n="' + x.n + '">'
            + esc(countText(t, "need_" + x.key, x.n, { count: hubNum(x.n) })) + "</a>").join("") + "</span></li>";
      }).join("") + "</ul>"
      : '<p class="ovnone">' + esc(tx(t, "ov_yours_none")) + "</p>")
    + ovMore(t, y.more || 0)
    + '<p class="ovinbox"><a href="' + attr(base + "/decisions") + '" data-link="decisions">' + esc(tx(t, "ov_inbox")) + "</a></p>"
    + "</section>";
  const sessions = pg.sessions || [];
  const progress = '<section class="ovbox" data-ov="progress">' + ovHead(t, "ov_progress_h", pg.count || 0)
    + ovIssues(pg.issues, base, t, "ov_progress_none", "progress") + ovMore(t, pg.more || 0)
    + "<h3>" + esc(tx(t, "ov_sessions_h")) + "</h3>"
    + (sessions.length
      ? '<ul class="ovlist">' + sessions.map(s => {
        const root = base + "/p/" + encodeURIComponent(s.slug) + "/";
        const href = s.state === "waiting" ? root + "decisions" : root + "presence";
        return '<li data-session="' + attr(s.slug) + '" data-state="' + attr(s.state) + '">'
          + '<a class="ovstate ovstate-' + attr(s.state) + '" href="' + attr(href) + '">' + esc(s.state_text) + "</a>"
          + '<span class="ovtitle">' + esc(s.user) + (s.machine ? " / " + esc(s.machine) : "") + (s.branch ? " / " + esc(s.branch) : "")
          + ((s.issues || []).length ? " / " + esc(s.issues.join(", ")) : "") + "</span>"
          + '<span class="ovmeta">' + ovProject(base, s.slug, s.name) + (s.seen ? '<span class="ovtime">' + esc(s.seen) + "</span>" : "") + "</span></li>";
      }).join("") + "</ul>"
      : '<p class="ovnone">' + esc(tx(t, "ov_sessions_none")) + "</p>")
    + ovMore(t, pg.sessions_more || 0)
    + "</section>";
  const bugBox = '<section class="ovbox" data-ov="bugs">' + ovHead(t, "ov_bugs_h", bugs.count || 0)
    + ovIssues(bugs.issues, base, t, "ov_bugs_none", "bug") + ovMore(t, bugs.more || 0) + "</section>";
  const recentBox = '<section class="ovbox" data-ov="recent">' + ovHead(t, "ov_recent_h")
    + ovIssues(recent.issues, base, t, "ov_recent_none", "recent") + "</section>";
  return hubFailed(d.failed, t)
    + '<div class="ovgrid">' + yours + progress + bugBox + recentBox + "</div>";
}
