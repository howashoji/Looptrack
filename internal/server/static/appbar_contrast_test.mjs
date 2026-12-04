// 帯とタブの機能ごとの色（appbar.css の .appbar の変数）が、明暗どちらの表示でも文字として読めること（4.5:1 以上）を確かめる。
// 値は appbar.css から読む。値を直したのにこのテストを直し忘れても、同じ値を見る。
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const css = readFileSync(fileURLToPath(new URL('./appbar.css', import.meta.url)), 'utf8');

// 最初の `.appbar{…}` が明るい表示、`prefers-color-scheme: dark` の中の `.appbar{…}` が暗い表示
function vars(block) {
  const out = {};
  for (const m of block.matchAll(/(--ab-[\w-]+)\s*:\s*(#[0-9a-fA-F]{6})\b/g)) out[m[1]] = m[2];
  return out;
}
const light = vars(css.match(/^\.appbar\{([^}]*)\}/m)[1]);
const dark = vars(css.match(/prefers-color-scheme:\s*dark\)\{\s*\.appbar\{([^}]*)\}/)[1]);

const rgb = (h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16));
const lin = (c) => { const v = c / 255; return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; };
const lum = (c) => { const [r, g, b] = c.map(lin); return 0.2126 * r + 0.7152 * g + 0.0722 * b; };
const ratio = (a, b) => { const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
// color-mix(in srgb, fg p%, bg) と同じ混ぜ方
const mix = (fg, bg, p) => fg.map((v, i) => v * p + bg[i] * (1 - p));
// 選ばれたタブの薄い背景の混ぜる割合は appbar.css の規則から読む（割合を変えたらこのテストも同じ値を見る）
const selectedRule = css.match(/\.ptab\[aria-current="page"\]\{([^}]*)\}/);
assert.ok(selectedRule, '選ばれたタブの規則（.ptab[aria-current="page"]）が appbar.css に無い');
const selectedMix = selectedRule[1].match(/background:\s*color-mix\(in srgb,\s*var\(--tab-c[^)]*\)\)\s*([\d.]+)%,\s*var\(--ab-bg\)\)/);
assert.ok(selectedMix, '選ばれたタブの背景が color-mix(in srgb, var(--tab-c, …) p%, var(--ab-bg)) の形でない');
const selectedRatio = Number(selectedMix[1]) / 100;

const features = ['board', 'dashboard', 'decisions'];
for (const [name, v] of [['明', light], ['暗', dark]]) {
  test(`機能の色の変数が ${name} の表示にそろっている`, () => {
    for (const k of ['--ab-bg', '--ab-fg', '--ab-c-create', '--ab-c-create-fg', ...features.map((f) => `--ab-c-${f}`)]) {
      assert.ok(v[k], `${name}の表示に ${k} が無い（変数名か書き方がずれている）`);
    }
  });
  for (const f of features) {
    test(`${name}: ${f} の色の文字が背景の上で 4.5:1 以上`, () => {
      const r = ratio(rgb(v[`--ab-c-${f}`]), rgb(v['--ab-bg']));
      assert.ok(r >= 4.5, `${v[`--ab-c-${f}`]} / ${v['--ab-bg']} = ${r.toFixed(2)}`);
    });
    test(`${name}: 選ばれた ${f} のタブ（薄い背景）の文字が 4.5:1 以上`, () => {
      const bg = mix(rgb(v[`--ab-c-${f}`]), rgb(v['--ab-bg']), selectedRatio);
      const r = ratio(rgb(v['--ab-fg']), bg);
      assert.ok(r >= 4.5, `${v['--ab-fg']} / ${f} = ${r.toFixed(2)}`);
    });
  }
  test(`${name}: 起票の文字が塗りの上で 4.5:1 以上`, () => {
    const r = ratio(rgb(v['--ab-c-create-fg']), rgb(v['--ab-c-create']));
    console.log(`  起票 ${name}: ${v['--ab-c-create-fg']} / ${v['--ab-c-create']} = ${r.toFixed(2)}`);
    assert.ok(r >= 4.5, `${r.toFixed(2)}`);
  });
}

// 対照: 足りない色（承認前の #2b8a3e に白）は落ちる
test('対照: #2b8a3e に白の文字は 4.5:1 に届かない（検出の経路が生きている）', () => {
  assert.ok(ratio(rgb('#ffffff'), rgb('#2b8a3e')) < 4.5);
});
