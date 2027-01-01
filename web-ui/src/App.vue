<template>
  <el-config-provider :locale="zhCn">
    <router-view />
  </el-config-provider>
  <div v-if="isDemoMode" class="demo-banner">
    <span class="demo-banner-full">AllBot 在线演示 · 使用浏览器模拟数据，刷新后恢复初始状态</span>
    <span class="demo-banner-short">在线演示 · 模拟数据</span>
  </div>
</template>

<script setup>
import zhCn from 'element-plus/es/locale/lang/zh-cn'
import { isDemoMode } from '@/demo/mockApi'
</script>

<style>
.demo-banner {
  position: fixed;
  right: 18px;
  bottom: 18px;
  z-index: 3000;
  max-width: calc(100vw - 36px);
  padding: 6px 10px;
  border: 1px solid var(--brand-200);
  border-radius: var(--radius-md);
  background: var(--brand-50);
  color: var(--brand-700);
  font-size: 12px;
  line-height: 1.4;
  pointer-events: none;
}
.demo-banner-short {
  display: none;
}

@media (max-width: 768px) {
  /* 手机底部是底栏和聊天输入区，横幅改到页头下方居中，避免遮住操作区 */
  .demo-banner {
    top: calc(var(--header-height-mobile) + 6px);
    right: auto;
    bottom: auto;
    left: 50%;
    max-width: calc(100vw - 20px);
    transform: translateX(-50%);
    white-space: nowrap;
  }
  .demo-banner-full {
    display: none;
  }
  .demo-banner-short {
    display: inline;
  }
}
</style>

<style>
* {
  margin: 0;
  padding: 0;
  box-sizing: border-box;
}

body {
  font-family: var(--font-body);
  color: var(--text-primary);
  line-break: strict;
  -webkit-font-smoothing: antialiased;
  -moz-osx-font-smoothing: grayscale;
}

/* ---- 统一状态点：配合短文字使用（运行中／已停止／异常） ---- */
.status-dot {
  display: inline-block;
  flex-shrink: 0;
  width: 8px;
  height: 8px;
  border-radius: var(--radius-full);
  background: var(--text-tertiary);
}
.status-dot.is-success {
  background: var(--color-success);
}
.status-dot.is-warning {
  background: var(--color-warning);
}
.status-dot.is-danger {
  background: var(--color-danger);
}
.status-dot.is-primary {
  background: var(--brand-600);
}

h1, h2, h3, h4, h5, h6 {
  font-family: var(--font-heading);
}

code, pre, .mono-text {
  font-family: var(--font-mono);
}

html,
body {
  width: 100%;
  height: 100%;
  overflow: hidden;
}

#app {
  width: 100%;
  height: 100vh;
}

/* ---- Scrollbar Polish ---- */
::-webkit-scrollbar {
  width: 6px;
  height: 6px;
}
::-webkit-scrollbar-track {
  background: transparent;
}
::-webkit-scrollbar-thumb {
  background: var(--border-strong);
  border-radius: var(--radius-full);
}
::-webkit-scrollbar-thumb:hover {
  background: var(--text-tertiary);
}

@media (max-width: 768px) {
  #app {
    height: 100dvh;
  }

  .el-dialog {
    width: calc(100vw - 24px) !important;
    max-width: calc(100vw - 24px);
    margin-top: 8vh !important;
  }

  .el-dialog__body {
    max-height: 68vh;
    overflow: auto;
  }

  .el-pagination {
    flex-wrap: nowrap;
    min-width: max-content;
  }

  .el-table {
    font-size: 12px;
  }

  .el-card__header {
    padding: 14px;
  }

  .el-card__body {
    padding: 14px;
  }
}
</style>
