<script setup lang="ts">
import { ref } from 'vue'
import { ExternalLink, Info, RefreshCw } from 'lucide-vue-next'
import { appRelease, openProjectPage, projectUrl } from '../services/appRelease'
import { channelLabel } from '../services/core'
import { message } from '../services/request'

const { version, latest, busy, error, check } = appRelease
const linkError = ref('')
async function open(url: string) {
  linkError.value = ''
  try { await openProjectPage(url) }
  catch (cause) { linkError.value = message(cause) }
}
</script>

<template>
  <section id="about-playlet" tabindex="-1">
    <div class="pl-heading"><h2><Info aria-hidden="true" />关于 Playlet</h2></div>
    <p>当前版本 {{ version || '—' }} · {{ channelLabel }} · MIT 许可</p>
    <p>维护者 Serendipity404</p>
    <div class="about-actions">
      <button class="pl-secondary" @click="open(projectUrl)"><ExternalLink aria-hidden="true" />项目主页</button>
      <button class="pl-secondary" @click="open(`${projectUrl}/issues`)"><ExternalLink aria-hidden="true" />问题反馈</button>
      <button class="pl-secondary" :disabled="busy" @click="check(true)"><RefreshCw aria-hidden="true" />检查更新</button>
      <button v-if="latest?.releaseUrl" class="pl-primary" @click="open(latest.assetUrl || latest.releaseUrl!)"><ExternalLink aria-hidden="true" />{{ latest.assetUrl ? '下载适用的安装包' : '查看 GitHub 发布说明' }}</button>
    </div>
    <p v-if="busy" role="status">正在检查 GitHub Releases…</p>
    <p v-else-if="error" class="pl-warning" role="alert">{{ error }}</p>
    <p v-else-if="latest?.available" role="status">发现新版本 {{ latest.version }}<span v-if="!latest.assetUrl">。此发布未提供匹配当前设备和版本通道的安装包。</span></p>
    <p v-else-if="latest" role="status">当前已是最新版本</p>
    <p v-if="linkError" class="pl-warning" role="alert">{{ linkError }}</p>
    <h3>使用声明</h3>
    <p>Playlet 提供本地片库与播放工具。第三方站源的内容、可用性及使用条款由各站源提供。请仅访问您有权使用的内容，并遵守当地法律与站源条款。</p>
  </section>
</template>

<style scoped>
.about-actions { display:flex; gap:8px; flex-wrap:wrap }
p { color:var(--muted); line-height:1.6 }
h3 { margin-top:1rem }
</style>
