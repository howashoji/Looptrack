// 前の run で作った版の生成物を使い回す。
//
// 版ごとに VitePress で作り直すと 1 版に約 30 秒かかり、版はリリースのたびに増える。全部を毎回作ると workflow の
// 持ち時間を越えるので、前の run の生成物を置き場（pages.yml が actions/cache で持ち越す）に残し、同じ入力の版は写すだけにする。
//
// 置き場の形: <置き場>/<版>/site/（その版の出力）と <置き場>/<版>/stamp.json（下の stamp）。
// 使い回すのは、stamp の版・ref の SHA・道具の指紋がすべて今回と同じときだけ。どれかが違えば作り直す。
// 道具の指紋は site/ の生成に効くファイル（versions.json と試験を除く）の中身・SITE_BASE・Node の版から作る。
// 版の一覧は各版に焼き込まず、実行時にサイトの直下の versions.json から読む（VersionSelect.vue）。焼き込むと、
// 版が 1 つ増えるたびに全部の版の出力が変わり、使い回せなくなるため。
import crypto from 'node:crypto'
import fs from 'node:fs'
import path from 'node:path'

export const STAMP_FORMAT = 1

// 指紋に入れないもの: 生成物と依存の置き場・版の上書きの一覧（上書きは ref の SHA として stamp に入る）・試験。
const SKIP_DIRS = new Set(['node_modules', '.work', 'dist'])
const skipFile = (rel) => rel === 'versions.json' || rel === '.gitignore' || rel.endsWith('.test.mjs')

function listFiles(dir, rel = '') {
  const found = []
  for (const e of fs.readdirSync(path.join(dir, rel), { withFileTypes: true })) {
    const r = rel ? `${rel}/${e.name}` : e.name
    if (e.isDirectory()) {
      if (!SKIP_DIRS.has(e.name)) found.push(...listFiles(dir, r))
    } else if (!skipFile(r)) {
      found.push(r)
    }
  }
  return found
}

// toolFingerprint は site/ の生成に効く入力の指紋を返す。
export function toolFingerprint(siteDir, { siteBase, nodeVersion = process.version }) {
  const h = crypto.createHash('sha256')
  h.update(`format ${STAMP_FORMAT}\nbase ${siteBase}\nnode ${nodeVersion}\n`)
  for (const rel of listFiles(siteDir).sort()) {
    h.update(`file ${rel}\n`)
    h.update(fs.readFileSync(path.join(siteDir, rel)))
    h.update('\n')
  }
  return h.digest('hex')
}

// reusable は置き場にある版の生成物が今回の入力と同じなら、その stamp を返す。使えなければ null。
export function reusable(cacheDir, { version, sha, tool }) {
  if (!cacheDir) return null
  const entry = path.join(cacheDir, version)
  let stamp
  try {
    stamp = JSON.parse(fs.readFileSync(path.join(entry, 'stamp.json'), 'utf8'))
  } catch {
    return null
  }
  if (stamp.format !== STAMP_FORMAT || stamp.version !== version || stamp.sha !== sha || stamp.tool !== tool) return null
  if (!Array.isArray(stamp.packageRoots) || !Array.isArray(stamp.bundledInside)) return null
  if (!fs.existsSync(path.join(entry, 'site', 'index.html'))) return null
  return stamp
}

// remember は作った版の出力を置き場に写し、stamp を書く。stamp は出力を写し終えた後に書く（途中で止まった版を使い回さない）。
export function remember(cacheDir, { version, sha, tool, outDir, packageRoots, bundledInside }) {
  if (!cacheDir) return
  const entry = path.join(cacheDir, version)
  fs.rmSync(entry, { recursive: true, force: true })
  fs.mkdirSync(entry, { recursive: true })
  fs.cpSync(outDir, path.join(entry, 'site'), { recursive: true })
  const stamp = { format: STAMP_FORMAT, version, sha, tool, packageRoots: [...packageRoots].sort(), bundledInside: [...bundledInside].sort() }
  fs.writeFileSync(path.join(entry, 'stamp.json'), JSON.stringify(stamp, null, 2) + '\n')
}

// prune は今回の版の一覧に無い版を置き場から消す（タグを消した版を持ち越し続けないため）。
export function prune(cacheDir, versions) {
  if (!cacheDir || !fs.existsSync(cacheDir)) return []
  const keep = new Set(versions)
  const removed = []
  for (const e of fs.readdirSync(cacheDir, { withFileTypes: true })) {
    if (!keep.has(e.name)) {
      fs.rmSync(path.join(cacheDir, e.name), { recursive: true, force: true })
      removed.push(e.name)
    }
  }
  return removed.sort()
}
