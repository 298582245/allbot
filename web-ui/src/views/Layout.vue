<template>
  <el-container class="layout-container">
    <el-aside :width="collapsed ? '64px' : '220px'" class="sidebar">
      <div class="logo">
        <svg class="logo-icon" viewBox="0 0 32 32" fill="none" xmlns="http://www.w3.org/2000/svg">
          <rect width="32" height="32" rx="8" fill="var(--brand-500)"/>
          <path d="M10 12.5C10 11.1193 11.1193 10 12.5 10H19.5C20.8807 10 22 11.1193 22 12.5V16C22 17.3807 20.8807 18.5 19.5 18.5H17L14 21V18.5H12.5C11.1193 18.5 10 17.3807 10 16V12.5Z" fill="white" fill-opacity="0.9"/>
          <circle cx="14" cy="14.5" r="1.2" fill="var(--brand-600)"/>
          <circle cx="18" cy="14.5" r="1.2" fill="var(--brand-600)"/>
        </svg>
        <div v-show="!collapsed" class="logo-brand">
          <h2>AllBot</h2>
          <el-popover
            v-model:visible="versionPopoverVisible"
            placement="bottom-start"
            trigger="click"
            :width="292"
            popper-class="allbot-version-popper"
          >
            <template #reference>
              <button
                type="button"
                class="version-trigger"
                :class="versionTriggerType"
                :aria-label="`查看当前版本 ${currentVersionText}`"
                aria-haspopup="dialog"
                :aria-expanded="versionPopoverVisible"
              >
                {{ brandVersionText }}
              </button>
            </template>
            <div class="version-card">
              <div class="version-card-header">
                <span>当前版本</span>
                <button
                  type="button"
                  class="version-refresh"
                  :class="{ 'is-loading': checkingUpdate }"
                  :disabled="checkingUpdate || upgradeBusy"
                  aria-label="重新检查更新"
                  @click="loadUpdateInfo"
                >
                  <el-icon><Refresh /></el-icon>
                </button>
              </div>

              <div class="version-current">{{ currentVersionText }}</div>
              <div class="version-latest">
                <span>最新版本</span>
                <strong>{{ latestVersionText }}</strong>
              </div>

              <div v-if="showUpdateNotice" class="version-notice">
                <el-icon><WarningFilled /></el-icon>
                <span>当前有新版本可用！</span>
              </div>
              <div v-if="versionStatusMessage" class="version-state" :class="versionStatusType">
                <el-icon v-if="upgradeBusy || checkingUpdate"><Loading /></el-icon>
                <el-icon v-else-if="versionStatusType === 'is-error'"><WarningFilled /></el-icon>
                <span>{{ versionStatusMessage }}</span>
              </div>

              <el-button
                class="version-upgrade-button"
                type="primary"
                :disabled="!canUpgrade"
                :loading="upgradeBusy"
                @click="handleUpgrade"
              >
                {{ upgradeButtonText }}
              </el-button>
              <button
                type="button"
                class="version-release-link"
                :disabled="!releaseLogUrl"
                @click="openReleaseLog"
              >
                <span>查看更新日志</span>
                <el-icon><TopRight /></el-icon>
              </button>
            </div>
          </el-popover>
        </div>
      </div>

      <el-menu
        ref="menuRef"
        :default-active="sidebarActiveMenu"
        :unique-opened="!collapsed"
        :collapse="collapsed"
        :collapse-transition="false"
        class="sidebar-menu"
        @open="handleMenuOpen"
        @select="handleMenuSelect"
      >
        <el-menu-item index="/dashboard">
          <el-icon><DataAnalysis /></el-icon>
          <span>仪表盘</span>
        </el-menu-item>

        <el-sub-menu index="pluginApis">
          <template #title>
            <el-icon><Grid /></el-icon>
            <span>插件中心</span>
          </template>
          <el-menu-item index="/plugins">
            <el-icon><Cpu /></el-icon>
            <span>插件管理</span>
          </el-menu-item>
          <el-menu-item index="/script-envs">
            <el-icon><Setting /></el-icon>
            <span>脚本变量</span>
          </el-menu-item>
          <el-menu-item index="/script-tasks">
            <el-icon><Document /></el-icon>
            <span>脚本任务</span>
          </el-menu-item>
          <el-menu-item index="/plugin-tasks">
            <el-icon><Cpu /></el-icon>
            <span>插件任务</span>
          </el-menu-item>
          <el-menu-item index="/open-apis">
            <el-icon><Link /></el-icon>
            <span>开放接口</span>
          </el-menu-item>
          <el-menu-item index="/sdk">
            <el-icon><Document /></el-icon>
            <span>SDK管理</span>
          </el-menu-item>
          <el-menu-item index="/plugin-panels">
            <el-icon><Grid /></el-icon>
            <span class="menu-label-with-count">
              插件面板
              <span v-if="pluginWebPanelsStore.panels.length > 0 && !collapsed" class="menu-count-badge">
                {{ pluginWebPanelsStore.panels.length > 99 ? '99+' : pluginWebPanelsStore.panels.length }}
              </span>
            </span>
          </el-menu-item>
        </el-sub-menu>

        <el-sub-menu index="messageTasks">
          <template #title>
            <el-icon><ChatDotRound /></el-icon>
            <span>回复配置</span>
          </template>
          <el-menu-item index="/replies/keywords">
            <el-icon><ChatLineRound /></el-icon>
            <span>关键字回复</span>
          </el-menu-item>
          <el-menu-item index="/scheduled-tasks">
            <el-icon><Timer /></el-icon>
            <span>定时任务</span>
          </el-menu-item>
        </el-sub-menu>

        <el-sub-menu index="dataBackups">
          <template #title>
            <el-icon><Coin /></el-icon>
            <span>数据中心</span>
          </template>
          <el-menu-item index="/data">
            <el-icon><Coin /></el-icon>
            <span>数据管理</span>
          </el-menu-item>
          <el-menu-item index="/statistics">
            <el-icon><DataAnalysis /></el-icon>
            <span>数据统计</span>
          </el-menu-item>
          <el-menu-item index="/images">
            <el-icon><Picture /></el-icon>
            <span>图床管理</span>
          </el-menu-item>
          <el-menu-item index="/backups">
            <el-icon><FolderChecked /></el-icon>
            <span>备份中心</span>
          </el-menu-item>
        </el-sub-menu>

        <el-sub-menu index="platformAuth">
          <template #title>
            <el-icon><Connection /></el-icon>
            <span>平台配置</span>
          </template>
          <el-menu-item index="/adapters">
            <el-icon><Connection /></el-icon>
            <span>平台机器人</span>
          </el-menu-item>
          <el-menu-item index="/adapter-management">
            <el-icon><SetUp /></el-icon>
            <span>适配器管理</span>
          </el-menu-item>
          <el-menu-item index="/chat">
            <el-icon><ChatDotRound /></el-icon>
            <span>网页聊天</span>
          </el-menu-item>
          <el-menu-item index="/permissions">
            <el-icon><Lock /></el-icon>
            <span>权限控制</span>
          </el-menu-item>
          <el-menu-item index="/users">
            <el-icon><User /></el-icon>
            <span>用户管理</span>
          </el-menu-item>
        </el-sub-menu>

        <el-sub-menu index="payments">
          <template #title>
            <el-icon><Money /></el-icon>
            <span>支付管理</span>
          </template>
          <el-menu-item index="/payments/config">
            <el-icon><Setting /></el-icon>
            <span>支付配置</span>
          </el-menu-item>
          <el-menu-item index="/payments/orders">
            <el-icon><Tickets /></el-icon>
            <span>订单管理</span>
          </el-menu-item>
        </el-sub-menu>

        <el-sub-menu index="operations">
          <template #title>
            <el-icon><Setting /></el-icon>
            <span>系统配置</span>
          </template>
          <el-menu-item index="/runtime-profiles">
            <el-icon><Setting /></el-icon>
            <span>运行环境</span>
          </el-menu-item>
          <el-menu-item index="/dependencies">
            <el-icon><Box /></el-icon>
            <span>依赖管理</span>
          </el-menu-item>
          <el-menu-item index="/logs">
            <el-icon><Document /></el-icon>
            <span>系统日志</span>
          </el-menu-item>
          <el-menu-item index="/settings">
            <el-icon><Setting /></el-icon>
            <span>系统设置</span>
          </el-menu-item>
          <el-menu-item index="/developer-apps">
            <el-icon><Key /></el-icon>
            <span>开发者应用</span>
          </el-menu-item>
          <el-menu-item index="/developer-app-logs">
            <el-icon><Document /></el-icon>
            <span>应用日志</span>
          </el-menu-item>
        </el-sub-menu>
      </el-menu>
    </el-aside>

    <el-container>
      <el-header class="header">
        <div class="header-left">
          <el-button class="sidebar-toggle" text @click="collapsed = !collapsed">
            <el-icon><Fold v-if="!collapsed" /><Expand v-else /></el-icon>
          </el-button>
          <h3>{{ currentTitle }}</h3>
        </div>
        <div class="header-right">
          <el-dropdown @command="handleCommand">
            <span class="user-info">
              <el-icon><User /></el-icon>
              {{ authStore.username }}
            </span>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="logout">
                  <el-icon><SwitchButton /></el-icon>
                  退出登录
                </el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </div>
      </el-header>

      <TagsView />

      <el-main class="main-content">
        <router-view v-slot="{ Component }">
          <transition name="page" mode="out-in">
            <keep-alive :include="tabsStore.cachedNames">
              <component :is="Component" :key="`${route.fullPath}:${tabsStore.getRefreshVersion(route.path)}`" />
            </keep-alive>
          </transition>
        </router-view>
      </el-main>
    </el-container>

    <nav class="mobile-tabbar">
      <router-link
        v-for="item in primaryMobileNavItems"
        :key="item.path"
        :to="item.path"
        class="mobile-tabbar-item"
        :class="{ active: activeMenu === item.path }"
      >
        <el-icon><component :is="item.icon" /></el-icon>
        <span>{{ item.title }}</span>
      </router-link>
      <button
        type="button"
        class="mobile-tabbar-item mobile-more-button"
        :class="{ active: isMoreActive }"
        @click="moreDrawerVisible = true"
      >
        <el-icon><Grid /></el-icon>
        <span>更多</span>
      </button>
    </nav>

    <el-drawer
      v-model="moreDrawerVisible"
      direction="btt"
      size="68%"
      class="mobile-more-drawer"
      title="更多功能"
    >
      <div class="mobile-more-groups">
        <section v-for="group in moreMobileNavGroups" :key="group.title" class="mobile-more-group">
          <p class="mobile-more-group-title">{{ group.title }}</p>
          <div class="mobile-more-grid">
            <template v-for="item in group.items" :key="item.path">
              <button
                v-if="item.external"
                type="button"
                class="mobile-more-item"
                @click="openExternalNav(item.path)"
              >
                <el-icon><component :is="item.icon" /></el-icon>
                <span>{{ item.title }}</span>
              </button>
              <router-link
                v-else
                :to="item.path"
                class="mobile-more-item"
                :class="{ active: activeMenu === item.path }"
                @click="moreDrawerVisible = false"
              >
                <el-icon><component :is="item.icon" /></el-icon>
                <span>{{ item.title }}</span>
              </router-link>
            </template>
          </div>
        </section>
      </div>
    </el-drawer>
  </el-container>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { ElMessageBox } from "element-plus";
import {
  DataAnalysis,
  Grid,
  Connection,
  SetUp,
  Document,
  Setting,
  Key,
  User,
  SwitchButton,
  Cpu,
  Coin,
  Box,
  ChatDotRound,
  ChatLineRound,
  Lock,
  Timer,
  Link,
  Money,
  Tickets,
  FolderChecked,
  Picture,
  Fold,
  Expand,
  Loading,
  Refresh,
  TopRight,
  WarningFilled,
} from "@element-plus/icons-vue";
import { getUpdateInfo, getUpdateStatus, startSystemUpgrade } from "@/api";
import { useAuthStore } from "@/stores/auth";
import { useTabsStore } from "@/stores/tabs";
import { usePluginWebPanelsStore } from "@/stores/pluginWebPanels";
import TagsView from "@/components/TagsView.vue";

const route = useRoute();
const router = useRouter();
const authStore = useAuthStore();
const tabsStore = useTabsStore();
const pluginWebPanelsStore = usePluginWebPanelsStore();
const moreDrawerVisible = ref(false);
const menuRef = ref(null);
const collapsed = ref(false);
const versionPopoverVisible = ref(false);
const checkingUpdate = ref(false);
const startingUpgrade = ref(false);
const upgradeStatusLoaded = ref(false);
const upgradePollTimer = ref(null);
let upgradePollGeneration = 0;
let componentUnmounted = false;
const updateInfo = reactive(createEmptyUpdateInfo());
const upgradeState = reactive(createEmptyUpgradeState());

tabsStore.initAffixTabs();
pluginWebPanelsStore.loadPanels();
watch(
  () => route.path,
  () => {
    if (route.meta.title) {
      tabsStore.addTab({
        path: route.path,
        title: route.meta.title,
        name: route.name,
      });
    }
  },
  { immediate: true }
);
const submenuKeys = [
  "pluginApis",
  "messageTasks",
  "dataBackups",
  "platformAuth",
  "payments",
  "operations",
];
const topLevelMenuIndexes = ["/dashboard"];
const activeMenu = computed(() => {
  if (route.path.startsWith("/open-apis")) return "/open-apis";
  if (route.path.startsWith("/plugin-panels")) return "/plugin-panels";
  if (route.path === "/payments") return "/payments/config";
  return route.path;
});
const pluginPanelNavItems = computed(() =>
  pluginWebPanelsStore.panels.map((panel) => ({
    ...panel,
    path: `/plugin-panels/${encodeURIComponent(panel.plugin_id)}`,
    icon: Grid,
  }))
);
const sidebarActiveMenu = computed(() => activeMenu.value);
const currentTitle = computed(() => {
  if (route.name === "PluginPanel") {
    return pluginPanelNavItems.value.find((item) => item.plugin_id === route.params.pluginId)?.title || "插件面板";
  }
  return route.meta.title || "AllBot";
});
const systemVersionInfo = computed(() => {
  const current = objectValue(updateInfo.current);
  const latest = objectValue(updateInfo.latest);
  const release = objectValue(updateInfo.release);
  return {
    currentVersion: firstText(
      updateInfo.displayVersion,
      updateInfo.display_version,
      updateInfo.version,
      updateInfo.currentVersion,
      updateInfo.current_version,
      current.displayVersion,
      current.display_version,
      current.version
    ),
    latestVersion: firstText(
      updateInfo.latestVersion,
      updateInfo.latest_version,
      latest.version,
      latest.tagName,
      latest.tag_name,
      release.version
    ),
    hasUpdate: Boolean(firstDefined(updateInfo.hasUpdate, updateInfo.has_update)),
    upgradeSupported: Boolean(firstDefined(updateInfo.upgradeSupported, updateInfo.upgrade_supported)),
    upgradeMessage: firstText(updateInfo.upgradeMessage, updateInfo.upgrade_message, updateInfo.message),
    releaseUrl: firstText(
      updateInfo.releaseUrl,
      updateInfo.release_url,
      updateInfo.url,
      updateInfo.htmlUrl,
      updateInfo.html_url,
      latest.url,
      latest.htmlUrl,
      latest.html_url,
      release.url,
      release.htmlUrl,
      release.html_url
    ),
  };
});
const upgradeInProgress = computed(
  () => upgradeState.status === "downloading" || upgradeState.status === "restarting"
);
const upgradeBusy = computed(() => startingUpgrade.value || upgradeInProgress.value);
const currentVersionText = computed(() => {
  if (systemVersionInfo.value.currentVersion) return systemVersionInfo.value.currentVersion;
  return updateInfo.loaded ? "未知版本" : "获取中…";
});
const brandVersionText = computed(() => {
  const version = systemVersionInfo.value.currentVersion;
  if (!version) return updateInfo.loaded ? "v--" : "···";
  return version.replace(/^allbot[\s_-]*/i, "");
});
const versionTriggerType = computed(() => {
  if (!updateInfo.loaded || updateInfo.error) return "is-pending";
  return systemVersionInfo.value.hasUpdate ? "has-update" : "is-latest";
});
const latestVersionText = computed(() => {
  if (systemVersionInfo.value.latestVersion) return systemVersionInfo.value.latestVersion;
  return updateInfo.loaded ? "暂未获取" : "检查中…";
});
const showUpdateNotice = computed(
  () => updateInfo.loaded && !updateInfo.error && systemVersionInfo.value.hasUpdate
);
const canUpgrade = computed(
  () =>
    showUpdateNotice.value &&
    systemVersionInfo.value.upgradeSupported &&
    upgradeStatusLoaded.value &&
    !checkingUpdate.value &&
    !upgradeBusy.value
);
const versionStatusMessage = computed(() => {
  if (startingUpgrade.value) return "正在启动升级任务…";
  if (upgradeState.status === "downloading") return upgradeState.message || "正在下载升级包，请稍候";
  if (upgradeState.status === "restarting") return upgradeState.message || "正在重启并应用更新，请稍后刷新页面";
  if (upgradeState.status === "failed") return upgradeState.error || upgradeState.message || "升级失败";
  if (checkingUpdate.value) return "正在检查更新…";
  if (updateInfo.error) return updateInfo.error;
  if (showUpdateNotice.value && !systemVersionInfo.value.upgradeSupported) {
    return systemVersionInfo.value.upgradeMessage || "当前环境暂不支持在线升级";
  }
  return "";
});
const versionStatusType = computed(() => {
  if (upgradeState.status === "failed" || updateInfo.error) return "is-error";
  if (upgradeBusy.value || checkingUpdate.value) return "is-progress";
  return "is-warning";
});
const upgradeButtonText = computed(() => {
  if (startingUpgrade.value) return "正在启动…";
  if (upgradeState.status === "downloading") return "正在下载…";
  if (upgradeState.status === "restarting") return "正在重启…";
  if (checkingUpdate.value || !updateInfo.loaded || !upgradeStatusLoaded.value) return "正在检查";
  if (updateInfo.error) return "检查失败";
  if (!systemVersionInfo.value.hasUpdate) return "已是最新";
  if (!systemVersionInfo.value.upgradeSupported) return "不支持在线升级";
  return "立即更新！";
});
const releaseLogUrl = computed(() => {
  const releaseUrl = normalizeExternalUrl(systemVersionInfo.value.releaseUrl);
  if (releaseUrl) return releaseUrl;
  if (!systemVersionInfo.value.latestVersion) return "";
  return `https://github.com/298582245/allbot/releases/${encodeURIComponent(systemVersionInfo.value.latestVersion)}`;
});
const primaryMobileNavItems = [
  { path: "/dashboard", title: "仪表盘", icon: DataAnalysis },
  { path: "/plugins", title: "插件", icon: Cpu },
  { path: "/adapters", title: "平台", icon: Connection },
  { path: "/settings", title: "设置", icon: Setting },
];
// 手机「更多」：与桌面侧栏同顺序、按业务分组，入口与桌面保持一致
const moreMobileNavGroups = [
  {
    title: "插件中心",
    items: [
      { path: "/script-envs", title: "脚本变量", icon: Setting },
      { path: "/script-tasks", title: "脚本任务", icon: Document },
      { path: "/plugin-tasks", title: "插件任务", icon: Cpu },
      { path: "/open-apis", title: "开放接口", icon: Link },
      { path: "/sdk", title: "SDK管理", icon: Document },
      { path: "/plugin-panels", title: "插件面板", icon: Grid },
    ],
  },
  {
    title: "回复配置",
    items: [
      { path: "/replies/keywords", title: "关键字回复", icon: ChatLineRound },
      { path: "/scheduled-tasks", title: "定时任务", icon: Timer },
    ],
  },
  {
    title: "数据中心",
    items: [
      { path: "/data", title: "数据管理", icon: Coin },
      { path: "/statistics", title: "数据统计", icon: DataAnalysis },
      { path: "/images", title: "图床管理", icon: Picture },
      { path: "/backups", title: "备份中心", icon: FolderChecked },
    ],
  },
  {
    title: "平台配置",
    items: [
      { path: "/adapter-management", title: "适配器管理", icon: SetUp },
      { path: "/chat", title: "网页聊天", icon: ChatDotRound, external: true },
      { path: "/permissions", title: "权限控制", icon: Lock },
      { path: "/users", title: "用户管理", icon: User },
    ],
  },
  {
    title: "支付管理",
    items: [
      { path: "/payments/config", title: "支付配置", icon: Money },
      { path: "/payments/orders", title: "订单管理", icon: Tickets },
    ],
  },
  {
    title: "系统配置",
    items: [
      { path: "/runtime-profiles", title: "运行环境", icon: Setting },
      { path: "/dependencies", title: "依赖管理", icon: Box },
      { path: "/logs", title: "系统日志", icon: Document },
      { path: "/developer-apps", title: "开发者应用", icon: Key },
      { path: "/developer-app-logs", title: "应用日志", icon: Document },
    ],
  },
];
const moreMobileNavItems = computed(() =>
  moreMobileNavGroups.flatMap((group) => group.items)
);
const isMoreActive = computed(() =>
  moreMobileNavItems.value.some((item) => activeMenu.value === item.path)
);

const openExternalNav = (path) => {
  moreDrawerVisible.value = false;
  window.open(router.resolve({ path }).href, "_blank", "noopener");
};

const handleMenuOpen = (index) => {
  submenuKeys
    .filter((key) => key !== index)
    .forEach((key) => menuRef.value?.close(key));
};

const handleMenuSelect = (index) => {
  if (index === "/chat") {
    window.open(router.resolve({ path: "/chat" }).href, "_blank", "noopener");
    return;
  }
  if (topLevelMenuIndexes.includes(index)) {
    submenuKeys.forEach((key) => menuRef.value?.close(key));
  }
  if (index.startsWith("/") && index !== route.path) {
    router.push(index);
  }
};

const loadUpdateInfo = async () => {
  if (checkingUpdate.value) return;
  checkingUpdate.value = true;
  try {
    const data = await getUpdateInfo();
    if (componentUnmounted) return;
    Object.assign(updateInfo, createEmptyUpdateInfo(), normalizeObject(data), { loaded: true });
  } catch (error) {
    if (componentUnmounted) return;
    Object.assign(updateInfo, createEmptyUpdateInfo(), {
      loaded: true,
      error: error?.response?.data?.msg || error?.response?.data?.error || error?.response?.data?.message || error?.message || "检查更新失败",
    });
  } finally {
    if (!componentUnmounted) checkingUpdate.value = false;
  }
};

const loadUpgradeStatus = async () => {
  try {
    const data = await getUpdateStatus();
    if (componentUnmounted) return "";
    Object.assign(upgradeState, createEmptyUpgradeState(), normalizeObject(data));
  } catch (error) {
    if (componentUnmounted) return "";
    Object.assign(upgradeState, createEmptyUpgradeState(), {
      status: "failed",
      message: "获取升级状态失败",
      error: error?.response?.data?.msg || error?.response?.data?.error || error?.response?.data?.message || error?.message || "获取升级状态失败",
    });
  }
  upgradeStatusLoaded.value = true;
  return upgradeState.status;
};

const stopUpgradePolling = () => {
  upgradePollGeneration += 1;
  if (!upgradePollTimer.value) return;
  window.clearTimeout(upgradePollTimer.value);
  upgradePollTimer.value = null;
};

const startUpgradePolling = () => {
  stopUpgradePolling();
  const generation = upgradePollGeneration;
  const poll = async () => {
    if (componentUnmounted || generation !== upgradePollGeneration) return;
    try {
      const status = await loadUpgradeStatus();
      if (generation !== upgradePollGeneration) return;
      if (status !== "downloading" && status !== "restarting") {
        stopUpgradePolling();
        return;
      }
      upgradePollTimer.value = window.setTimeout(poll, 1500);
    } catch (error) {
      if (componentUnmounted || generation !== upgradePollGeneration) return;
      Object.assign(upgradeState, createEmptyUpgradeState(), {
        status: "failed",
        message: "获取升级状态失败",
        error: error?.response?.data?.msg || error?.response?.data?.error || error?.response?.data?.message || error?.message || "获取升级状态失败",
      });
      upgradeStatusLoaded.value = true;
      stopUpgradePolling();
    }
  };
  upgradePollTimer.value = window.setTimeout(poll, 1500);
};

const handleUpgrade = async () => {
  if (!canUpgrade.value) return;
  try {
    await ElMessageBox.confirm("升级会下载新版程序并自动重启 AllBot，确定继续吗？", "确认升级", {
      confirmButtonText: "开始升级",
      cancelButtonText: "取消",
      type: "warning",
    });
  } catch (action) {
    if (action === "cancel" || action === "close") return;
    throw action;
  }

  startingUpgrade.value = true;
  try {
    const data = await startSystemUpgrade();
    if (componentUnmounted) return;
    Object.assign(upgradeState, createEmptyUpgradeState(), normalizeObject(data));
    startUpgradePolling();
  } catch (error) {
    if (componentUnmounted) return;
    Object.assign(upgradeState, createEmptyUpgradeState(), {
      status: "failed",
      message: "启动升级失败",
      error: error?.response?.data?.msg || error?.response?.data?.error || error?.response?.data?.message || error?.message || "启动升级失败",
    });
  } finally {
    if (!componentUnmounted) startingUpgrade.value = false;
  }
};

const openReleaseLog = () => {
  if (!releaseLogUrl.value) return;
  window.open(releaseLogUrl.value, "_blank", "noopener,noreferrer");
};

const handleCommand = async (command) => {
  if (command === "logout") {
    await ElMessageBox.confirm("确定要退出登录吗？", "提示", {
      confirmButtonText: "确定",
      cancelButtonText: "取消",
      type: "warning",
    });
    await authStore.logout();
  }
};

watch(collapsed, (value) => {
  if (value) versionPopoverVisible.value = false;
});

onMounted(async () => {
  const [, statusResult] = await Promise.allSettled([loadUpdateInfo(), loadUpgradeStatus()]);
  if (statusResult.status === "fulfilled" && upgradeInProgress.value) {
    startUpgradePolling();
  }
});
onBeforeUnmount(() => {
  componentUnmounted = true;
  stopUpgradePolling();
});

function createEmptyUpdateInfo() {
  return {
    loaded: false,
    error: "",
    version: "",
    displayVersion: "",
    display_version: "",
    currentVersion: "",
    current_version: "",
    latestVersion: "",
    latest_version: "",
    hasUpdate: false,
    has_update: false,
    upgradeSupported: false,
    upgrade_supported: false,
    upgradeMessage: "",
    upgrade_message: "",
    releaseUrl: "",
    release_url: "",
    url: "",
    htmlUrl: "",
    html_url: "",
    current: null,
    latest: null,
    release: null,
  };
}

function createEmptyUpgradeState() {
  return {
    status: "idle",
    message: "",
    error: "",
    version: "",
    assetName: "",
    downloadedAt: "",
  };
}

function normalizeObject(value) {
  return value && typeof value === "object" ? value : {};
}

function objectValue(value) {
  return normalizeObject(value);
}

function firstDefined(...items) {
  return items.find((item) => item !== undefined && item !== null);
}

function firstText(...items) {
  const value = firstDefined(...items);
  return value === undefined ? "" : String(value).trim();
}

function normalizeExternalUrl(value) {
  try {
    const url = new URL(String(value || "").trim());
    return url.protocol === "https:" || url.protocol === "http:" ? url.href : "";
  } catch {
    return "";
  }
}
</script>

<style scoped>
.layout-container {
  height: 100vh;
  overflow: hidden;
  min-height: 0;
}
.sidebar {
  background: var(--bg-sidebar-gradient);
  color: var(--text-on-dark);
  border-right: 1px solid var(--border-on-dark);
  transition: width 0.3s ease;
  overflow-x: hidden;
}
.logo {
  height: 60px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  border-bottom: 1px solid var(--border-on-dark);
}
.logo-icon {
  width: 28px;
  height: 28px;
  flex-shrink: 0;
}
.logo-brand {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  height: 36px;
}
.logo h2 {
  flex-shrink: 0;
  margin: 0;
  color: var(--text-on-dark);
  font-family: var(--font-heading);
  font-size: 18px;
  font-weight: 700;
  letter-spacing: -0.01em;
}
.version-trigger {
  flex-shrink: 0;
  padding: 2px 7px;
  color: var(--text-secondary);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-full);
  background: var(--bg-surface-hover);
  font: 600 10px/16px var(--font-mono);
  white-space: nowrap;
  cursor: pointer;
  transition: filter var(--transition-fast), box-shadow var(--transition-fast);
}
.version-trigger.is-latest {
  color: #15803d;
  border-color: rgba(34, 197, 94, 0.28);
  background: var(--color-success-light);
}
.version-trigger.has-update {
  color: #b45309;
  border-color: rgba(245, 158, 11, 0.32);
  background: var(--color-warning-light);
}
.version-trigger:hover {
  filter: saturate(1.18) brightness(0.97);
  box-shadow: var(--shadow-xs);
}
.version-trigger:focus-visible {
  outline: 2px solid var(--brand-300);
  outline-offset: 2px;
}
.sidebar-menu {
  border: none;
  background: transparent;
}
.sidebar-menu :deep(.el-menu),
.sidebar-menu :deep(.el-sub-menu .el-menu) {
  background: transparent;
}
.sidebar-menu :deep(.el-menu-item),
.sidebar-menu :deep(.el-sub-menu__title) {
  color: var(--text-on-dark-muted);
  background: transparent;
  transition: color var(--transition-normal), background-color var(--transition-normal);
  position: relative;
}
.sidebar-menu :deep(.el-menu-item:hover),
.sidebar-menu :deep(.el-sub-menu__title:hover) {
  color: var(--text-on-dark);
  background: var(--bg-sidebar-hover);
}
.sidebar-menu :deep(.el-menu-item.is-active) {
  color: var(--brand-700);
  background: var(--brand-50);
  font-weight: 600;
}
.sidebar-menu :deep(.el-menu-item.is-active)::before {
  content: '';
  position: absolute;
  left: 0;
  top: 50%;
  transform: translateY(-50%);
  width: 3px;
  height: 60%;
  background: var(--brand-600);
  border-radius: 0 3px 3px 0;
}
.menu-label-with-count {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}
.menu-count-badge {
  min-width: 18px;
  height: 18px;
  padding: 0 5px;
  border-radius: 999px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 11px;
  line-height: 18px;
  color: var(--text-secondary);
  background: var(--bg-surface-hover);
  font-variant-numeric: tabular-nums;
}
.sidebar-menu :deep(.el-menu-item.is-active) .menu-count-badge {
  color: var(--brand-700);
  background: var(--brand-100);
}
.sidebar-menu :deep(.el-sub-menu.is-opened > .el-sub-menu__title),
.sidebar-menu :deep(.el-sub-menu.is-active > .el-sub-menu__title) {
  color: var(--text-on-dark);
  background: var(--bg-sidebar-submenu);
}
.header {
  background: var(--bg-surface);
  border-bottom: 1px solid var(--border-subtle);
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 20px;
}
.header-left {
  display: flex;
  align-items: center;
  gap: 8px;
}
.header-left h3 {
  margin: 0;
  font-size: 18px;
  font-weight: 700;
  font-family: var(--font-heading);
  color: var(--text-primary);
}
.sidebar-toggle {
  padding: 8px;
  font-size: 18px;
  color: var(--text-secondary);
  flex-shrink: 0;
}
.sidebar-toggle:hover {
  color: var(--brand-600);
  background: var(--bg-surface-hover);
}
.header-right {
  display: flex;
  align-items: center;
}
.user-info {
  display: flex;
  align-items: center;
  gap: 8px;
  cursor: pointer;
  padding: 8px 12px;
  border-radius: var(--radius-md);
  transition: background var(--transition-normal);
  color: var(--text-secondary);
}
.user-info:hover {
  background: var(--bg-surface-hover);
}
.main-content {
  background: var(--bg-base);
  padding: 20px 20px 36px;
  overflow-x: hidden;
  overflow-y: auto;
  min-height: 0;
}
.mobile-tabbar {
  display: none;
}

@media (max-width: 768px) {
  .layout-container {
    height: 100dvh;
  }

  .sidebar {
    display: none;
  }

  .header {
    height: 52px;
    padding: 0 12px;
  }

  .header-left h3 {
    font-size: 16px;
  }

  .sidebar-toggle {
    display: none;
  }

  .user-info {
    padding: 6px 8px;
    font-size: 13px;
  }

  .main-content {
    padding: 12px;
    padding-bottom: 76px;
  }

  .mobile-tabbar {
    position: fixed;
    left: 0;
    right: 0;
    bottom: 0;
    z-index: 2000;
    display: grid;
    grid-template-columns: repeat(5, minmax(0, 1fr));
    gap: 4px;
    padding: 6px 8px calc(6px + env(safe-area-inset-bottom));
    background: var(--bg-sidebar);
    border-top: 1px solid var(--border-on-dark);
    box-shadow: 0 -4px 16px rgba(0, 0, 0, 0.06);
  }

  .mobile-tabbar-item {
    width: 100%;
    min-width: 0;
    height: 52px;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 3px;
    color: var(--text-on-dark-muted);
    text-decoration: none;
    border: none;
    border-radius: var(--radius-md);
    background: transparent;
    font: inherit;
    font-size: 12px;
    transition: color var(--transition-normal), background-color var(--transition-normal);
  }

  .mobile-tabbar-item .el-icon {
    font-size: 18px;
  }

  .mobile-more-button {
    cursor: pointer;
  }

  .mobile-tabbar-item span {
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .mobile-tabbar-item.active {
    color: var(--brand-700);
    background: var(--brand-50);
    font-weight: 600;
  }

  .mobile-more-drawer :deep(.el-drawer) {
    border-radius: var(--radius-lg) var(--radius-lg) 0 0;
  }

  .mobile-more-drawer :deep(.el-drawer__header) {
    margin-bottom: 0;
    padding: 16px 18px 4px;
    font-weight: 600;
  }

  .mobile-more-drawer :deep(.el-drawer__body) {
    padding: 4px 16px calc(18px + env(safe-area-inset-bottom));
  }

  .mobile-more-group + .mobile-more-group {
    margin-top: 14px;
  }

  .mobile-more-group-title {
    margin: 0 0 6px;
    padding: 0 2px;
    color: var(--text-tertiary);
    font-size: 12px;
    line-height: 20px;
  }

  .mobile-more-grid {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }

  .mobile-more-item {
    min-width: 0;
    height: 36px;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 0 12px;
    color: var(--text-primary);
    text-decoration: none;
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    background: var(--bg-surface);
    font: inherit;
    font-size: 13px;
    cursor: pointer;
    transition: color var(--transition-normal), background-color var(--transition-normal), border-color var(--transition-normal);
  }

  .mobile-more-item .el-icon {
    font-size: 16px;
    color: var(--text-secondary);
  }

  .mobile-more-item span {
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .mobile-more-item.active {
    color: var(--brand-700);
    border-color: var(--brand-200);
    background: var(--brand-50);
  }

  .mobile-more-item.active .el-icon {
    color: var(--brand-600);
  }
}
</style>

<style>
.allbot-version-popper.el-popper {
  padding: 0;
  overflow: hidden;
  border: 1px solid var(--border-default);
  border-radius: var(--radius-lg);
  background: var(--bg-surface);
  box-shadow: var(--shadow-lg);
}
.allbot-version-popper .el-popper__arrow::before {
  border-color: var(--border-default);
  background: var(--bg-surface);
}
.version-card {
  padding: 16px;
  color: var(--text-primary);
  font-family: var(--font-body);
}
.version-card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  letter-spacing: 0.04em;
}
.version-refresh {
  width: 28px;
  height: 28px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  color: var(--text-secondary);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-sm);
  background: var(--bg-surface);
  cursor: pointer;
  transition: color var(--transition-fast), border-color var(--transition-fast), background var(--transition-fast);
}
.version-refresh:hover:not(:disabled),
.version-refresh:focus-visible {
  color: var(--brand-600);
  border-color: var(--brand-300);
  background: var(--brand-50);
  outline: none;
}
.version-refresh:disabled {
  color: var(--text-disabled);
  cursor: not-allowed;
}
.version-refresh.is-loading .el-icon,
.version-state.is-progress .el-icon {
  animation: allbot-version-spin 0.9s linear infinite;
}
.version-current {
  margin-top: 4px;
  color: var(--text-primary);
  font: 700 24px/1.25 var(--font-heading);
  letter-spacing: -0.035em;
  text-align: center;
}
.version-latest {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-top: 8px;
  padding: 8px 10px;
  color: var(--text-tertiary);
  border-radius: var(--radius-sm);
  background: var(--bg-base);
  font-size: 12px;
}
.version-latest strong {
  overflow: hidden;
  color: var(--text-secondary);
  font-family: var(--font-mono);
  font-size: 11px;
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.version-notice,
.version-state {
  display: flex;
  align-items: flex-start;
  gap: 7px;
  margin-top: 10px;
  padding: 8px 10px;
  border-radius: var(--radius-sm);
  font-size: 12px;
  line-height: 1.5;
}
.version-notice {
  color: #b45309;
  background: var(--color-warning-light);
  font-weight: 600;
}
.version-notice .el-icon,
.version-state .el-icon {
  flex: 0 0 auto;
  margin-top: 2px;
}
.version-state.is-warning {
  color: #b45309;
  background: var(--color-warning-light);
}
.version-state.is-progress {
  color: var(--brand-600);
  background: var(--brand-50);
}
.version-state.is-error {
  color: var(--color-danger);
  background: var(--color-danger-light);
}
.version-upgrade-button.el-button {
  width: 100%;
  margin-top: 12px;
  margin-left: 0;
  font-weight: 600;
}
.version-release-link {
  width: 100%;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  margin-top: 7px;
  padding: 5px;
  color: var(--text-secondary);
  border: none;
  border-radius: var(--radius-sm);
  background: transparent;
  font: 500 12px/18px var(--font-body);
  cursor: pointer;
  transition: color var(--transition-fast), background var(--transition-fast);
}
.version-release-link .el-icon {
  font-size: 13px;
}
.version-release-link:hover:not(:disabled),
.version-release-link:focus-visible {
  color: var(--brand-600);
  background: var(--brand-50);
  outline: none;
}
.version-release-link:disabled {
  color: var(--text-disabled);
  cursor: not-allowed;
}
@keyframes allbot-version-spin {
  to { transform: rotate(360deg); }
}

/* Collapsed sidebar sub-menu popup — teleported outside component, needs global CSS */
.el-popper.el-menu--popup {
  background: var(--bg-sidebar-gradient);
  border: 1px solid var(--border-on-dark);
}
.el-popper.el-menu--popup .el-menu-item,
.el-popper.el-menu--popup .el-sub-menu__title {
  color: var(--text-on-dark-muted);
  background: transparent;
}
.el-popper.el-menu--popup .el-menu-item:hover,
.el-popper.el-menu--popup .el-sub-menu__title:hover {
  color: var(--text-on-dark);
  background: var(--bg-sidebar-hover);
}
.el-popper.el-menu--popup .el-menu-item.is-active {
  color: var(--brand-700);
  background: var(--brand-50);
}
</style>
