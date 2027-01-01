<template>
  <div class="keyword-replies page-shell">
    <el-card class="page-card">
      <template #header>
        <div class="page-header">
          <div>
            <div class="title-row">
              <span class="title">关键字回复</span>
              <el-button class="mobile-info-button" type="primary" link aria-label="查看关键字回复说明" @click="showPageDescription">
                <el-icon><InfoFilled /></el-icon>
              </el-button>
            </div>
            <div class="subtitle">{{ pageDescription }}</div>
          </div>
          <div class="header-actions">
            <el-input v-model="searchKeyword" class="header-search" clearable placeholder="搜索关键字、回复内容、备注或类型" />
            <el-button type="primary" @click="openDialog()">新增回复</el-button>
          </div>
        </div>
      </template>

      <div class="table-area desktop-keyword-table">
        <el-table :data="pagedItems" border stripe height="100%">
          <el-table-column label="ID" width="90">
            <template #default="{ row }">
              <span class="id-with-pin"><span class="pin-id">{{ row.id }}</span><svg v-if="row.pinned" class="pin-icon" viewBox="0 0 24 24" width="14" height="14"><path d="M16 9V4l1-1V2H7v1l1 1v5l-2 2v2h5v6l1 1 1-1v-6h5v-2l-2-2z" fill="currentColor"/></svg></span>
            </template>
          </el-table-column>
          <el-table-column label="关键字" min-width="180">
            <template #default="{ row }">
              <div class="keyword">{{ row.keyword }}</div>
              <el-tooltip
                :disabled="!remarkText(row)"
                :content="remarkText(row)"
                placement="top"
              >
                <div class="description">{{ remarkText(row) }}</div>
              </el-tooltip>
            </template>
          </el-table-column>
          <el-table-column label="回复摘要" min-width="220" show-overflow-tooltip>
            <template #default="{ row }"><span class="reply-summary" :class="{ 'is-media': row.reply_type !== 'text' }">{{ replySummary(row) }}</span></template>
          </el-table-column>
          <el-table-column label="匹配" width="100">
            <template #default="{ row }">{{ row.match_type === 'exact' ? '精确' : '正则' }}</template>
          </el-table-column>
          <el-table-column label="类型" width="100">
            <template #default="{ row }">{{ typeName(row.reply_type) }}</template>
          </el-table-column>
          <el-table-column label="权限" width="120">
            <template #default="{ row }">{{ row.admin_only ? '仅管理员' : '所有人' }}</template>
          </el-table-column>
          <el-table-column label="状态" width="150">
            <template #default="{ row }">
              <div class="status-cell">
                <span class="status-dot" :class="{ 'is-success': row.enabled }"></span>
                <span>{{ row.enabled ? '启用' : '停用' }}</span>
                <el-tag v-if="row.builtin" type="info" effect="plain" size="small">内置</el-tag>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="160" fixed="right">
            <template #default="{ row }">
              <el-button size="small" @click="openDialog(row)">编辑</el-button>
              <el-button size="small" plain type="danger" :disabled="row.builtin" @click="deleteItem(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>

      <div class="mobile-keyword-table">
        <el-table :data="pagedItems" border stripe height="100%">
          <el-table-column label="关键字" min-width="280">
            <template #default="{ row }">
              <div class="mobile-table-row-title">{{ row.keyword }}</div>
              <div class="mobile-table-row-desc">{{ row.description || typeName(row.reply_type) }}</div>
              <div class="mobile-reply-summary" :class="{ 'is-media': row.reply_type !== 'text' }">{{ replySummary(row) }}</div>
              <div class="mobile-table-fields">
                <div><span>ID</span><strong class="id-with-pin"><span class="pin-id">{{ row.id }}</span><svg v-if="row.pinned" class="pin-icon" viewBox="0 0 24 24" width="14" height="14"><path d="M16 9V4l1-1V2H7v1l1 1v5l-2 2v2h5v6l1 1 1-1v-6h5v-2l-2-2z" fill="currentColor"/></svg></strong></div>
                <div><span>匹配</span><strong>{{ row.match_type === 'exact' ? '精确' : '正则' }}</strong></div>
                <div><span>类型</span><strong>{{ typeName(row.reply_type) }}</strong></div>
                <div><span>权限</span><strong>{{ row.admin_only ? '仅管理员' : '所有人' }}</strong></div>
                <div class="mobile-table-status">
                  <span>状态</span>
                  <div class="status-cell">
                    <span class="status-dot" :class="{ 'is-success': row.enabled }"></span>
                    <span>{{ row.enabled ? '启用' : '停用' }}</span>
                    <el-tag v-if="row.builtin" type="info" effect="plain" size="small">内置</el-tag>
                  </div>
                </div>
              </div>
              <div class="mobile-table-actions">
                <el-button size="small" @click="openDialog(row)">编辑</el-button>
                <el-button size="small" plain type="danger" :disabled="row.builtin" @click="deleteItem(row)">删除</el-button>
              </div>
            </template>
          </el-table-column>
        </el-table>
        <el-empty v-if="items.length === 0" description="暂无关键字回复" />
        <el-empty v-else-if="filteredItems.length === 0" description="没有匹配的关键字回复" />
      </div>

      <StdPagination
        v-model:current-page="page"
        v-model:page-size="pageSize"
        :total="filteredItems.length"
        :page-sizes="[10, 20, 50, 100]"
      />
    </el-card>

    <el-dialog v-model="dialogVisible" :title="form.id ? '编辑回复' : '新增回复'" width="640px">
      <el-form :model="form" label-width="110px">
        <el-form-item label="关键字">
          <el-input v-model="form.keyword" :disabled="form.builtin" placeholder="例如：^天气.* 或 myid" />
        </el-form-item>
        <el-form-item label="匹配方式">
          <el-radio-group v-model="form.match_type" :disabled="form.builtin">
            <el-radio-button value="regex">正则</el-radio-button>
            <el-radio-button value="exact">精确</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="回复类型">
          <el-radio-group v-model="form.reply_type" :disabled="form.builtin">
            <el-radio-button value="text">文本</el-radio-button>
            <el-radio-button value="image">图片</el-radio-button>
            <el-radio-button value="audio">音频</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="回复内容">
          <el-input v-model="form.content" type="textarea" :rows="4" :disabled="form.builtin" placeholder="文本内容、图片地址或音频文件地址" />
        </el-form-item>
        <el-form-item label="开关">
          <el-switch v-model="form.enabled" />
        </el-form-item>
        <el-form-item label="管理员指令">
          <el-switch v-model="form.admin_only" />
          <span class="hint">启用后只有平台管理员可触发</span>
        </el-form-item>
        <el-form-item label="置顶">
          <el-switch v-model="form.pinned" />
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="form.description" type="textarea" :rows="3" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" @click="saveItem">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
defineOptions({ name: 'KeywordReplies' })
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { InfoFilled } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import request from '@/utils/request'
import StdPagination from '@/components/StdPagination.vue'

const items = ref([])
const searchKeyword = ref('')
const dialogVisible = ref(false)
const page = ref(1)
const pageSize = ref(20)
const form = reactive(emptyForm())
const pageDescription = '支持正则匹配、管理员指令、置顶展示、文本/图片/音频回复。'

const showPageDescription = () => {
  ElMessageBox.alert(pageDescription, '关键字回复说明', {
    confirmButtonText: '知道了',
    type: 'info'
  })
}

const filteredItems = computed(() => {
  const keyword = searchKeyword.value.trim().toLowerCase()
  if (!keyword) return items.value
  return items.value.filter(item => getKeywordReplySearchText(item).includes(keyword))
})

const pagedItems = computed(() => {
  const start = (page.value - 1) * pageSize.value
  return filteredItems.value.slice(start, start + pageSize.value)
})

watch(searchKeyword, () => {
  page.value = 1
})

watch([filteredItems, pageSize], () => {
  const maxPage = Math.max(1, Math.ceil(filteredItems.value.length / pageSize.value))
  if (page.value > maxPage) page.value = maxPage
})

const loadItems = async () => {
  items.value = await request.get('/replies/keywords')
}

const openDialog = (item) => {
  Object.assign(form, emptyForm(), item || {})
  dialogVisible.value = true
}

const saveItem = async () => {
  await request.post('/replies/keywords', form)
  ElMessage.success('已保存')
  dialogVisible.value = false
  await loadItems()
}

const deleteItem = async (item) => {
  await ElMessageBox.confirm(`确定删除「${item.keyword}」吗？`, '提示', { type: 'warning' })
  await request.delete(`/replies/keywords/${item.id}`)
  ElMessage.success('已删除')
  await loadItems()
}

function emptyForm() {
  return {
    id: 0,
    keyword: '',
    match_type: 'regex',
    reply_type: 'text',
    content: '',
    enabled: true,
    admin_only: false,
    pinned: false,
    builtin: false,
    schedule_enabled: false,
    schedule_cron: '',
    description: ''
  }
}

function typeName(type) {
  if (type === 'image') return '图片'
  if (type === 'audio') return '音频'
  if (type === 'builtin') return '内置指令'
  return '文本'
}

function remarkText(item) {
  return item.description || typeName(item.reply_type)
}

function replySummary(item) {
  const content = String(item.content || '').replace(/\s+/g, ' ').trim()
  if (item.reply_type !== 'text') return content ? `${typeName(item.reply_type)}：${content}` : typeName(item.reply_type)
  if (!content) return '（无内容）'
  return content.length > 60 ? `${content.slice(0, 60)}…` : content
}

function getKeywordReplySearchText(item) {
  return [
    item.id,
    item.keyword,
    item.description,
    item.content,
    item.match_type,
    item.match_type === 'exact' ? '精确' : '正则',
    item.reply_type,
    typeName(item.reply_type),
    item.admin_only ? '仅管理员 管理员' : '所有人',
    item.enabled ? '启用' : '禁用',
    item.builtin ? '内置' : '',
    item.pinned ? '置顶' : ''
  ].filter(value => value !== undefined && value !== null).join(' ').toLowerCase()
}

onMounted(loadItems)
</script>

<style scoped>
.page-shell { height: 100%; min-height: 0; }
.page-card { height: 100%; display: flex; flex-direction: column; }
.page-card :deep(.el-card__body) { flex: 1; min-height: 0; display: flex; flex-direction: column; gap: 12px; overflow: hidden; }
.page-header { display: flex; align-items: center; justify-content: space-between; gap: 16px; }
.title-row { display: flex; align-items: center; gap: 6px; }
.title { font-size: 18px; font-weight: 600; }
.mobile-info-button { display: none; padding: 0; font-size: 16px; }
.subtitle { margin-top: 6px; color: var(--text-tertiary); font-size: 13px; line-height: 1.5; }
.header-actions { display: flex; align-items: center; gap: 10px; }
.header-search { width: 280px; }
.table-area { flex: 1; min-height: 0; overflow: hidden; }
.mobile-keyword-table { display: none; }
.keyword { font-weight: 600; }
.id-with-pin { display: inline-flex; align-items: center; gap: 2px; }
.pin-id { min-width: 2em; text-align: right; }
.pin-icon { color: var(--brand-500); flex-shrink: 0; }
.description {
  margin-top: 4px;
  overflow: hidden;
  color: var(--text-tertiary);
  font-size: 12px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.reply-summary { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text-secondary); }
.reply-summary.is-media { color: var(--text-tertiary); }
.status-cell { display: inline-flex; align-items: center; gap: 6px; white-space: nowrap; }

.hint { margin-left: 12px; color: var(--text-tertiary); font-size: 12px; }

@media (max-width: 768px) {
  .page-shell { height: calc(100dvh - 52px - 76px - 24px); overflow: hidden; }
  .page-card { height: 100%; }
  .page-header { align-items: flex-start; flex-direction: column; gap: 10px; }
  .mobile-info-button { display: inline-flex; }
  .subtitle { display: none; }
  .title { font-size: 16px; }
  .header-actions { width: 100%; align-items: center; gap: 8px; }
  .header-search { flex: 1 1 auto; width: auto; }
  .header-actions .el-button { flex-shrink: 0; margin-left: 0; }
  .desktop-keyword-table { display: none; }
  .mobile-keyword-table {
    flex: 1;
    min-height: 0;
    display: block;
    overflow: hidden;
    padding-bottom: 8px;
  }
  .mobile-keyword-table :deep(.el-table__inner-wrapper::before) { display: none; }
  .mobile-keyword-table :deep(.el-table__cell) { padding: 10px 8px; }
  .mobile-table-row-title { font-weight: 600; word-break: break-all; }
  .mobile-table-row-desc { margin-top: 4px; color: var(--text-tertiary); font-size: 12px; word-break: break-all; }
  .mobile-reply-summary { margin-top: 6px; color: var(--text-secondary); font-size: 13px; word-break: break-all; }
  .mobile-reply-summary.is-media { color: var(--text-tertiary); }
  .mobile-table-fields { margin-top: 8px; display: grid; gap: 6px; font-size: 12px; }
  .mobile-table-fields > div { display: flex; justify-content: space-between; gap: 10px; }
  .mobile-table-fields span { color: var(--text-tertiary); flex-shrink: 0; }
  .mobile-table-fields strong { color: var(--text-primary); font-weight: 500; text-align: right; }
  .mobile-table-status { align-items: center; }
  .mobile-table-actions {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 8px;
    margin-top: 10px;
    padding-top: 10px;
    border-top: 1px solid var(--border-subtle);
  }
  .mobile-table-actions .el-button { width: 100%; margin-left: 0; }
  .keyword-replies :deep(.el-dialog) { width: 94vw !important; }
  .keyword-replies :deep(.el-form-item) { display: block; }
  .keyword-replies :deep(.el-form-item__label) { width: 100% !important; justify-content: flex-start; padding: 0 0 6px; }
  .keyword-replies :deep(.el-form-item__content) { margin-left: 0 !important; }
  .mobile-keyword-table::-webkit-scrollbar { display: none; }
}
</style>
