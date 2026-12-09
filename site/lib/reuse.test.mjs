// node --test site/lib/reuse.test.mjs
import assert from 'node:assert/strict'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import test from 'node:test'
import { prune, remember, reusable, toolFingerprint } from './reuse.mjs'

function tmp(t) {
  const d = fs.mkdtempSync(path.join(os.tmpdir(), 'looptrack-reuse-'))
  t.after(() => fs.rmSync(d, { recursive: true, force: true }))
  return d
}

function fakeSite(dir) {
  fs.mkdirSync(path.join(dir, 'lib'), { recursive: true })
  fs.mkdirSync(path.join(dir, 'node_modules', 'x'), { recursive: true })
  fs.writeFileSync(path.join(dir, 'build.mjs'), 'build\n')
  fs.writeFileSync(path.join(dir, 'lib', 'a.mjs'), 'a\n')
  fs.writeFileSync(path.join(dir, 'lib', 'a.test.mjs'), 'test\n')
  fs.writeFileSync(path.join(dir, 'versions.json'), '{}\n')
  fs.writeFileSync(path.join(dir, 'node_modules', 'x', 'index.js'), 'x\n')
}

function fakeOut(dir) {
  fs.mkdirSync(path.join(dir, 'ja'), { recursive: true })
  fs.writeFileSync(path.join(dir, 'index.html'), '<p>en</p>\n')
  fs.writeFileSync(path.join(dir, 'ja', 'index.html'), '<p>ja</p>\n')
  return dir
}

test('道具の指紋は生成に効くファイルで変わり、版の上書き・試験・依存の置き場では変わらない', (t) => {
  const site = tmp(t)
  fakeSite(site)
  const base = toolFingerprint(site, { siteBase: '/Looptrack/', nodeVersion: 'v22' })
  fs.writeFileSync(path.join(site, 'versions.json'), '{"overrides":{}}\n')
  fs.writeFileSync(path.join(site, 'lib', 'a.test.mjs'), 'changed\n')
  fs.writeFileSync(path.join(site, 'node_modules', 'x', 'index.js'), 'changed\n')
  assert.equal(toolFingerprint(site, { siteBase: '/Looptrack/', nodeVersion: 'v22' }), base)
  // 対照: 生成に効くものを変えると指紋が変わる。
  assert.notEqual(toolFingerprint(site, { siteBase: '/Other/', nodeVersion: 'v22' }), base)
  assert.notEqual(toolFingerprint(site, { siteBase: '/Looptrack/', nodeVersion: 'v24' }), base)
  fs.writeFileSync(path.join(site, 'lib', 'a.mjs'), 'a2\n')
  assert.notEqual(toolFingerprint(site, { siteBase: '/Looptrack/', nodeVersion: 'v22' }), base)
})

test('使い回すのは版・SHA・指紋がそろった版だけ', (t) => {
  const cache = tmp(t)
  const out = fakeOut(path.join(tmp(t), 'v1.0.0'))
  remember(cache, { version: 'v1.0.0', sha: 'aaa', tool: 'T', outDir: out, packageRoots: new Set(['node_modules/vue']), bundledInside: new Set() })
  const stamp = reusable(cache, { version: 'v1.0.0', sha: 'aaa', tool: 'T' })
  assert.deepEqual(stamp.packageRoots, ['node_modules/vue'])
  assert.equal(fs.readFileSync(path.join(cache, 'v1.0.0', 'site', 'ja', 'index.html'), 'utf8'), '<p>ja</p>\n')
  assert.equal(reusable(cache, { version: 'v1.0.0', sha: 'bbb', tool: 'T' }), null)
  assert.equal(reusable(cache, { version: 'v1.0.0', sha: 'aaa', tool: 'U' }), null)
  assert.equal(reusable(cache, { version: 'v1.0.1', sha: 'aaa', tool: 'T' }), null)
  assert.equal(reusable(null, { version: 'v1.0.0', sha: 'aaa', tool: 'T' }), null)
})

test('stamp が無い・壊れた・出力が欠けた版は使い回さない', (t) => {
  const cache = tmp(t)
  const out = fakeOut(path.join(tmp(t), 'v1.0.0'))
  remember(cache, { version: 'v1.0.0', sha: 'aaa', tool: 'T', outDir: out, packageRoots: [], bundledInside: [] })
  assert.notEqual(reusable(cache, { version: 'v1.0.0', sha: 'aaa', tool: 'T' }), null, '前提が崩れています: そろった版を使い回せない')
  fs.rmSync(path.join(cache, 'v1.0.0', 'site', 'index.html'))
  assert.equal(reusable(cache, { version: 'v1.0.0', sha: 'aaa', tool: 'T' }), null)
  remember(cache, { version: 'v1.0.0', sha: 'aaa', tool: 'T', outDir: out, packageRoots: [], bundledInside: [] })
  fs.writeFileSync(path.join(cache, 'v1.0.0', 'stamp.json'), '{')
  assert.equal(reusable(cache, { version: 'v1.0.0', sha: 'aaa', tool: 'T' }), null)
  fs.rmSync(path.join(cache, 'v1.0.0', 'stamp.json'))
  assert.equal(reusable(cache, { version: 'v1.0.0', sha: 'aaa', tool: 'T' }), null)
})

test('作り直した版は前の出力を残さない', (t) => {
  const cache = tmp(t)
  const first = fakeOut(path.join(tmp(t), 'a'))
  fs.writeFileSync(path.join(first, 'old.html'), 'old\n')
  remember(cache, { version: 'v1.0.0', sha: 'aaa', tool: 'T', outDir: first, packageRoots: [], bundledInside: [] })
  const second = fakeOut(path.join(tmp(t), 'b'))
  remember(cache, { version: 'v1.0.0', sha: 'bbb', tool: 'T', outDir: second, packageRoots: [], bundledInside: [] })
  assert.equal(fs.existsSync(path.join(cache, 'v1.0.0', 'site', 'old.html')), false)
  assert.equal(reusable(cache, { version: 'v1.0.0', sha: 'aaa', tool: 'T' }), null)
})

test('一覧から消えた版を置き場から捨てる', (t) => {
  const cache = tmp(t)
  for (const v of ['v1.0.0', 'v1.0.1', 'v2.0.0']) fs.mkdirSync(path.join(cache, v))
  assert.deepEqual(prune(cache, ['v1.0.1', 'v2.0.0']), ['v1.0.0'])
  assert.deepEqual(fs.readdirSync(cache).sort(), ['v1.0.1', 'v2.0.0'])
  assert.deepEqual(prune(path.join(cache, 'none'), ['v1.0.1']), [])
})
