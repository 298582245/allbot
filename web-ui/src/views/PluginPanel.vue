<template>
  <div class="plugin-panel-page">
    <el-card v-if="panel" class="panel-card" shadow="never">
      <template #header>
        <div class="panel-header">
          <div>
            <div class="panel-title">{{ panel.title }}</div>
            <div class="panel-subtitle">插件 ID：{{ panel.plugin_id }}</div>
          </div>
          <div class="panel-header-actions">
            <el-button size="small" @click="reloadPanel">刷新</el-button>
            <el-button size="small" @click="$router.push('/plugin-panels')">返回面板列表</el-button>
          </div>
        </div>
      </template>
      <iframe :key="iframeKey" class="plugin-frame" :src="iframeSrc" :title="panel.title"></iframe>
    </el-card>
    <el-empty v-else description="插件面板不存在或未启用，可返回面板列表重新选择">
      <el-button type="primary" @click="$router.push('/plugin-panels')">返回面板列表</el-button>
    </el-empty>
  </div>
</template>

<script setup>
import { computed, ref } from 'vue'
import { useRoute } from 'vue-router'
import { usePluginWebPanelsStore } from '@/stores/pluginWebPanels'

const route = useRoute()
const panelsStore = usePluginWebPanelsStore()
const iframeKey = ref(0)
const refreshToken = ref(Date.now())

panelsStore.loadPanels()

const panel = computed(() => panelsStore.findPanel(route.params.pluginId))
const iframeSrc = computed(() => {
  const entryURL = panel.value?.entry_url || ''
  if (!entryURL) return ''
  const suffixIndex = entryURL.search(/[?#]/)
  const path = suffixIndex === -1 ? entryURL : entryURL.slice(0, suffixIndex)
  const directory = path.slice(0, path.lastIndexOf('/') + 1)
  return `${directory}__allbot_refresh__/${refreshToken.value}/`
})

function reloadPanel() {
  iframeKey.value += 1
  refreshToken.value = Math.max(refreshToken.value + 1, Date.now())
}
</script>

<style scoped>
.plugin-panel-page {
  height: 100%;
  min-height: calc(100vh - 140px);
}

.panel-card {
  height: 100%;
  min-height: calc(100vh - 140px);
  display: flex;
  flex-direction: column;
}

.panel-card :deep(.el-card__body) {
  flex: 1;
  min-height: 0;
  padding: 0;
}

.panel-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
}

.panel-header-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.panel-title {
  font-weight: 600;
  color: var(--text-primary);
}

.panel-subtitle {
  margin-top: 4px;
  font-size: 12px;
  color: var(--text-tertiary);
}

.plugin-frame {
  display: block;
  width: 100%;
  height: calc(100vh - 220px);
  min-height: 520px;
  border: 0;
  background: #fff;
}

@media (max-width: 768px) {
  .plugin-panel-page,
  .panel-card {
    min-height: calc(100dvh - 140px);
  }

  .plugin-frame {
    height: calc(100dvh - 210px);
    min-height: 420px;
  }
}
</style>
