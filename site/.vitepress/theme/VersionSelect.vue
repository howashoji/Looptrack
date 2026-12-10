<script setup>
// 版を選ぶ欄。版ごとに別の VitePress のサイトなので、版をまたぐ移動はページの読み込み直しで行う。
// 移った先にそのページが無ければ、サイトの直下の 404.html がその版の先頭へ案内する。
// 版の一覧は各版に焼き込まず、サイトの直下の versions.json（build.mjs が毎回書く）を開いたときに読む。
// 前の run の生成物を使い回した古い版でも、後から増えた版が並ぶようにするため。読めなければ今の版だけを並べる。
import { computed, onMounted, ref } from 'vue'
import { useData } from 'vitepress'

const { theme, lang } = useData()
const conf = computed(() => theme.value.looptrack)
const label = computed(() => (lang.value === 'ja' ? '版' : 'Version'))
const loaded = ref(null)
const versions = computed(() => {
  const list = loaded.value ?? conf.value.versions
  return list.includes(conf.value.current) ? list : [conf.value.current, ...list]
})

onMounted(async () => {
  try {
    const res = await fetch(`${conf.value.siteBase}versions.json`, { cache: 'no-cache' })
    if (!res.ok) return
    const body = await res.json()
    if (Array.isArray(body.versions) && body.versions.every((v) => typeof v === 'string')) loaded.value = body.versions
  } catch {
    // 読めないときは今の版だけのまま。移動は 404.html の案内で補える。
  }
})

function go(event) {
  const target = event.target.value
  const { siteBase, current } = conf.value
  if (target === current) return
  const prefix = `${siteBase}${current}/`
  const rest = location.pathname.startsWith(prefix) ? location.pathname.slice(prefix.length) : ''
  location.href = `${siteBase}${target}/${rest}${location.search}${location.hash}`
}
</script>

<template>
  <div class="lt-version">
    <select :aria-label="label" :title="label" :value="conf.current" @change="go">
      <option v-for="v in versions" :key="v" :value="v" :selected="v === conf.current">{{ v }}</option>
    </select>
  </div>
</template>
