<template>
  <div class="std-pagination">
    <el-pagination
      :current-page="currentPage"
      :page-size="pageSize"
      :total="total"
      :page-sizes="pageSizes || undefined"
      :layout="resolvedLayout"
      :pager-count="isMobile ? 5 : undefined"
      :size="isMobile ? 'small' : 'default'"
      background
      @update:current-page="val => emit('update:currentPage', val)"
      @update:page-size="val => emit('update:pageSize', val)"
      @current-change="val => emit('current-change', val)"
      @size-change="val => emit('size-change', val)"
    />
    <el-button
      v-if="isMobile"
      class="jump-toggle"
      text
      size="small"
      :aria-expanded="jumpOpen"
      @click="jumpOpen = !jumpOpen"
    >
      {{ jumpOpen ? '页码' : '跳页' }}
    </el-button>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, ref } from 'vue'

const props = defineProps({
  currentPage: { type: Number, default: 1 },
  pageSize: { type: Number, default: 20 },
  total: { type: Number, required: true },
  pageSizes: { type: Array, default: null },
  layout: { type: String, default: '' }
})

const emit = defineEmits(['update:currentPage', 'update:pageSize', 'current-change', 'size-change'])

// 手机宽度放不下完整分页：只保留前后翻页和页码，跳页按需展开
const jumpOpen = ref(false)
const mobileQuery = window.matchMedia('(max-width: 768px)')
const isMobile = ref(mobileQuery.matches)
const syncMobile = (event) => {
  isMobile.value = event.matches
  if (!event.matches) jumpOpen.value = false
}
mobileQuery.addEventListener('change', syncMobile)
onBeforeUnmount(() => mobileQuery.removeEventListener('change', syncMobile))

const resolvedLayout = computed(() => {
  if (isMobile.value) {
    return jumpOpen.value ? 'prev, jumper, next' : 'prev, pager, next'
  }
  if (props.layout) return props.layout
  return props.pageSizes && props.pageSizes.length
    ? 'total, sizes, prev, pager, next, jumper'
    : 'total, prev, pager, next, jumper'
})
</script>

<style scoped>
.std-pagination {
  flex-shrink: 0;
  padding-top: 12px;
  display: flex;
  justify-content: center;
  align-items: center;
  border-top: 1px solid var(--border-subtle);
}

.std-pagination :deep(.el-pagination) {
  max-width: 100%;
}

.jump-toggle {
  margin-left: 8px;
  flex-shrink: 0;
  color: var(--text-secondary);
}

@media (max-width: 768px) {
  .std-pagination {
    justify-content: space-between;
  }
}
</style>
