<template>
  <div class="backups page-shell">
    <el-card class="page-card">
      <template #header>
        <div class="page-header">
          <div>
            <div class="title-row">
              <span class="title">备份中心</span>
              <el-button class="mobile-info-button" type="primary" link aria-label="查看备份中心说明" @click="showPageDescription">
                <el-icon><InfoFilled /></el-icon>
              </el-button>
            </div>
            <div class="subtitle">{{ pageDescription }}</div>
          </div>
          <div class="header-actions">
            <input ref="fileInput" class="hidden-file-input" type="file" accept=".zip,application/zip" @change="handleImportFileChange" />
            <el-button :disabled="loading || !settings" @click="openSettings">备份配置</el-button>
            <el-button :loading="loading" @click="loadOverview">刷新</el-button>
            <el-button :loading="importing" @click="openImportPicker">导入备份</el-button>
            <el-button type="primary" :loading="creating" @click="handleCreateBackup">立即备份</el-button>
          </div>
        </div>
      </template>

      <div class="backup-content" v-loading="loading">
        <section v-if="settings" class="form-section">
          <div class="section-title">运行状态</div>
          <div class="info-grid">
            <div class="info-item">
              <span>定时状态</span>
              <strong>{{ settings.enabled ? '已启用' : '未启用' }}</strong>
            </div>
            <div class="info-item">
              <span>下次执行</span>
              <strong>{{ formatTime(status.next_run_at) }}</strong>
            </div>
            <div class="info-item">
              <span>保留数量</span>
              <strong>{{ settings.retention }} 份</strong>
            </div>
            <div class="info-item">
              <span>本地备份</span>
              <strong>{{ files.length }} 份</strong>
            </div>
            <div v-if="settings.oss.enabled" class="info-item">
              <span>S3 保留</span>
              <strong>{{ settings.oss.retention }} 份</strong>
            </div>
            <div v-if="status.last_error" class="info-item wide">
              <span>最近错误</span>
              <strong class="error-text">{{ status.last_error }}</strong>
            </div>
          </div>
        </section>

        <section class="form-section file-section">
          <div class="section-title">备份文件</div>
          <el-table :data="files" empty-text="暂无备份文件">
            <el-table-column prop="name" label="文件名" min-width="260" />
            <el-table-column label="大小" width="120">
              <template #default="{ row }">{{ formatSize(row.size) }}</template>
            </el-table-column>
            <el-table-column label="创建时间" width="190">
              <template #default="{ row }">{{ formatTime(row.created_at) }}</template>
            </el-table-column>
            <el-table-column label="操作" width="220" fixed="right">
              <template #default="{ row }">
                <el-button type="primary" link :disabled="restoring" @click="openRestoreDialog(row)">恢复</el-button>
                <el-button type="primary" link @click="downloadBackup(row)">下载</el-button>
                <el-button type="danger" link :disabled="restoring || importing" @click="handleDeleteBackup(row)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
          <!-- 手机：文件卡片替代宽表格 -->
          <div class="mobile-file-list">
            <div v-for="row in files" :key="row.name" class="mobile-file-item">
              <div class="mobile-file-name">{{ row.name }}</div>
              <div class="mobile-file-meta">{{ formatSize(row.size) }} · {{ formatTime(row.created_at) }}</div>
              <div class="mobile-file-actions">
                <el-button size="small" type="primary" plain :disabled="restoring" @click="openRestoreDialog(row)">恢复</el-button>
                <el-button size="small" @click="downloadBackup(row)">下载</el-button>
                <el-button size="small" type="danger" plain :disabled="restoring || importing" @click="handleDeleteBackup(row)">删除</el-button>
              </div>
            </div>
            <el-empty v-if="!files.length" description="暂无备份文件" :image-size="80" />
          </div>
        </section>
      </div>

    </el-card>

    <el-dialog
      v-model="settingsVisible"
      title="备份配置"
      width="min(760px, 94vw)"
      top="8vh"
      :close-on-click-modal="false"
      :close-on-press-escape="!saving"
      :show-close="!saving"
      @closed="form.oss.secret_key = ''"
    >
      <div class="section-desc">定时表达式支持 5 位或 6 位 cron，路径按当前系统自动处理。</div>
      <el-form class="backup-form" :model="form" label-width="120px">
        <el-form-item label="定时备份">
          <el-switch v-model="form.enabled" />
          <span class="hint">{{ form.enabled ? '按 cron 自动备份' : '仅允许手动备份' }}</span>
        </el-form-item>
        <el-form-item label="Cron 表达式">
          <el-input v-model="form.cron" placeholder="0 3 * * *" />
        </el-form-item>
        <el-form-item label="备份目录">
          <el-input v-model="form.backup_dir" placeholder="./backups" />
        </el-form-item>
        <el-form-item label="S3 备份">
          <el-switch v-model="form.oss.enabled" />
          <span class="hint">备份完成后上传到 S3 数据桶</span>
        </el-form-item>
        <template v-if="form.oss.enabled">
          <el-form-item label="存储桶">
            <el-input v-model="form.oss.bucket" placeholder="my-backup-bucket" />
          </el-form-item>
          <el-form-item label="Endpoint">
            <el-input v-model="form.oss.endpoint" placeholder="AWS S3 可留空；兼容存储填写服务地址" />
          </el-form-item>
          <el-form-item label="区域">
            <el-input v-model="form.oss.region" placeholder="us-east-1" />
          </el-form-item>
          <el-form-item label="Access Key">
            <el-input v-model="form.oss.access_key" autocomplete="off" />
          </el-form-item>
          <el-form-item label="Secret Key">
            <el-input v-model="form.oss.secret_key" type="password" show-password autocomplete="new-password" placeholder="留空保持已配置的密钥不变" />
          </el-form-item>
          <el-form-item label="寻址方式">
            <el-select v-model="form.oss.addressing_style" class="addressing-style-select">
              <el-option label="自动（SDK 默认）" value="auto" />
              <el-option label="Path-style" value="path" />
              <el-option label="Virtual-hosted-style" value="virtual" />
            </el-select>
            <span class="hint">按 S3 服务要求选择</span>
          </el-form-item>
          <el-form-item label="对象前缀">
            <el-input v-model="form.oss.prefix" placeholder="allbot/" />
          </el-form-item>
          <el-form-item label="远程保留">
            <el-input-number v-model="form.oss.retention" :min="1" :max="3650" />
            <span class="hint">S3 保留最新备份，建议多于本地保留数量</span>
          </el-form-item>
        </template>
        <el-form-item label="保留最新">
          <el-input-number v-model="form.retention" :min="1" :max="365" />
          <span class="hint">超过数量后自动删除最旧备份</span>
        </el-form-item>
        <el-form-item label="备份内容">
          <el-checkbox v-model="form.include_plugins">插件目录</el-checkbox>
          <el-checkbox v-model="form.include_data">数据与 OpenAPI</el-checkbox>
          <el-checkbox v-model="form.include_images">图片文件</el-checkbox>
          <el-checkbox v-model="form.include_logs">日志文件</el-checkbox>
          <el-checkbox v-model="form.include_runtime_env">运行环境与依赖</el-checkbox>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button :disabled="saving" @click="settingsVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="handleSaveSettings">保存配置</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="importSummaryVisible" title="备份导入成功" width="520px">
      <div v-if="importResult" class="summary-panel">
        <div class="summary-row"><span>备份包名</span><strong>{{ importResult.file?.name || '-' }}</strong></div>
        <div class="summary-row"><span>原始创建时间</span><strong>{{ formatTime(importResult.manifest?.created_at) }}</strong></div>
        <div class="summary-row"><span>包含内容</span><strong>{{ formatSummaryIncludes(importResult.summary) }}</strong></div>
        <div class="summary-row"><span>文件数量</span><strong>{{ importResult.summary?.file_count || 0 }} 个</strong></div>
        <div class="summary-row"><span>解压大小</span><strong>{{ formatSize(importResult.summary?.total_size) }}</strong></div>
        <el-alert v-if="importResult.warnings?.length" class="summary-alert" type="warning" :closable="false" :title="importResult.warnings.join('；')" />
      </div>
      <template #footer>
        <el-button type="primary" @click="importSummaryVisible = false">知道了</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="restoreDialogVisible" title="恢复备份" width="560px" :close-on-click-modal="!restoring">
      <div v-if="selectedBackup" class="restore-panel">
        <el-alert type="warning" :closable="false" title="恢复会覆盖当前选择的数据。系统会先创建当前环境快照，恢复完成后需要重启 AllBot。" />
        <div class="restore-name">{{ selectedBackup.name }}</div>
        <el-checkbox v-model="restoreForm.include_data">恢复数据库配置</el-checkbox>
        <el-checkbox v-model="restoreForm.include_plugins">恢复插件目录</el-checkbox>
        <el-checkbox v-model="restoreForm.include_openapis">恢复 OpenAPI 文件</el-checkbox>
        <el-checkbox v-model="restoreForm.include_images">恢复图片文件</el-checkbox>
        <el-checkbox v-model="restoreForm.include_logs">恢复日志文件</el-checkbox>
        <el-checkbox v-model="restoreForm.include_runtime_env">恢复运行环境与依赖</el-checkbox>
        <el-alert v-if="restoreForm.include_runtime_env" type="info" :closable="false" title="将恢复运行环境 Profile 和依赖清单；托管环境会自动下载解释器并安装依赖，手动环境路径不可用时会在结果中提示。" />
        <el-divider />
        <el-checkbox v-model="restoreForm.confirm">我已确认恢复会覆盖当前数据</el-checkbox>
      </div>
      <template #footer>
        <el-button :disabled="restoring" @click="restoreDialogVisible = false">取消</el-button>
        <el-button type="danger" :loading="restoring" :disabled="!canSubmitRestore" @click="handleRestoreBackup">确认恢复</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
defineOptions({ name: 'Backups' })
import { computed, onMounted, reactive, ref } from 'vue'
import { InfoFilled } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { createBackup, deleteBackup, getBackups, importBackup, restoreBackup, saveBackupSettings } from '@/api'
import { useAuthStore } from '@/stores/auth'
import { isDemoMode } from '@/demo/mockApi'

const authStore = useAuthStore()
const loading = ref(false)
const settingsVisible = ref(false)
const settings = ref(null)
const saving = ref(false)
const creating = ref(false)
const importing = ref(false)
const restoring = ref(false)
const fileInput = ref(null)
const files = ref([])
const importResult = ref(null)
const importSummaryVisible = ref(false)
const restoreDialogVisible = ref(false)
const selectedBackup = ref(null)
const status = reactive({ running: false, next_run_at: '', last_error: '' })
const form = reactive(createDefaultSettings())
const restoreForm = reactive(createDefaultRestoreForm())
const canSubmitRestore = computed(() => restoreForm.confirm && (restoreForm.include_data || restoreForm.include_plugins || restoreForm.include_openapis || restoreForm.include_images || restoreForm.include_logs || restoreForm.include_runtime_env))
const pageDescription = '备份插件目录、OpenAPI 文件、图片文件、日志文件、运行环境依赖和配置数据，支持定时执行与自动清理旧备份。'

onMounted(() => {
  loadOverview()
})

const showPageDescription = () => {
  ElMessageBox.alert(pageDescription, '备份中心说明', {
    confirmButtonText: '知道了',
    type: 'info'
  })
}

const loadOverview = async () => {
  loading.value = true
  try {
    const data = await getBackups()
    settings.value = normalizeSettings(data.settings)
    Object.assign(status, data.status || {})
    files.value = Array.isArray(data.files) ? data.files : []
  } finally {
    loading.value = false
  }
}

const openSettings = () => {
  Object.assign(form, normalizeSettings(settings.value))
  settingsVisible.value = true
}

const handleSaveSettings = async () => {
  if (!form.include_plugins && !form.include_data && !form.include_images && !form.include_logs && !form.include_runtime_env) {
    ElMessage.error('至少需要选择插件目录、数据、图片文件、日志文件或运行环境与依赖')
    return
  }
  saving.value = true
  try {
    const data = await saveBackupSettings(normalizeSettings(form))
    settings.value = normalizeSettings(data.settings)
    Object.assign(status, data.status || {})
    settingsVisible.value = false
    ElMessage.success('备份配置已保存')
  } finally {
    saving.value = false
  }
}

const handleCreateBackup = async () => {
  creating.value = true
  try {
    await createBackup()
    ElMessage.success('备份创建成功')
    await loadOverview()
  } finally {
    creating.value = false
  }
}

const openImportPicker = () => {
  fileInput.value?.click()
}

const handleImportFileChange = async (event) => {
  const file = event.target.files?.[0]
  event.target.value = ''
  if (!file) return
  if (!file.name.toLowerCase().endsWith('.zip')) {
    ElMessage.error('请选择 zip 格式的备份包')
    return
  }
  const formData = new FormData()
  formData.append('file', file)
  importing.value = true
  try {
    importResult.value = await importBackup(formData)
    importSummaryVisible.value = true
    ElMessage.success('备份导入成功')
    await loadOverview()
  } finally {
    importing.value = false
  }
}

const openRestoreDialog = (row) => {
  selectedBackup.value = row
  Object.assign(restoreForm, createDefaultRestoreForm())
  restoreDialogVisible.value = true
}

const handleRestoreBackup = async () => {
  if (!selectedBackup.value || !canSubmitRestore.value) return
  restoring.value = true
  try {
    const result = await restoreBackup(selectedBackup.value.name, { ...restoreForm })
    restoreDialogVisible.value = false
    const warningText = result?.warnings?.length ? `\n\n提示：${result.warnings.join('；')}` : ''
    ElMessageBox.alert(`恢复完成，请重启 AllBot 服务使配置、插件、OpenAPI、图片文件、日志文件和运行环境完全生效。${warningText}`, '恢复完成', {
      confirmButtonText: '知道了',
      type: 'success'
    })
    await loadOverview()
  } finally {
    restoring.value = false
  }
}

const handleDeleteBackup = async (row) => {
  await ElMessageBox.confirm(`确定删除备份 ${row.name} 吗？`, '删除备份', {
    confirmButtonText: '删除',
    cancelButtonText: '取消',
    type: 'warning'
  })
  await deleteBackup(row.name)
  ElMessage.success('备份已删除')
  await loadOverview()
}

const downloadBackup = async (row) => {
  if (isDemoMode) {
    ElMessage.info('演示环境不提供真实备份文件下载')
    return
  }
  const response = await fetch(`/api/backups/${encodeURIComponent(row.name)}/download`, {
    headers: { Authorization: `Bearer ${authStore.token}` }
  })
  if (!response.ok) {
    ElMessage.error('下载失败')
    return
  }
  const blob = await response.blob()
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = row.name
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
  URL.revokeObjectURL(url)
}

function createDefaultRestoreForm() {
  return {
    include_data: false,
    include_plugins: true,
    include_openapis: true,
    include_images: false,
    include_logs: false,
    include_runtime_env: false,
    confirm: false
  }
}

function createDefaultSettings() {
  return {
    enabled: false,
    cron: '0 3 * * *',
    retention: 7,
    backup_dir: './backups',
    include_plugins: true,
    include_data: true,
    include_images: true,
    include_logs: true,
    include_runtime_env: true,
    oss: { enabled: false, retention: 30, provider: '', bucket: '', endpoint: '', region: 'us-east-1', access_key: '', secret_key: '', addressing_style: 'auto', prefix: 'allbot/' }
  }
}

function normalizeSettings(value = {}) {
  const defaults = createDefaultSettings()
  return {
    ...defaults,
    ...value,
    oss: { ...defaults.oss, ...(value.oss || {}) }
  }
}

function formatTime(value) {
  if (!value) return '-'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '-'
  return date.toLocaleString('zh-CN', { hour12: false })
}

function formatSize(size) {
  const value = Number(size) || 0
  if (value < 1024) return `${value} B`
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KB`
  if (value < 1024 * 1024 * 1024) return `${(value / 1024 / 1024).toFixed(1)} MB`
  return `${(value / 1024 / 1024 / 1024).toFixed(1)} GB`
}

function formatSummaryIncludes(summary = {}) {
  const includes = []
  if (summary.has_data) includes.push('数据库')
  if (summary.has_plugins) includes.push('插件目录')
  if (summary.has_openapis) includes.push('OpenAPI 文件')
  if (summary.has_images) includes.push('图片文件')
  if (summary.has_logs) includes.push('日志文件')
  if (summary.has_runtime_env) includes.push('运行环境与依赖')
  return includes.length ? includes.join('、') : '无可恢复内容'
}
</script>

<style scoped>
.page-shell { height: 100%; min-height: 0; }
.page-card { height: 100%; display: flex; flex-direction: column; }
.page-card :deep(.el-card__body) { flex: 1; min-height: 0; display: flex; flex-direction: column; overflow: hidden; }
.page-header { display: flex; align-items: center; justify-content: space-between; gap: 16px; }
.title-row { display: flex; align-items: center; gap: 6px; }
.title { font-size: 18px; font-weight: 600; }
.mobile-info-button { display: none; padding: 0; font-size: 16px; }
.subtitle { margin-top: 6px; color: #909399; font-size: 13px; line-height: 1.5; }
.header-actions { display: flex; align-items: center; flex-shrink: 0; gap: 10px; }
.header-actions .el-button { margin-left: 0; }

.backup-content {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding-right: 4px;
}

.form-section {
  padding: 14px 16px 16px;
  margin-bottom: 14px;
  border: 1px solid var(--border-default);
  border-radius: 10px;
  background: var(--bg-surface);
}

.section-title {
  margin-bottom: 12px;
  font-size: 14px;
  font-weight: 600;
  color: var(--text-primary);
}

.section-desc { margin-bottom: 14px; color: var(--text-tertiary); font-size: 13px; }
.backup-form { max-height: 60dvh; overflow-y: auto; padding-right: 8px; }
.backup-form :deep(.el-form-item:last-child) { margin-bottom: 0; }
.addressing-style-select { width: 280px; }
.hint { margin-left: 10px; color: var(--text-tertiary); }
.hidden-file-input { display: none; }

.summary-panel,
.restore-panel { display: grid; gap: 12px; }
.summary-row { display: flex; justify-content: space-between; gap: 16px; }
.summary-row span { color: #909399; }
.summary-row strong { color: #303133; text-align: right; word-break: break-all; }
.summary-alert { margin-top: 4px; }
.restore-name { padding: 10px 12px; border-radius: 8px; background: #f8fafc; font-weight: 600; word-break: break-all; }
.restore-panel :deep(.el-checkbox) { margin-right: 0; }

/* 运行状态用一行紧凑的「名称 值」展示，不再占满首屏 */
.info-grid {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 28px;
}

.info-item {
  display: flex;
  align-items: baseline;
  gap: 8px;
  min-width: 0;
}

.info-item.wide { flex-basis: 100%; }
.info-item span { flex-shrink: 0; color: var(--text-tertiary); font-size: 12px; }
.info-item strong { color: var(--text-primary); font-weight: 500; word-break: break-all; }
.error-text { color: var(--color-danger) !important; }
.file-section { padding-bottom: 8px; }
.mobile-file-list { display: none; }
.mobile-file-item { padding: 12px; border: 1px solid var(--border-default); border-radius: var(--radius-md); background: var(--bg-surface); display: flex; flex-direction: column; gap: 6px; }
.mobile-file-name { font-size: 14px; font-weight: 600; word-break: break-all; }
.mobile-file-meta { font-size: 12px; color: var(--text-tertiary); }
.mobile-file-actions { display: flex; gap: 8px; margin-top: 4px; }

@media (max-width: 768px) {
  .page-shell {
    height: calc(100dvh - 52px - 76px - 24px);
    overflow: hidden;
  }

  .page-card :deep(.el-card__body) { padding: 12px; }
  .page-header { align-items: flex-start; flex-direction: column; }
  .mobile-info-button { display: inline-flex; }
  .subtitle { display: none; }
  .title { font-size: 16px; }
  .header-actions {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    width: 100%;
  }
  .header-actions .el-button { width: 100%; margin-left: 0; }
  .backup-content { padding-right: 0; }
  .form-section { padding: 12px; border-radius: 12px; }
  .backup-form { max-height: none; overflow: visible; padding-right: 0; }
  .backups :deep(.el-form-item) { display: block; margin-bottom: 16px; }
  .backups :deep(.el-form-item__label) {
    width: 100% !important;
    justify-content: flex-start;
    padding: 0 0 6px;
    font-weight: 600;
  }
  .backups :deep(.el-form-item__content) { margin-left: 0 !important; }
  .backups :deep(.el-input-number) { width: 100%; }
  .addressing-style-select { width: 100%; }
  .hint { display: block; margin: 6px 0 0; }
  .info-grid { gap: 6px 16px; }
  .file-section :deep(.el-table) { display: none; }
  .mobile-file-list { display: flex; flex-direction: column; gap: 8px; }
}
</style>
