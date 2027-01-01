<template>
  <div class="page-shell">
    <el-card class="page-card">
      <template #header>
        <div class="page-header">
          <div>
            <div class="title">应用日志</div>
            <div class="subtitle">按应用和日期查看 HTTP 与 MCP 请求，仅异常时记录响应正文。</div>
          </div>
          <div class="header-actions">
            <el-button size="small" :icon="Refresh" :disabled="loading" @click="load">刷新</el-button>
            <el-dropdown class="download-dropdown" :disabled="downloading" @command="download">
              <el-button size="small" type="primary" :icon="Download" :loading="downloading">下载日志</el-button>
              <template #dropdown>
                <el-dropdown-menu>
                  <el-dropdown-item command="date" :disabled="!date">下载所选日期</el-dropdown-item>
                  <el-dropdown-item command="all">{{ appId ? '下载该应用全部日志' : '下载全部应用日志' }}</el-dropdown-item>
                </el-dropdown-menu>
              </template>
            </el-dropdown>
            <el-button size="small" link type="danger" :icon="Delete" :disabled="downloading || clearing" @click="clearAll">清空全部</el-button>
          </div>
        </div>
      </template>

      <div class="log-toolbar">
        <el-select v-model="appId" filterable clearable placeholder="全部应用" @change="resetPage">
          <el-option v-for="app in apps" :key="app.id" :label="`${app.name} (${app.id})`" :value="app.id" />
        </el-select>
        <el-date-picker v-model="date" type="date" value-format="YYYY-MM-DD" placeholder="全部日期" clearable @change="resetPage" />
        <div class="log-search">
          <el-input v-model="keyword" clearable placeholder="搜索应用、IP、时间、状态码或日志内容"
            @clear="resetPage" @keyup.enter="resetPage" />
          <el-button @click="resetPage">搜索</el-button>
        </div>
        <div class="retention-settings">
          <span>保留天数</span>
          <el-input-number v-model="days" :min="0" :max="3650" :precision="0" size="small" controls-position="right" />
          <span class="settings-tip">0 表示禁用自动清理</span>
          <el-button size="small" type="primary" :disabled="days == null" :loading="saving" @click="saveSettings">保存设置</el-button>
        </div>
      </div>
      <el-alert v-if="dropped" type="warning" :closable="false" :title="`本次运行有 ${dropped} 条应用日志未能写入`" />
      <el-alert v-if="cleanupFailed" type="warning" :closable="false" title="应用日志自动清理失败，将在下次清理时重试" />
      <div ref="container" v-loading="loading" class="log-container">
        <div v-for="(item, index) in items" :key="index" class="log-item" :class="{ 'log-error': item.response || item.status >= 400 }">
          <div class="log-meta">
            <span class="log-time">{{ item.time }}</span>
            <span class="log-level">{{ item.status }}{{ item.response && item.status < 400 ? ' 异常' : '' }}</span>
            <span>{{ item.app_name }} ({{ item.app_id }})</span>
            <span>IP {{ item.ip }}</span>
          </div>
          <div class="log-message">{{ item.method }} {{ item.path }}{{ item.query ? `?${item.query}` : '' }}</div>
          <div v-if="item.request" class="log-message">请求正文：{{ item.request }}</div>
          <div v-if="item.response" class="log-message">异常响应：{{ item.response }}</div>
        </div>
        <el-empty v-if="!loading && !items.length" description="暂无应用日志" />
      </div>
      <StdPagination v-model:current-page="page" v-model:page-size="pageSize" :total="total" :page-sizes="[20, 50, 100]"
        @current-change="load" @size-change="resetPage" />
    </el-card>
  </div>
</template>

<script setup>
import { onActivated, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Delete, Download, Refresh } from '@element-plus/icons-vue'
import { clearDeveloperLogs, downloadDeveloperLogs, getDeveloperLogs, saveDeveloperLogSettings } from '@/api'
import StdPagination from '@/components/StdPagination.vue'

defineOptions({ name: 'DeveloperAppLogs' })

const appId = ref(useRoute().query.app_id || '')
const apps = ref([])
const date = ref('')
const keyword = ref('')
const days = ref(null)
const dropped = ref(0)
const cleanupFailed = ref(false)
const page = ref(1)
const pageSize = ref(50)
const total = ref(0)
const items = ref([])
const container = ref(null)
const loading = ref(false)
const saving = ref(false)
const downloading = ref(false)
const clearing = ref(false)
let loadVersion = 0

async function load() {
  const version = ++loadVersion
  loading.value = true
  try {
    const data = await getDeveloperLogs({
      app_id: appId.value, date: date.value, keyword: keyword.value.trim(),
      page: page.value, page_size: pageSize.value
    })
    if (version !== loadVersion) return
    items.value = data.items
    apps.value = data.apps
    total.value = data.total
    page.value = data.page
    dropped.value = data.dropped
    cleanupFailed.value = data.cleanup_failed
    if (days.value == null) days.value = data.retention_days
    if (container.value) container.value.scrollTop = 0
  } finally {
    if (version === loadVersion) loading.value = false
  }
}

function resetPage() {
  page.value = 1
  items.value = []
  total.value = 0
  load()
}

async function saveSettings() {
  saving.value = true
  try {
    await saveDeveloperLogSettings({ retention_days: days.value })
    ElMessage.success('应用日志保留设置已保存')
  } finally {
    saving.value = false
  }
}

async function clearAll() {
  const confirmed = await ElMessageBox.confirm('确定清空所有应用、所有日期的请求日志吗？系统日志不受影响。', '清空全部应用日志', { type: 'warning' }).catch(() => false)
  if (!confirmed) return
  clearing.value = true
  try {
    await clearDeveloperLogs()
    ElMessage.success('全部应用日志已清空')
    appId.value = ''
    date.value = ''
    keyword.value = ''
    resetPage()
  } finally {
    clearing.value = false
  }
}

async function download(command) {
  const selectedDate = command === 'date' ? date.value : ''
  const selectedApp = appId.value
  downloading.value = true
  try {
    const blob = await downloadDeveloperLogs({ app_id: selectedApp, date: selectedDate })
    if (!(blob instanceof Blob) || !blob.type.includes('application/zip')) throw new Error()
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = ['developer-app-logs', selectedApp, selectedDate].filter(Boolean).join('-') + '.zip'
    document.body.appendChild(link)
    link.click()
    link.remove()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  } catch (error) {
    ElMessage.error(error.response?.status === 404 ? '没有可下载的应用日志' : '应用日志下载失败')
  } finally {
    downloading.value = false
  }
}

onMounted(load)
onActivated(() => { if (!loading.value) load() })
</script>

<style scoped>
.page-shell { height: 100%; min-height: 0; }
.page-card { height: 100%; display: flex; flex-direction: column; }
.page-card :deep(.el-card__body) { flex: 1; min-height: 0; display: flex; flex-direction: column; overflow: hidden; }
.page-header { display: flex; align-items: center; justify-content: space-between; gap: 16px; }
.title { font-size: 18px; font-weight: 600; }
.subtitle { margin-top: 6px; color: #909399; font-size: 13px; line-height: 1.5; }
.header-actions { display: flex; gap: 8px; flex-shrink: 0; }
.log-toolbar, .retention-settings { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; min-width: 0; }
.log-toolbar { margin-bottom: 12px; }
.log-toolbar .el-select { width: 280px; }
.log-search { display: flex; align-items: center; flex: 1 1 340px; gap: 12px; min-width: 0; }
.retention-settings { margin-left: auto; }
.settings-tip { color: #909399; font-size: 12px; }
.log-container { flex: 1; min-height: 0; background: #1e1e1e; border-radius: 8px; padding: 15px; overflow-y: auto; font: 13px 'Courier New', monospace; }
.log-item { padding: 7px 0; border-bottom: 1px solid #333; color: #ddd; overflow-wrap: anywhere; line-height: 1.55; }
.log-item:last-child { border-bottom: none; }
.log-meta { display: flex; flex-wrap: wrap; gap: 10px; }
.log-time { color: #9ca3af; }
.log-level { font-weight: bold; color: #52c41a; }
.log-error .log-level { color: #f5222d; }
.log-message { white-space: pre-wrap; word-break: break-word; }
@media (max-width: 768px) {
  .page-shell { height: calc(100dvh - 52px - 76px - 24px); overflow: hidden; }
  .page-card :deep(.el-card__body) { display: block; overflow-y: auto; }
  .page-header { align-items: flex-start; flex-direction: column; }
  .title { font-size: 16px; }
  .subtitle { display: none; }
  .header-actions { width: 100%; display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); }
  .header-actions .el-button, .header-actions .download-dropdown, .download-dropdown :deep(.el-tooltip__trigger) { width: 100%; margin-left: 0; font-size: 12px; }
  .log-toolbar { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
  .log-toolbar .el-select, .log-toolbar :deep(.el-date-editor) { width: 100%; }
  .log-search { grid-column: 1 / -1; gap: 8px; }
  .retention-settings { grid-column: 1 / -1; margin-left: 0; gap: 6px 10px; }
  .log-container { height: 300px; padding: 10px; font-size: 12px; border-radius: 10px; }
  .log-meta { gap: 8px; margin-bottom: 6px; }
}
</style>
