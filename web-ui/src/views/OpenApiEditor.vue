<template>
  <div class="open-api-editor-page">
    <el-card class="editor-card">
      <template #header>
        <div class="card-header">
          <div class="header-left">
            <el-button size="small" @click="goBack">
              <el-icon><ArrowLeft /></el-icon>
              返回
            </el-button>
            <div>
              <span class="title">编辑接口：{{ form.name || apiId }}</span>
              <div class="subtitle">编辑开放接口的单文件脚本，保存后通过 /api/open 路径调用。</div>
            </div>
          </div>
          <div class="header-actions">
            <el-button :loading="loading" @click="loadDetail">刷新</el-button>
            <el-button type="primary" :loading="saving" @click="saveCode">保存</el-button>
          </div>
        </div>
      </template>

      <div v-loading="loading" class="editor-layout">
        <aside class="file-panel">
          <div class="file-panel-header">
            <div class="file-panel-title">接口文件</div>
            <el-tag size="small" type="info">{{ runtimeLabel }}</el-tag>
          </div>
          <div class="runtime-controls">
            <el-radio-group v-model="form.runtime" size="small">
              <el-radio-button value="nodejs">Node.js</el-radio-button>
              <el-radio-button value="python">Python</el-radio-button>
            </el-radio-group>
            <el-select v-model="form.runtime_profile" clearable size="small" placeholder="使用默认运行环境" class="profile-select">
              <el-option
                v-for="profile in runtimeProfilesBy(form.runtime)"
                :key="profile.id"
                :label="runtimeProfileLabel(profile)"
                :value="profile.id"
              />
            </el-select>
          </div>
          <el-tree
            :data="fileTree"
            node-key="path"
            :props="treeProps"
            :default-expanded-keys="['root']"
            highlight-current
            :current-node-key="selectedFile"
            @node-click="handleNodeClick"
          >
            <template #default="{ data }">
              <span class="tree-node" :class="{ muted: data.type === 'directory' }">
                <el-icon v-if="data.type === 'directory'"><Folder /></el-icon>
                <el-icon v-else><Document /></el-icon>
                <span>{{ data.name }}</span>
              </span>
            </template>
          </el-tree>
          <el-alert class="file-tip" type="info" :closable="false" show-icon>
            <template #title>文件名由接口路径和运行语言生成，例如 a.js 或 a.py。</template>
          </el-alert>
        </aside>

        <main class="editor-main">
          <section class="code-panel">
            <div class="code-panel-header">
              <span>代码编辑器</span>
              <code class="file-name">{{ selectedFile }}</code>
            </div>
            <div ref="editorContainer" class="code-editor-container"></div>
          </section>
        </main>
      </div>
    </el-card>
  </div>
</template>

<script setup>
defineOptions({ name: 'OpenApiEditor' })
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { ArrowLeft, Document, Folder } from '@element-plus/icons-vue'
import { getOpenApi, getOpenApiCode, getRuntimeProfiles, updateOpenApiCode } from '@/api'
import { EditorView, basicSetup } from 'codemirror'
import { python } from '@codemirror/lang-python'
import { javascript } from '@codemirror/lang-javascript'
import { oneDark } from '@codemirror/theme-one-dark'

const route = useRoute()
const router = useRouter()
const apiId = computed(() => String(route.params.id || ''))
const loading = ref(false)
const saving = ref(false)
const editorContainer = ref(null)
const form = ref(defaultForm())
const runtimeProfiles = ref([])
const treeProps = { children: 'children', label: 'name' }
let editorView = null

const normalizedPath = computed(() => normalizeOpenPath(form.value.path || apiId.value))
const selectedFile = computed(() => codeFileName(normalizedPath.value || apiId.value, form.value.runtime))
const runtimeLabel = computed(() => normalizeRuntime(form.value.runtime) === 'python' ? 'Python' : 'Node.js')
const fileTree = computed(() => [
  {
    name: '开放接口',
    path: 'root',
    type: 'directory',
    children: [
      {
        name: selectedFile.value,
        path: selectedFile.value,
        type: 'file',
        text: true
      }
    ]
  }
])

watch(() => form.value.runtime, (runtime) => {
  if (!form.value.runtime_profile) return
  const matched = runtimeProfiles.value.some(profile => profile.id === form.value.runtime_profile && profile.runtime === runtime)
  if (!matched) form.value.runtime_profile = ''
})

async function loadRuntimeProfiles() {
  try {
    const data = await getRuntimeProfiles()
    runtimeProfiles.value = Array.isArray(data) ? data : []
  } catch {
    runtimeProfiles.value = []
  }
}

function runtimeProfilesBy(runtime) {
  return runtimeProfiles.value.filter(profile => profile.runtime === runtime && profile.enabled)
}

function runtimeProfileLabel(profile) {
  return `${profile.name || profile.id}${profile.default ? '（默认）' : ''}`
}

async function loadDetail() {
  if (apiId.value === 'new') {
    ElMessage.warning('请先在列表页新建接口')
    router.replace('/open-apis')
    return
  }

  loading.value = true
  try {
    const detail = await getOpenApi(apiId.value)
    form.value = normalizeDetail(unwrapDetail(detail))
    try {
      const codeResult = await getOpenApiCode(apiId.value)
      await resetEditor(resolveCode(codeResult, form.value.runtime))
    } catch (error) {
      ElMessage.error('加载接口代码失败，已使用默认模板: ' + errorMessage(error))
      await resetEditor(defaultCode(form.value.runtime))
    }
  } catch (error) {
    ElMessage.error('加载接口配置失败: ' + errorMessage(error))
  } finally {
    loading.value = false
  }
}

function unwrapDetail(detail = {}) {
  return detail.item || detail.api || detail.open_api || detail.openApi || detail
}

function normalizeDetail(detail = {}) {
  return {
    id: detail.id || apiId.value,
    name: detail.name || detail.title || apiId.value,
    path: normalizeOpenPath(detail.path || detail.url_path || detail.urlPath || apiId.value),
    method: String(detail.method || 'POST').toUpperCase(),
    enabled: Boolean(detail.enabled),
    runtime: normalizeRuntime(detail.runtime),
    runtime_profile: detail.runtime_profile || '',
    entry: detail.entry || '',
    description: detail.description || ''
  }
}

function resolveCode(result, runtime) {
  if (typeof result === 'string') return result || defaultCode(runtime)
  return result?.code || result?.content || defaultCode(runtime)
}

function defaultForm() {
  return {
    id: '',
    name: '',
    path: '',
    method: 'POST',
    enabled: true,
    runtime: 'nodejs',
    runtime_profile: '',
    entry: '',
    description: ''
  }
}

function defaultCode(runtime) {
  if (normalizeRuntime(runtime) === 'python') {
    return `async def action(ctx, req, res):\n    res.json({"ok": True, "message": "hello from open api"})\n`
  }
  return `module.exports.action = async function action(ctx, req, res) {\n  res.json({ ok: true, message: 'hello from open api' })\n}\n`
}

async function resetEditor(code) {
  destroyEditor()
  await nextTick()
  createEditor(code || '')
}

function createEditor(code) {
  if (!editorContainer.value) return
  editorView = new EditorView({
    doc: code,
    extensions: [basicSetup, languageFor(selectedFile.value), oneDark, EditorView.lineWrapping],
    parent: editorContainer.value
  })
}

async function saveCode() {
  if (!apiId.value || apiId.value === 'new') {
    ElMessage.warning('接口 ID 无效，无法保存文件')
    return
  }

  saving.value = true
  try {
    await updateOpenApiCode(apiId.value, {
      code: getEditorCode(),
      runtime: form.value.runtime,
      runtime_profile: String(form.value.runtime_profile || '').trim(),
      file: selectedFile.value,
      entry: selectedFile.value
    })
    form.value.entry = selectedFile.value
    ElMessage.success('接口文件已保存')
  } catch (error) {
    ElMessage.error('保存接口文件失败: ' + errorMessage(error))
  } finally {
    saving.value = false
  }
}

function getEditorCode() {
  return editorView ? editorView.state.doc.toString() : ''
}

function errorMessage(error) {
  return error?.response?.data?.msg || error?.response?.data?.error || error?.response?.data?.message || error?.message || '未知错误'
}

function normalizeOpenPath(path) {
  return String(path || '').replace(/\\/g, '/').replace(/^\/api\/open\//, '').replace(/^\/+|\/+$/g, '').trim()
}

function normalizeRuntime(runtime) {
  return runtime === 'python' ? 'python' : 'nodejs'
}

function codeFileName(path, runtime) {
  const normalized = normalizeOpenPath(path) || 'handler'
  return `${normalized}.${normalizeRuntime(runtime) === 'python' ? 'py' : 'js'}`
}

function languageFor(path) {
  return path.endsWith('.py') ? python() : javascript()
}

function handleNodeClick(node) {
  if (node.type === 'file') return
}

function goBack() {
  router.push('/open-apis')
}

function destroyEditor() {
  if (editorView) {
    editorView.destroy()
    editorView = null
  }
}

onMounted(async () => {
  await loadRuntimeProfiles()
  await loadDetail()
})
onBeforeUnmount(destroyEditor)
</script>

<style scoped>
.open-api-editor-page {
  width: 100%;
  height: 100%;
  min-height: 0;
  overflow: hidden;
}

.editor-card {
  height: 100%;
  max-height: 100%;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.editor-card :deep(.el-card__body) {
  flex: 1;
  min-height: 0;
  padding: 0;
}

.card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.header-left,
.header-actions {
  display: flex;
  align-items: center;
  gap: 12px;
}

.title {
  font-size: 16px;
  font-weight: 600;
}

.subtitle {
  margin-top: 4px;
  color: var(--text-tertiary);
  font-size: 12px;
}

.editor-layout {
  height: 100%;
  min-height: 0;
  display: grid;
  grid-template-columns: 280px 1fr;
}

.file-panel {
  min-width: 0;
  overflow: auto;
  padding: 14px;
  border-right: 1px solid var(--border-default);
  background: var(--bg-base);
}

.file-panel-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 12px;
}

.file-panel-title {
  font-weight: 600;
}

.runtime-controls {
  display: grid;
  gap: 8px;
  margin-bottom: 12px;
}

.profile-select {
  width: 100%;
}

.tree-node {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.tree-node.muted {
  color: var(--text-tertiary);
}

.file-tip {
  margin-top: 14px;
}

.editor-main {
  min-width: 0;
  min-height: 0;
  overflow: hidden;
  padding: 14px;
  display: grid;
}

.code-panel {
  min-height: 0;
  display: grid;
  grid-template-rows: auto 1fr;
  gap: 8px;
}

.code-panel-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  color: var(--text-secondary);
  font-size: 13px;
}

.file-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-family: var(--font-mono);
  color: var(--text-primary);
}

.code-editor-container {
  height: 100%;
  border: 1px solid var(--border-default);
  border-radius: var(--radius-sm);
  overflow: hidden;
}

.code-editor-container :deep(.cm-editor) {
  height: 100%;
  font-size: 14px;
}

.code-editor-container :deep(.cm-scroller) {
  overflow: auto;
}

@media (max-width: 768px) {
  .open-api-editor-page,
  .editor-card {
    height: 100%;
  }

  .card-header {
    align-items: flex-start;
    flex-direction: column;
    gap: 10px;
  }

  .header-left,
  .header-actions {
    width: 100%;
    flex-wrap: wrap;
  }

  .header-actions .el-button {
    flex: 1 1 auto;
    margin-left: 0;
  }

  .subtitle,
  .file-panel :deep(.el-tree),
  .file-tip {
    display: none;
  }

  .editor-layout {
    grid-template-columns: 1fr;
    grid-template-rows: auto minmax(0, 1fr);
  }

  .file-panel {
    padding: 12px;
    border-right: none;
    border-bottom: 1px solid var(--border-default);
  }

  .file-panel-header {
    margin-bottom: 8px;
  }

  .runtime-controls {
    grid-template-columns: auto minmax(0, 1fr);
    align-items: center;
    margin-bottom: 0;
  }

  .editor-main {
    padding: 12px;
  }
}
</style>
