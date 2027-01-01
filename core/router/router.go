package router

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/allbot/allbot/core/adapter"
	"github.com/allbot/allbot/core/config"
	"github.com/allbot/allbot/core/payment"
	plugincore "github.com/allbot/allbot/core/plugin"
	"github.com/allbot/allbot/core/session"
	"github.com/allbot/allbot/core/types"
	"github.com/allbot/allbot/core/utils"
)

type Router struct {
	plugins        map[string]*types.Plugin
	pluginOrder    int
	pluginManager  *plugincore.Manager
	sessionManager *session.Manager
	adapters       map[string]adapter.Adapter
	adapterGetter  func(platform string) adapter.Adapter
	messageGetter  func(msg *types.Message) adapter.Adapter
	dataViewSaver  func(config.DataViewConfig) error
	database       *config.Database
	mediaResolver  func(string) (string, func())
	adminChecker   func(platform, userID string) bool
	keywordReplies *KeywordReplyManager
	messageCount   uint64
	mu             sync.RWMutex
}

func NewRouter(sessionManager *session.Manager) *Router {
	return &Router{
		plugins:        make(map[string]*types.Plugin),
		sessionManager: sessionManager,
		adapters:       make(map[string]adapter.Adapter),
	}
}

func (r *Router) SetPluginManager(pm *plugincore.Manager) {
	r.mu.Lock()
	r.pluginManager = pm
	keywordReplies := r.keywordReplies
	r.mu.Unlock()
	if keywordReplies != nil {
		keywordReplies.SetPluginAdminStore(pm)
	}
}

func (r *Router) SetAdapters(adapters map[string]adapter.Adapter) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.adapters = adapters
}

func (r *Router) SetAdapterGetter(getter func(platform string) adapter.Adapter) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.adapterGetter = getter
}

func (r *Router) SetMessageAdapterGetter(getter func(msg *types.Message) adapter.Adapter) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.messageGetter = getter
}

func (r *Router) SetDataViewSaver(saver func(config.DataViewConfig) error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dataViewSaver = saver
}

func (r *Router) SetDatabase(database *config.Database) {
	r.mu.Lock()
	r.database = database
	plugins := make([]*types.Plugin, 0, len(r.plugins))
	for _, plugin := range r.plugins {
		plugins = append(plugins, plugin)
	}
	r.mu.Unlock()
	for _, plugin := range plugins {
		if err := r.SyncPluginScheduledTasks(plugin.ID, plugin.Enabled); err != nil {
			log.Printf("[SYSTEM] 同步插件定时任务状态失败: plugin=%s err=%v", plugin.ID, err)
		}
	}
}

// SyncPluginScheduledTasks mirrors a plugin's enabled state to its
// plugin-owned scheduled tasks. Task edits never call this method in reverse.
func (r *Router) SyncPluginScheduledTasks(pluginID string, enabled bool) error {
	r.mu.RLock()
	database := r.database
	r.mu.RUnlock()
	if database == nil {
		return nil
	}
	_, err := database.SetPluginScheduledTasksEnabled(pluginID, enabled)
	return err
}

func (r *Router) SetMediaResolver(resolver func(string) (string, func())) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.mediaResolver = resolver
}

func (r *Router) prepareMedia(value string) (string, func()) {
	r.mu.RLock()
	resolver := r.mediaResolver
	r.mu.RUnlock()
	if resolver == nil {
		return value, nil
	}
	return resolver(value)
}

func (r *Router) prepareRichMedia(message types.RichMessage) (types.RichMessage, func()) {
	cleanups := make([]func(), 0)
	for index, part := range message.Parts {
		if strings.EqualFold(strings.TrimSpace(part.Type), "image") && strings.TrimSpace(part.URL) != "" {
			resolved, cleanup := r.prepareMedia(part.URL)
			message.Parts[index].URL = resolved
			if cleanup != nil {
				cleanups = append(cleanups, cleanup)
			}
		}
	}
	return message, func() {
		for _, cleanup := range cleanups {
			cleanup()
		}
	}
}

func (r *Router) SetAdminChecker(checker func(platform, userID string) bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.adminChecker = checker
}

func (r *Router) startedPlatformAdmins(filterPlatform string) ([]map[string]string, error) {
	r.mu.RLock()
	database := r.database
	messageGetter := r.messageGetter
	adapterGetter := r.adapterGetter
	r.mu.RUnlock()
	if database == nil {
		return nil, fmt.Errorf("数据库不可用")
	}
	settings, err := database.GetSystemSettings()
	if err != nil {
		return nil, err
	}
	adapterItems, err := database.GetAllAdapters()
	if err != nil {
		return nil, err
	}
	filterPlatform = strings.TrimSpace(filterPlatform)
	runningAdapterByPlatform := make(map[string]string)
	for _, item := range adapterItems {
		if item == nil || !item.Enabled {
			continue
		}
		platform := strings.TrimSpace(item.Platform)
		if platform == "" || (filterPlatform != "" && platform != filterPlatform) {
			continue
		}
		adapterID := strconv.FormatInt(item.ID, 10)
		running := false
		if messageGetter != nil {
			running = messageGetter(&types.Message{Platform: platform, Metadata: map[string]string{"adapter_id": adapterID}}) != nil
		} else if adapterGetter != nil {
			running = adapterGetter(platform) != nil
		}
		if running && runningAdapterByPlatform[platform] == "" {
			runningAdapterByPlatform[platform] = adapterID
		}
	}

	result := make([]map[string]string, 0)
	seen := make(map[string]bool)
	for _, admin := range settings.PlatformAdmins {
		platform := strings.TrimSpace(admin.Platform)
		userID := strings.TrimSpace(admin.UserID)
		unionID := strings.TrimSpace(admin.UnionID)
		if unionID != "" {
			accounts, err := database.ListUserAccountsByUnionID(unionID)
			if err != nil {
				return nil, err
			}
			for _, account := range accounts {
				if account == nil || (filterPlatform != "" && account.Platform != filterPlatform) {
					continue
				}
				adapterID := runningAdapterByPlatform[account.Platform]
				if adapterID == "" {
					continue
				}
				key := account.Platform + "\x00" + account.UserID + "\x00" + adapterID
				if seen[key] {
					continue
				}
				seen[key] = true
				result = append(result, map[string]string{"platform": account.Platform, "user_id": account.UserID, "union_id": unionID, "adapter_id": adapterID})
			}
			continue
		}
		if platform == "" || userID == "" || (filterPlatform != "" && platform != filterPlatform) {
			continue
		}
		adapterID := runningAdapterByPlatform[platform]
		if adapterID == "" {
			continue
		}
		key := platform + "\x00" + userID + "\x00" + adapterID
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, map[string]string{"platform": platform, "user_id": userID, "adapter_id": adapterID})
	}
	return result, nil
}

func (r *Router) SetKeywordReplyManager(manager *KeywordReplyManager) {
	r.mu.Lock()
	r.keywordReplies = manager
	pluginManager := r.pluginManager
	r.mu.Unlock()
	if manager == nil {
		return
	}
	manager.SetPluginAdminStore(pluginManager)
	manager.SetRegisterPluginFunc(r.RegisterPlugin)
	manager.SetListenFunc(func(msg *types.Message, timeout int) string {
		if r.sessionManager == nil || msg == nil {
			return ""
		}
		ch := r.sessionManager.CreateSession(messageSessionScope(msg, "builtin:keyword-reply"), timeout)
		content, ok := <-ch
		if !ok {
			return ""
		}
		return strings.TrimSpace(content)
	})
	manager.SetListenWithRetractFunc(func(msg *types.Message, timeout int, retractTimeout int) string {
		if r.sessionManager == nil || msg == nil {
			return ""
		}
		ch, cancel := r.sessionManager.CreateCancellableMessageSession(messageSessionScope(msg, "builtin:keyword-reply"), timeout)
		defer cancel()
		incoming, ok := <-ch
		if !ok || incoming == nil {
			return ""
		}
		r.scheduleMessageDeletion(incoming, retractTimeout)
		return strings.TrimSpace(incoming.Content)
	})
	manager.SetListenUntilFunc(func(msg *types.Message, timeout int, done <-chan struct{}) string {
		if r.sessionManager == nil || msg == nil {
			return ""
		}
		ch, cancel := r.sessionManager.CreateCancellableSession(messageSessionScope(msg, "builtin:keyword-reply"), timeout)
		defer cancel()
		select {
		case content, ok := <-ch:
			if !ok {
				return ""
			}
			return strings.TrimSpace(content)
		case <-done:
			return ""
		}
	})
}

func (r *Router) GetSessionManager() *session.Manager {
	return r.sessionManager
}

func (r *Router) HasWaitingSessionForPlugin(msg *types.Message, pluginID string) bool {
	pluginID = strings.TrimSpace(pluginID)
	if r.sessionManager == nil || msg == nil || pluginID == "" {
		return false
	}
	return r.sessionManager.GetSession(messageSessionScope(msg, pluginID)) != nil
}

func (r *Router) RegisterPlugin(plugin *types.Plugin) error {
	regex, err := regexp.Compile(plugin.Trigger)
	if err != nil {
		return err
	}
	plugin.TriggerRegex = regex

	r.mu.Lock()
	r.pluginOrder++
	plugin.Order = r.pluginOrder
	r.plugins[plugin.ID] = plugin
	r.mu.Unlock()
	if err := r.SyncPluginScheduledTasks(plugin.ID, plugin.Enabled); err != nil {
		log.Printf("[SYSTEM] 同步插件定时任务状态失败: plugin=%s err=%v", plugin.ID, err)
	}

	log.Printf("Plugin registered: %s (trigger: %s)", plugin.Name, plugin.Trigger)
	return nil
}

func (r *Router) UnregisterPlugin(pluginID string) {
	r.mu.Lock()
	delete(r.plugins, pluginID)
	r.mu.Unlock()

	log.Printf("Plugin unregistered: %s", pluginID)
}

// SetPluginEnabled updates the enabled flag in the router's matching table.
// Plugin manager reloads can replace the manager's plugin object while the
// router still holds the previous object, so toggles must update this copy too.
func (r *Router) SetPluginEnabled(pluginID string, enabled bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	plugin := r.plugins[pluginID]
	if plugin == nil {
		return false
	}
	plugin.Enabled = enabled
	return true
}

func (r *Router) HandleMessage(msg *types.Message) {
	atomic.AddUint64(&r.messageCount, 1)
	r.mu.RLock()
	database := r.database
	r.mu.RUnlock()
	if database != nil {
		if err := database.RecordMessageStat(msg); err != nil {
			log.Printf("[SYSTEM] Record message stats failed: %v", err)
		}
	}
	if msg.Metadata == nil {
		msg.Metadata = map[string]string{}
	}
	if database != nil && strings.TrimSpace(msg.Nickname) != "" {
		if err := database.RecordUserNickname(msg.Platform, msg.UserID, msg.Nickname); err != nil {
			log.Printf("[SYSTEM] Record user nickname failed: platform=%s user=%s err=%v", msg.Platform, msg.UserID, err)
		}
	}
	isEvent := isEventMessage(msg)
	if !isEvent && r.rejectDisabledUser(msg, database) {
		return
	}
	if !isEvent && !isBotMessage(msg) && msg.Metadata["fake"] != "true" && r.sessionManager.HandleMessageWithMessage(messageSessionScope(msg, ""), msg) {
		log.Printf("%s Message intercepted by waiting session", listenLogPrefix(msg))
		return
	}
	r.mu.RLock()
	keywordReplies := r.keywordReplies
	r.mu.RUnlock()
	systemAccess := r.systemAccessControl()
	if !r.allowSystemHardBlock(systemAccess, msg) {
		log.Printf("[SYSTEM] Message blocked by system access control: platform=%s user=%s group=%s", msg.Platform, msg.UserID, msg.GroupID)
		return
	}
	if !isEvent && !isBotMessage(msg) && keywordReplies != nil && keywordReplies.Handle(msg) {
		return
	}

	matchedPlugins := r.matchPlugins(msg)
	if len(matchedPlugins) == 0 {
		if r.hasWhitelistBlockedPlugin(msg) {
			log.Printf("[SYSTEM] No plugin matched(非白名单)")
		} else {
			log.Printf("[SYSTEM] No plugin matched")
		}
		return
	}
	if database != nil && !isEvent && !isBotMessage(msg) {
		if !r.requireRegisteredUser(msg, database) {
			return
		}
	}
	pluginsToRun := matchedPlugins[:1]
	if isEvent {
		pluginsToRun = matchedPlugins
	}
	if database != nil {
		for _, plugin := range pluginsToRun {
			if err := database.RecordPluginTriggerStat(plugin, msg); err != nil {
				log.Printf("[SYSTEM] Record plugin trigger stats failed: %v", err)
			}
		}
	}
	for _, plugin := range pluginsToRun {
		go r.callPlugin(plugin, msg)
	}
}

func (r *Router) HandleMessageForPlugin(msg *types.Message, pluginID string) error {
	pluginID = strings.TrimSpace(pluginID)
	if msg == nil || pluginID == "" {
		return fmt.Errorf("插件不能为空")
	}
	atomic.AddUint64(&r.messageCount, 1)
	r.mu.RLock()
	database := r.database
	r.mu.RUnlock()
	if database != nil {
		if err := database.RecordMessageStat(msg); err != nil {
			log.Printf("[SYSTEM] Record message stats failed: %v", err)
		}
	}
	if msg.Metadata == nil {
		msg.Metadata = map[string]string{}
	}
	if database != nil && strings.TrimSpace(msg.Nickname) != "" {
		if err := database.RecordUserNickname(msg.Platform, msg.UserID, msg.Nickname); err != nil {
			log.Printf("[SYSTEM] Record user nickname failed: platform=%s user=%s err=%v", msg.Platform, msg.UserID, err)
		}
	}
	if !isEventMessage(msg) && r.rejectDisabledUser(msg, database) {
		return fmt.Errorf("账号已被封禁，请联系管理员")
	}
	msg.Metadata["web_chat_plugin_id"] = pluginID
	if msg.Metadata["fake"] != "true" && r.sessionManager != nil && r.sessionManager.HandleMessageForPluginWithMessage(messageSessionScope(msg, ""), pluginID, msg) {
		log.Printf("%s Message intercepted by waiting session", listenLogPrefix(msg))
		return nil
	}
	systemAccess := r.systemAccessControl()
	if !r.allowSystemHardBlock(systemAccess, msg) {
		return fmt.Errorf("消息被系统访问控制拦截")
	}
	plugin := r.GetPlugin(pluginID)
	if plugin == nil {
		return fmt.Errorf("插件不存在")
	}
	if !plugin.Enabled {
		return fmt.Errorf("插件未启用")
	}
	if !r.supportsPlatform(plugin, msg.Platform) || !r.supportsAdapter(plugin, msg.AdapterID) || !r.allowPluginMessage(plugin, msg) {
		return fmt.Errorf("无权访问该插件")
	}
	if database != nil {
		if !r.requireRegisteredUser(msg, database) {
			return fmt.Errorf("用户未注册")
		}
		if err := database.RecordPluginTriggerStat(plugin, msg); err != nil {
			log.Printf("[SYSTEM] Record plugin trigger stats failed: %v", err)
		}
	}
	go r.callPlugin(plugin, msg)
	return nil
}

func (r *Router) requireRegisteredUser(msg *types.Message, database *config.Database) bool {
	account, err := database.GetUserAccount(msg.Platform, msg.UserID)
	if err == nil && account != nil && strings.TrimSpace(account.UnionID) != "" {
		return true
	}
	adp := r.getAdapterForMessage(msg)
	if adp == nil {
		return false
	}
	allowed, err := database.ConsumeUnregisteredPrompt(msg.Platform, msg.UserID)
	if err != nil {
		log.Printf("[SYSTEM] Record unregistered user prompt failed: platform=%s user=%s err=%v", msg.Platform, msg.UserID, err)
		return false
	}
	if !allowed {
		return false
	}
	_ = adp.SendMessage(r.resolveReplyTarget(adp, msg), r.formatReplyText(adp, msg, userRegisterGuide()))
	return false
}

func (r *Router) MessageCount() uint64 {
	return atomic.LoadUint64(&r.messageCount)
}

func isEventMessage(msg *types.Message) bool {
	if msg == nil || msg.Metadata == nil {
		return false
	}
	return msg.Metadata["message_type"] == "event" || strings.TrimSpace(msg.Metadata["event_name"]) != ""
}

func (r *Router) rejectDisabledUser(msg *types.Message, database *config.Database) bool {
	if msg == nil || database == nil {
		return false
	}
	disabled, err := database.IsUserDisabled(msg.Platform, msg.UserID)
	if err != nil {
		log.Printf("[SYSTEM] Check user disabled failed: platform=%s user=%s err=%v", msg.Platform, msg.UserID, err)
		return false
	}
	if !disabled {
		return false
	}
	adp := r.getAdapterForMessage(msg)
	if adp != nil {
		_ = adp.SendMessage(r.resolveReplyTarget(adp, msg), r.formatReplyText(adp, msg, "账号已被封禁，请联系管理员"))
	}
	log.Printf("[SYSTEM] Message blocked for banned user: platform=%s user=%s", msg.Platform, msg.UserID)
	return true
}

func (r *Router) matchPlugins(msg *types.Message) []*types.Plugin {
	matched := r.FilterPluginsForMessage(msg, true)
	if len(matched) == 0 {
		return nil
	}
	log.Printf("[SYSTEM] Plugin matched: %s(priority=%d) for message: %s", matched[0].Name, matched[0].Priority, msg.Content)
	return matched
}

func (r *Router) hasWhitelistBlockedPlugin(msg *types.Message) bool {
	if msg == nil {
		return false
	}
	unionID := r.messageUnionID(msg)
	systemAccess := r.systemAccessControl()
	r.mu.RLock()
	defer r.mu.RUnlock()
	adminChecker := r.adminChecker
	isAdmin := adminChecker != nil && adminChecker(msg.Platform, msg.UserID)
	for _, plugin := range r.plugins {
		if plugin == nil || !plugin.Enabled || !r.supportsPlatform(plugin, msg.Platform) || !r.supportsAdapter(plugin, msg.AdapterID) {
			continue
		}
		if isBotMessage(msg) && !plugin.AcceptBotMessages {
			continue
		}
		if !pluginTriggerMatchesMessage(plugin, msg) {
			continue
		}
		accessControl := plugin.AccessControl
		if accessControl.InheritSystem {
			accessControl = systemAccess
		}
		if whitelistBlocksMessage(accessControl, msg, unionID, isAdmin) {
			return true
		}
	}
	return false
}

func whitelistBlocksMessage(config types.AccessControlConfig, msg *types.Message, unionID string, isAdmin bool) bool {
	if config.AdminOnly && isAdmin {
		return false
	}
	if len(config.WhitelistUserIDs) > 0 && !containsString(config.WhitelistUserIDs, msg.UserID) {
		return true
	}
	if len(config.WhitelistUnionIDs) > 0 && (unionID == "" || !containsString(config.WhitelistUnionIDs, unionID)) {
		return true
	}
	if msg.GroupID != "" && len(config.WhitelistGroups) > 0 && !containsString(config.WhitelistGroups, msg.GroupID) {
		return true
	}
	return false
}

func (r *Router) FilterPluginsForMessage(msg *types.Message, requireTrigger bool) []*types.Plugin {
	if msg == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	matched := make([]*types.Plugin, 0)
	for _, plugin := range r.plugins {
		if !plugin.Enabled {
			continue
		}
		if !r.supportsPlatform(plugin, msg.Platform) {
			continue
		}
		if !r.supportsAdapter(plugin, msg.AdapterID) {
			continue
		}
		if isBotMessage(msg) && !plugin.AcceptBotMessages {
			continue
		}
		if !r.allowPluginMessage(plugin, msg) {
			continue
		}
		if requireTrigger && !pluginTriggerMatchesMessage(plugin, msg) {
			continue
		}
		matched = append(matched, plugin)
	}

	if len(matched) == 0 {
		return nil
	}
	sort.SliceStable(matched, func(i, j int) bool {
		if matched[i].Priority == matched[j].Priority {
			return matched[i].Order < matched[j].Order
		}
		return matched[i].Priority > matched[j].Priority
	})
	return matched
}

func pluginTriggerMatchesMessage(plugin *types.Plugin, msg *types.Message) bool {
	if plugin == nil || msg == nil {
		return false
	}
	if mediaType := mediaTriggerType(plugin.Trigger); mediaType != "" {
		if !msg.MediaOnly || len(msg.Medias) != 1 {
			return false
		}
		if mediaType == "media" {
			switch strings.ToLower(strings.TrimSpace(msg.Medias[0].Type)) {
			case types.MessageMediaTypeImage, types.MessageMediaTypeAudio, types.MessageMediaTypeVideo, types.MessageMediaTypeFile:
				return true
			default:
				return false
			}
		}
		return strings.EqualFold(strings.TrimSpace(msg.Medias[0].Type), mediaType)
	}
	return plugin.TriggerRegex != nil && plugin.TriggerRegex.MatchString(msg.Content)
}

func mediaTriggerType(trigger string) string {
	switch strings.TrimSpace(trigger) {
	case "[媒体]":
		return "media"
	case "[图片]":
		return types.MessageMediaTypeImage
	case "[音频]":
		return types.MessageMediaTypeAudio
	case "[视频]":
		return types.MessageMediaTypeVideo
	case "[文件]":
		return types.MessageMediaTypeFile
	default:
		return ""
	}
}

func isBotMessage(msg *types.Message) bool {
	if msg == nil || msg.Metadata == nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(msg.Metadata["is_bot"]), "true") ||
		strings.EqualFold(strings.TrimSpace(msg.Metadata["sender_type"]), "bot")
}

func (r *Router) systemAccessControl() types.AccessControlConfig {
	r.mu.RLock()
	database := r.database
	r.mu.RUnlock()
	if database == nil {
		return types.AccessControlConfig{}
	}
	settings, err := database.GetSystemSettings()
	if err != nil || settings == nil {
		return types.AccessControlConfig{}
	}
	return settings.AccessControl
}

func (r *Router) allowPluginMessage(plugin *types.Plugin, msg *types.Message) bool {
	config := plugin.AccessControl
	unionID := r.messageUnionID(msg)
	r.mu.RLock()
	adminChecker := r.adminChecker
	r.mu.RUnlock()
	isAdmin := adminChecker != nil && adminChecker(msg.Platform, msg.UserID)
	if config.InheritSystem {
		return allowMessageByAccessControlWithAdmin(r.systemAccessControl(), msg, unionID, isAdmin)
	}
	return allowMessageByAccessControlWithAdmin(config, msg, unionID, isAdmin)
}

func messageSessionGroupID(msg *types.Message) string {
	if msg == nil {
		return ""
	}
	if msg.Metadata != nil {
		if groupID := strings.TrimSpace(msg.Metadata["web_chat_session_group_id"]); groupID != "" {
			return groupID
		}
	}
	return msg.GroupID
}

func messageSessionScope(msg *types.Message, namespace string) session.Scope {
	if msg == nil {
		return session.Scope{Namespace: strings.TrimSpace(namespace)}
	}
	adapterID := strings.TrimSpace(msg.AdapterID)
	if adapterID == "" && msg.Metadata != nil {
		adapterID = strings.TrimSpace(msg.Metadata["adapter_id"])
	}
	return session.Scope{
		Platform:  msg.Platform,
		AdapterID: adapterID,
		UserID:    msg.UserID,
		GroupID:   messageSessionGroupID(msg),
		Namespace: namespace,
	}
}

func (r *Router) messageUnionID(msg *types.Message) string {
	if msg == nil {
		return ""
	}
	r.mu.RLock()
	database := r.database
	r.mu.RUnlock()
	if database == nil {
		return ""
	}
	account, err := database.GetUserAccount(msg.Platform, msg.UserID)
	if err != nil {
		return ""
	}
	return account.UnionID
}

func (r *Router) allowSystemHardBlock(config types.AccessControlConfig, msg *types.Message) bool {
	return allowSystemHardBlock(config, msg, r.messageUnionID(msg))
}

func allowSystemHardBlock(config types.AccessControlConfig, msg *types.Message, unionID string) bool {
	if containsString(config.BlockedUserIDs, msg.UserID) {
		return false
	}
	if unionID != "" && containsString(config.BlockedUnionIDs, unionID) {
		return false
	}
	if msg.GroupID != "" && containsString(config.BlockedGroups, msg.GroupID) {
		return false
	}
	return true
}

func allowMessageByAccessControl(config types.AccessControlConfig, msg *types.Message, unionID string) bool {
	return allowMessageByAccessControlWithAdmin(config, msg, unionID, false)
}

func allowMessageByAccessControlWithAdmin(config types.AccessControlConfig, msg *types.Message, unionID string, isAdmin bool) bool {
	if containsString(config.BlockedUserIDs, msg.UserID) {
		return false
	}
	if unionID != "" && containsString(config.BlockedUnionIDs, unionID) {
		return false
	}
	if msg.GroupID != "" && containsString(config.BlockedGroups, msg.GroupID) {
		return false
	}
	if config.AdminOnly {
		return isAdmin || containsString(config.WhitelistUserIDs, msg.UserID)
	}
	if len(config.WhitelistUserIDs) > 0 && !containsString(config.WhitelistUserIDs, msg.UserID) {
		return false
	}
	if len(config.WhitelistUnionIDs) > 0 && (unionID == "" || !containsString(config.WhitelistUnionIDs, unionID)) {
		return false
	}
	if msg.GroupID != "" && len(config.WhitelistGroups) > 0 && !containsString(config.WhitelistGroups, msg.GroupID) {
		return false
	}
	return true
}

func containsString(items []string, value string) bool {
	for _, item := range items {
		if item == value {
			return true
		}
	}
	return false
}

func (r *Router) supportsPlatform(plugin *types.Plugin, platform string) bool {
	if len(plugin.Platforms) == 0 {
		return true
	}
	for _, item := range plugin.Platforms {
		if item == platform {
			return true
		}
	}
	return false
}

func (r *Router) supportsAdapter(plugin *types.Plugin, adapterID string) bool {
	if len(plugin.AllowedAdapterIDs) == 0 {
		return true
	}
	for _, item := range plugin.AllowedAdapterIDs {
		if item == adapterID {
			return true
		}
	}
	return false
}

func (r *Router) callPlugin(plugin *types.Plugin, msg *types.Message) error {
	if !plugin.Enabled {
		log.Printf("Plugin %s is disabled, skipping", plugin.Name)
		return nil
	}
	if r.pluginManager == nil {
		log.Printf("Plugin manager not set")
		return nil
	}

	r.mu.RLock()
	adminChecker := r.adminChecker
	database := r.database
	r.mu.RUnlock()
	isAdmin := false
	if adminChecker != nil {
		isAdmin = adminChecker(msg.Platform, msg.UserID)
	}
	unionID := ""
	nickname := strings.TrimSpace(msg.Nickname)
	points := int64(0)
	pointsUnit := "积分"
	if database != nil {
		if account, err := database.GetUserAccount(msg.Platform, msg.UserID); err == nil {
			unionID = account.UnionID
			if strings.TrimSpace(account.Nickname) != "" {
				nickname = account.Nickname
			}
			points = account.Points
		}
		if unit, err := database.GetSetting("user.points_unit"); err == nil && strings.TrimSpace(unit) != "" {
			pointsUnit = strings.TrimSpace(unit)
		}
	}

	messageJSON, err := json.Marshal(map[string]interface{}{
		"plugin_id":      plugin.ID,
		"platform":       msg.Platform,
		"adapter_id":     msg.AdapterID,
		"user_id":        msg.UserID,
		"nickname":       nickname,
		"union_id":       unionID,
		"points":         points,
		"points_unit":    pointsUnit,
		"group_id":       msg.GroupID,
		"content":        msg.Content,
		"medias":         msg.Medias,
		"media_only":     msg.MediaOnly,
		"message_id":     msg.ID,
		"is_admin":       isAdmin,
		"metadata":       msg.Metadata,
		"user_config":    plugin.UserConfig,
		"access_control": plugin.AccessControl,
	})
	if err != nil {
		log.Printf("Failed to marshal message: %v", err)
		return err
	}

	adp := r.getAdapterForMessage(msg)
	target := r.resolveReplyTarget(adp, msg)
	pluginPath := r.pluginManager.PluginPath(plugin.ID)

	responseLogID := pluginResponseLogMessageID(msg)
	replyFunc := func(text string) error {
		log.Printf("%s：消息ID=%s", pluginResponseLogPrefix(msg, plugin), responseLogID)
		if adp == nil {
			log.Printf("[SYSTEM] Adapter not found for platform: %s, reply skipped", msg.Platform)
			return nil
		}
		return adp.SendMessage(target, r.formatReplyText(adp, msg, text))
	}
	replyMarkdownFunc := func(markdown string) error {
		log.Printf("%s：[Markdown] 消息ID=%s", pluginResponseLogPrefix(msg, plugin), responseLogID)
		if adp == nil {
			log.Printf("[SYSTEM] Adapter not found for platform: %s, markdown reply skipped", msg.Platform)
			return nil
		}
		prepared, cleanup := r.prepareMarkdownMedia(markdown, pluginPath)
		err := sendReplyMarkdownWithFallback(adp, msg, target, prepared, func(text string) string { return r.formatReplyText(adp, msg, text) })
		if err == nil && cleanup != nil {
			cleanup()
		}
		return err
	}
	imageFunc := func(imageURL string) error {
		log.Printf("%s：[图片] 消息ID=%s", pluginResponseLogPrefix(msg, plugin), responseLogID)
		if adp == nil {
			return fmt.Errorf("适配器不存在: %s", msg.Platform)
		}
		resolved, cleanup := r.prepareMedia(imageURL)
		err := adp.SendImage(target, resolved)
		if err == nil && cleanup != nil {
			cleanup()
		}
		return err
	}
	audioFunc := func(audioURL string) error {
		log.Printf("%s：[音频] 消息ID=%s", pluginResponseLogPrefix(msg, plugin), responseLogID)
		if adp == nil {
			return fmt.Errorf("适配器不存在: %s", msg.Platform)
		}
		sender, ok := adp.(adapter.AudioSender)
		if !ok {
			return adapter.ErrUnsupported
		}
		resolved, cleanup := r.prepareMedia(audioURL)
		err := sender.SendAudio(target, resolved)
		if err == nil && cleanup != nil {
			cleanup()
		}
		return err
	}
	videoFunc := func(videoURL string) error {
		log.Printf("%s：[视频] 消息ID=%s", pluginResponseLogPrefix(msg, plugin), responseLogID)
		if adp == nil {
			return fmt.Errorf("适配器不存在: %s", msg.Platform)
		}
		sender, ok := adp.(adapter.VideoSender)
		if !ok {
			return adapter.ErrUnsupported
		}
		resolved, cleanup := r.prepareMedia(videoURL)
		err := sender.SendVideo(target, resolved)
		if err == nil && cleanup != nil {
			cleanup()
		}
		return err
	}
	fileFunc := func(filePath string) error {
		log.Printf("%s：[文件] 消息ID=%s", pluginResponseLogPrefix(msg, plugin), responseLogID)
		if adp == nil {
			log.Printf("[SYSTEM] Adapter not found for platform: %s, file skipped", msg.Platform)
			return nil
		}
		resolved, cleanup := r.prepareMedia(filePath)
		err := adp.SendFile(target, resolved)
		if err == nil && cleanup != nil {
			cleanup()
		}
		return err
	}
	buttonsFunc := func(text string, buttons [][]types.ButtonOption) error {
		log.Printf("%s：[按钮] 消息ID=%s", pluginResponseLogPrefix(msg, plugin), responseLogID)
		if adp == nil {
			log.Printf("[SYSTEM] Adapter not found for platform: %s, buttons skipped", msg.Platform)
			return nil
		}
		return sendReplyButtonsWithFallback(adp, msg, target, text, buttons, func(text string) string { return r.formatReplyText(adp, msg, text) })
	}
	replyRichFunc := func(message types.RichMessage) error {
		log.Printf("%s：[富文本] 消息ID=%s", pluginResponseLogPrefix(msg, plugin), responseLogID)
		if adp == nil {
			log.Printf("[SYSTEM] Adapter not found for platform: %s, rich reply skipped", msg.Platform)
			return nil
		}
		message, cleanup := r.prepareRichMedia(message)
		err := sendReplyRichWithFallback(adp, msg, target, message, func(text string) string { return r.formatReplyText(adp, msg, text) })
		if err == nil && cleanup != nil {
			cleanup()
		}
		return err
	}

	listenFunc := func(timeout int, retractTimeout int) string {
		ch, cancel := r.sessionManager.CreateCancellableMessageSession(messageSessionScope(msg, plugin.ID), timeout)
		defer cancel()
		incoming, ok := <-ch
		if !ok {
			return ""
		}
		if incoming == nil {
			return ""
		}
		r.scheduleMessageDeletion(incoming, retractTimeout)
		return incoming.Content
	}
	listenTextFunc := func(timeout int) string { return listenFunc(timeout, 0) }
	listenUntilFunc := func(timeout int, done <-chan struct{}) string {
		ch, cancel := r.sessionManager.CreateCancellableSession(messageSessionScope(msg, plugin.ID), timeout)
		defer cancel()
		select {
		case content, ok := <-ch:
			if !ok {
				return ""
			}
			return content
		case <-done:
			return ""
		}
	}

	r.mu.RLock()
	dataViewSaver := r.dataViewSaver
	r.mu.RUnlock()

	dbFunc := func(pluginID string, action plugincore.PluginDBAction) plugincore.PluginDBResult {
		return executePluginDBAction(database, pluginID, action)
	}
	fakeMessageFunc := func(pluginID string, action plugincore.FakeMessageAction) error {
		return r.dispatchFakeMessage(pluginID, action)
	}
	sendMessageFunc := func(pluginID string, action plugincore.SendMessageAction) plugincore.PluginUserResult {
		if err := r.sendPluginMessage(pluginID, action); err != nil {
			return plugincore.PluginUserResult{Success: false, Error: err.Error()}
		}
		return plugincore.PluginUserResult{Success: true, Data: true}
	}
	sendImageMessageFunc := func(pluginID string, action plugincore.ImageMessageAction) plugincore.PluginUserResult {
		return r.SendPluginImageMessage(pluginID, action)
	}
	sendAudioMessageFunc := func(pluginID string, action plugincore.AudioMessageAction) plugincore.PluginUserResult {
		return r.SendPluginAudioMessage(pluginID, action)
	}
	sendVideoMessageFunc := func(pluginID string, action plugincore.VideoMessageAction) plugincore.PluginUserResult {
		return r.SendPluginVideoMessage(pluginID, action)
	}
	sendRichMessageFunc := func(pluginID string, action plugincore.RichMessageAction) plugincore.PluginUserResult {
		return r.sendPluginRichMessage(pluginID, action)
	}
	deleteMessageFunc := func() plugincore.PluginUserResult {
		if adp == nil {
			return plugincore.PluginUserResult{Success: true, Data: false}
		}
		deleter, ok := adp.(adapter.MessageDeleter)
		if !ok {
			return plugincore.PluginUserResult{Success: true, Data: false}
		}
		if err := deleter.DeleteMessage(msg); err != nil {
			if errors.Is(err, adapter.ErrUnsupported) {
				return plugincore.PluginUserResult{Success: true, Data: false}
			}
			return plugincore.PluginUserResult{Success: false, Error: err.Error()}
		}
		return plugincore.PluginUserResult{Success: true, Data: true}
	}
	muteFunc := func(action plugincore.MuteAction) plugincore.PluginUserResult {
		platform := stringDefault(strings.TrimSpace(action.Platform), msg.Platform)
		adapterID := stringDefault(strings.TrimSpace(action.AdapterID), msg.AdapterID)
		groupID := stringDefault(strings.TrimSpace(action.GroupID), msg.GroupID)
		userID := strings.TrimSpace(action.UserID)
		if strings.TrimSpace(action.GroupID) == "" && msg.Metadata != nil {
			messageType := strings.TrimSpace(msg.Metadata["message_type"])
			if messageType == "channel" || messageType == "guild" {
				return plugincore.PluginUserResult{Success: true, Data: false}
			}
		}
		targetMessage := &types.Message{
			Platform:  platform,
			AdapterID: adapterID,
			UserID:    userID,
			GroupID:   groupID,
			Metadata:  map[string]string{"adapter_id": adapterID},
		}
		targetAdapter := r.getAdapterForMessage(targetMessage)
		muter, ok := targetAdapter.(adapter.GroupMuter)
		if !ok {
			return plugincore.PluginUserResult{Success: true, Data: false}
		}
		if err := muter.Mute(groupID, userID, action.DurationSeconds); err != nil {
			if errors.Is(err, adapter.ErrUnsupported) {
				return plugincore.PluginUserResult{Success: true, Data: false}
			}
			return plugincore.PluginUserResult{Success: false, Error: err.Error()}
		}
		return plugincore.PluginUserResult{Success: true, Data: true}
	}
	userFunc := func() plugincore.PluginUserResult {
		if database == nil {
			return plugincore.PluginUserResult{Success: false, Error: "数据库不可用"}
		}
		account, err := database.GetUserAccount(msg.Platform, msg.UserID)
		if err != nil {
			return plugincore.PluginUserResult{Success: false, Error: userRegisterGuide()}
		}
		return plugincore.PluginUserResult{Success: true, Data: map[string]interface{}{"union_id": account.UnionID, "platform": account.Platform, "user_id": account.UserID, "points": account.Points}}
	}
	adminFunc := func(platform string) plugincore.PluginUserResult {
		items, err := r.startedPlatformAdmins(platform)
		if err != nil {
			return plugincore.PluginUserResult{Success: false, Error: err.Error()}
		}
		return plugincore.PluginUserResult{Success: true, Data: items}
	}
	scheduleRegistrationCompleted := false
	configFunc := func(pluginID string, action plugincore.PluginConfigAction) plugincore.PluginUserResult {
		if action.Action == "set_user_config" {
			data, err := r.pluginManager.SavePluginUserConfig(pluginID, action.UserConfigKey, action.UserConfigValue)
			if err != nil {
				return plugincore.PluginUserResult{Success: false, Error: err.Error()}
			}
			if process := r.pluginManager.GetPlugin(pluginID); process != nil && process.Plugin != nil {
				r.mu.Lock()
				r.plugins[pluginID] = process.Plugin
				r.mu.Unlock()
			}
			if action.UserConfigKey == plugincore.PluginScheduleRegisteredConfigKey && action.UserConfigValue == true {
				scheduleRegistrationCompleted = true
			}
			return plugincore.PluginUserResult{Success: true, Data: data}
		}
		if err := r.pluginManager.SavePluginAccessControl(pluginID, action.AccessControl); err != nil {
			return plugincore.PluginUserResult{Success: false, Error: err.Error()}
		}
		return plugincore.PluginUserResult{Success: true, Data: action.AccessControl}
	}
	scheduleFunc := func(pluginID string, action plugincore.ScheduledTaskAction) plugincore.PluginUserResult {
		if database == nil {
			return plugincore.PluginUserResult{Success: false, Error: "数据库不可用"}
		}
		if action.Action == "sync_scheduled_tasks" {
			removed, err := database.DeletePluginScheduledTasksExcept(pluginID, action.TaskKeys)
			if err != nil {
				return plugincore.PluginUserResult{Success: false, Error: err.Error()}
			}
			return plugincore.PluginUserResult{Success: true, Data: map[string]interface{}{"removed": removed}}
		}
		task := &config.ScheduledTask{TaskKey: action.TaskKey, Name: action.Name, Description: action.Description, Enabled: action.Enabled, Pinned: action.Pinned, DeleteAfterRun: action.DeleteAfterRun, Cron: action.Cron, Platform: action.Platform, AdapterID: action.AdapterID, UserID: action.UserID, GroupID: action.GroupID, Content: action.Content}
		if task.Platform == "" {
			task.Platform = msg.Platform
		}
		if task.AdapterID == "" {
			task.AdapterID = msg.AdapterID
		}
		if task.UserID == "" {
			task.UserID = msg.UserID
		}
		if task.GroupID == "" {
			task.GroupID = msg.GroupID
		}
		if task.Enabled && !isOnceCron(task.Cron) {
			if _, err := NextCronTime(task.Cron, time.Now()); err != nil {
				return plugincore.PluginUserResult{Success: false, Error: err.Error()}
			}
		}
		saved, err := database.UpsertPluginScheduledTask(pluginID, task, action.MaxCount)
		if err != nil {
			return plugincore.PluginUserResult{Success: false, Error: err.Error()}
		}
		return plugincore.PluginUserResult{Success: true, Data: saved}
	}
	accountFunc := func(pluginID string, action plugincore.PluginAccountAction) plugincore.PluginUserResult {
		if database == nil {
			return plugincore.PluginUserResult{Success: false, Error: "数据库不可用"}
		}
		accountUnionID := strings.TrimSpace(action.UnionID)
		if accountUnionID == "" {
			accountUnionID = stringDefault(unionID, fmt.Sprintf("%s:%s", msg.Platform, msg.UserID))
		}
		scopeAll := strings.TrimSpace(action.Scope) == "all"
		switch action.Action {
		case "account_save":
			var expiresAt *time.Time
			if strings.TrimSpace(action.ExpiresAt) != "" {
				parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(action.ExpiresAt))
				if err != nil {
					return plugincore.PluginUserResult{Success: false, Error: "账号过期时间格式无效，请使用 RFC3339"}
				}
				expiresAt = &parsed
			}
			item := &config.PluginAccount{ID: action.ID, PluginID: pluginID, TableName: action.TableName, UnionID: accountUnionID, Platform: stringDefault(action.Platform, msg.Platform), UserID: stringDefault(action.UserID, msg.UserID), AccountName: action.AccountName, EnvName: action.EnvName, EnvValue: action.EnvValue, Remark: action.Remark, Status: action.Status, Metadata: action.Metadata, ExpiresAt: expiresAt}
			saved, err := database.SavePluginAccount(item)
			if err != nil {
				return plugincore.PluginUserResult{Success: false, Error: err.Error()}
			}
			return plugincore.PluginUserResult{Success: true, Data: saved}
		case "account_list":
			items, err := database.ListPluginAccounts(pluginID, config.PluginAccountQuery{TableName: action.TableName, Scope: action.Scope, UnionID: accountUnionID, EnvName: action.EnvName, Status: action.Status})
			if err != nil {
				return plugincore.PluginUserResult{Success: false, Error: err.Error()}
			}
			return plugincore.PluginUserResult{Success: true, Data: items}
		case "account_delete":
			deleted, err := database.DeletePluginAccount(pluginID, action.TableName, action.ID, accountUnionID, scopeAll)
			if err != nil {
				return plugincore.PluginUserResult{Success: false, Error: err.Error()}
			}
			return plugincore.PluginUserResult{Success: true, Data: map[string]interface{}{"deleted": deleted}}
		default:
			return plugincore.PluginUserResult{Success: false, Error: "未知账号动作"}
		}
	}
	authFunc := func(pluginID string, action plugincore.PluginAuthorizationAction) plugincore.PluginUserResult {
		if database == nil {
			return plugincore.PluginUserResult{Success: false, Error: "数据库不可用"}
		}
		authUnionID := strings.TrimSpace(action.UnionID)
		if authUnionID == "" {
			authUnionID = stringDefault(unionID, fmt.Sprintf("%s:%s", msg.Platform, msg.UserID))
		}
		switch action.Action {
		case "points_consume":
			if action.Amount <= 0 {
				return plugincore.PluginUserResult{Success: false, Error: "积分数量必须大于 0"}
			}
			remaining, err := database.ConsumeUserPoints(authUnionID, action.Amount)
			if err != nil {
				return plugincore.PluginUserResult{Success: false, Error: err.Error(), Data: map[string]interface{}{"points": remaining}}
			}
			return plugincore.PluginUserResult{Success: true, Data: map[string]interface{}{"points": remaining}}
		case "points_add":
			if action.Amount <= 0 {
				return plugincore.PluginUserResult{Success: false, Error: "积分数量必须大于 0"}
			}
			if !isAdmin {
				return plugincore.PluginUserResult{Success: false, Error: "仅平台管理员可操作积分"}
			}
			remaining, err := database.AddUserPoints(authUnionID, action.Amount)
			if err != nil {
				return plugincore.PluginUserResult{Success: false, Error: err.Error(), Data: map[string]interface{}{"points": remaining}}
			}
			return plugincore.PluginUserResult{Success: true, Data: map[string]interface{}{"points": remaining}}
		case "auth_check":
			item, err := database.GetPluginAuthorization(pluginID, action.TableName, authUnionID)
			if err != nil {
				return plugincore.PluginUserResult{Success: false, Error: err.Error()}
			}
			return plugincore.PluginUserResult{Success: true, Data: map[string]interface{}{"authorized": item.IsActive(time.Now()), "authorization": item}}
		case "auth_grant":
			var expiresAt *time.Time
			if strings.TrimSpace(action.ExpiresAt) != "" {
				parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(action.ExpiresAt))
				if err != nil {
					return plugincore.PluginUserResult{Success: false, Error: "授权过期时间格式无效，请使用 RFC3339"}
				}
				expiresAt = &parsed
			}
			saved, err := database.SavePluginAuthorization(&config.PluginAuthorization{PluginID: pluginID, TableName: action.TableName, UnionID: authUnionID, Status: stringDefault(action.Status, "active"), Plan: action.Plan, Source: action.Source, Metadata: action.Metadata, ExpiresAt: expiresAt})
			if err != nil {
				return plugincore.PluginUserResult{Success: false, Error: err.Error()}
			}
			return plugincore.PluginUserResult{Success: true, Data: saved}
		case "auth_revoke":
			if err := database.RevokePluginAuthorization(pluginID, action.TableName, authUnionID); err != nil {
				return plugincore.PluginUserResult{Success: false, Error: err.Error()}
			}
			return plugincore.PluginUserResult{Success: true, Data: true}
		default:
			return plugincore.PluginUserResult{Success: false, Error: "未知授权动作"}
		}
	}
	scriptFunc := func(pluginID string, action plugincore.ScriptRunAction) plugincore.PluginUserResult {
		if strings.TrimSpace(action.UnionID) == "" {
			action.UnionID = stringDefault(unionID, fmt.Sprintf("%s:%s", msg.Platform, msg.UserID))
		}
		action.PluginID = pluginID
		return r.pluginManager.RunPluginScript(filepath.Join("plugins", pluginID), action)
	}
	paymentFunc := func(pluginID string, action plugincore.PaymentWaitAction) plugincore.PluginUserResult {
		if database == nil {
			return plugincore.PluginUserResult{Success: false, Error: "数据库不可用"}
		}
		paymentUnionID := strings.TrimSpace(action.UnionID)
		if paymentUnionID == "" {
			paymentUnionID = unionID
		}
		if paymentUnionID == "" {
			return plugincore.PluginUserResult{Success: false, Error: "用户 union_id 不能为空"}
		}
		service := payment.NewService(database)
		result, err := service.WaitPay(payment.WaitPayRequest{PluginID: pluginID, Platform: msg.Platform, AdapterID: msg.AdapterID, UserID: msg.UserID, GroupID: msg.GroupID, UnionID: paymentUnionID, Subject: action.Subject, AmountRaw: action.AmountRaw, Timeout: action.Timeout, PointsUnit: pointsUnit, Methods: action.Methods, Metadata: action.Metadata, Remark: action.Remark}, payment.Interaction{Reply: replyFunc, ReplyButtons: buttonsFunc, SendImage: imageFunc, SendRich: replyRichFunc, Listen: listenTextFunc, ListenUntil: listenUntilFunc})
		if err != nil {
			return plugincore.PluginUserResult{Success: false, Error: err.Error(), Data: result}
		}
		if result.Status != "paid" {
			return plugincore.PluginUserResult{Success: false, Error: result.Message, Data: result}
		}
		return plugincore.PluginUserResult{Success: true, Error: "", Data: result}
	}

	if err := r.pluginManager.ExecutePlugin(plugin, pluginPath, messageJSON, replyFunc, imageFunc, fileFunc, listenFunc, dataViewSaver, dbFunc, fakeMessageFunc, sendMessageFunc, userFunc, adminFunc, configFunc, scheduleFunc, accountFunc, authFunc, scriptFunc, paymentFunc, buttonsFunc, replyMarkdownFunc, replyRichFunc, sendRichMessageFunc, sendImageMessageFunc, sendAudioMessageFunc, sendVideoMessageFunc, plugincore.AudioSenderFunc(audioFunc), plugincore.VideoSenderFunc(videoFunc), deleteMessageFunc, muteFunc, plugincore.PluginTaskInfo{Platform: msg.Platform, AdapterID: msg.AdapterID, UserID: msg.UserID, GroupID: msg.GroupID, UnionID: unionID, MessageID: msg.ID, Content: msg.Content}); err != nil {
		log.Printf("Failed to execute plugin %s: %v", plugin.Name, err)
		return err
	}
	if msg.Metadata["allbot_schedule_refresh"] == "true" && !scheduleRegistrationCompleted {
		return fmt.Errorf("插件 %s 定时任务刷新未完成，未收到 schedule_is_register=true 回写，请查看插件注册错误日志", plugin.ID)
	}
	return nil
}

func (r *Router) RefreshPluginSchedules(pluginID string) error {
	plugin := r.GetPlugin(pluginID)
	if plugin == nil {
		return fmt.Errorf("插件不存在: %s", pluginID)
	}
	templateName := strings.TrimSpace(plugin.Template)
	if templateName == "" && plugin.TemplateSource != nil {
		if value, ok := plugin.TemplateSource["template"].(string); ok {
			templateName = strings.TrimSpace(value)
		}
	}
	_, hasScheduleState := plugin.UserConfig[plugincore.PluginScheduleRegisteredConfigKey]
	if templateName != "nodejs_account_ql" && templateName != "python_account_ql" && !hasScheduleState {
		return nil
	}
	log.Printf("[SYSTEM] Refreshing account plugin schedules: plugin=%s template=%s", pluginID, templateName)
	message := &types.Message{Metadata: map[string]string{"allbot_schedule_refresh": "true"}}
	return r.callPlugin(plugin, message)
}

func resolveReplyTarget(adp adapter.Adapter, msg *types.Message) string {
	if msg == nil {
		return ""
	}
	if resolver, ok := adp.(adapter.ReplyTargetResolver); ok {
		if target := strings.TrimSpace(resolver.ReplyTarget(msg)); target != "" {
			return target
		}
	}
	return defaultReplyTarget(msg)
}

func defaultReplyTarget(msg *types.Message) string {
	if msg == nil {
		return ""
	}
	if msg.GroupID != "" {
		return msg.GroupID
	}
	return msg.UserID
}

func (r *Router) resolveReplyTarget(adp adapter.Adapter, msg *types.Message) string {
	target := resolveReplyTarget(adp, msg)
	if msg != nil && msg.GroupID != "" && adp != nil && adp.GetPlatform() == "qq_office" && r.groupReplyMentionDisabled() {
		return stripQQOfficeReplyMention(target)
	}
	return target
}

func (r *Router) formatReplyText(adp adapter.Adapter, msg *types.Message, text string) string {
	if msg != nil && msg.GroupID != "" && r.groupReplyMentionDisabled() {
		return text
	}
	if formatter, ok := adp.(adapter.ReplyTextFormatter); ok {
		return formatter.FormatReplyText(msg, text)
	}
	return text
}

func (r *Router) groupReplyMentionDisabled() bool {
	if r.database == nil {
		return false
	}
	settings, err := r.database.GetSystemSettings()
	return err == nil && !settings.MentionGroupReplies
}

func stripQQOfficeReplyMention(target string) string {
	parts := strings.Split(target, "|")
	kept := parts[:0]
	for _, part := range parts {
		if !strings.HasPrefix(part, "at_") {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, "|")
}

var markdownImagePattern = regexp.MustCompile(`!\[([^\]]*)\]\((<[^>]+>|[^)\s]+)([^)]*)\)`)

func (r *Router) prepareMarkdownMedia(markdown, pluginPath string) (string, func()) {
	cleanups := make([]func(), 0)
	prepared := markdownImagePattern.ReplaceAllStringFunc(markdown, func(match string) string {
		submatches := markdownImagePattern.FindStringSubmatch(match)
		if len(submatches) != 4 {
			return match
		}
		destination := submatches[2]
		wrapped := strings.HasPrefix(destination, "<") && strings.HasSuffix(destination, ">")
		pathValue := destination
		if wrapped {
			pathValue = strings.TrimSuffix(strings.TrimPrefix(pathValue, "<"), ">")
		}
		pathValue, err := url.PathUnescape(pathValue)
		if err != nil || strings.TrimSpace(pathValue) == "" || isHTTPMediaReference(pathValue) {
			return match
		}
		candidate := pathValue
		if !strings.HasPrefix(strings.ToLower(candidate), "data:") && !filepath.IsAbs(candidate) && strings.TrimSpace(pluginPath) != "" {
			candidate = filepath.Join(pluginPath, filepath.FromSlash(candidate))
		}
		resolved, cleanup := r.prepareMedia(candidate)
		if cleanup == nil || !isHTTPMediaReference(resolved) {
			if cleanup != nil {
				cleanup()
			}
			return match
		}
		cleanups = append(cleanups, cleanup)
		if wrapped {
			resolved = "<" + resolved + ">"
		}
		return strings.Replace(match, destination, resolved, 1)
	})
	if len(cleanups) == 0 {
		return prepared, nil
	}
	return prepared, func() {
		for _, cleanup := range cleanups {
			cleanup()
		}
	}
}

func isHTTPMediaReference(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	return strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://")
}

func sendMarkdownWithFallback(adp adapter.Adapter, target string, markdown string) error {
	markdown = strings.TrimSpace(markdown)
	if markdown == "" {
		return fmt.Errorf("消息内容不能为空")
	}
	if sender, ok := adp.(adapter.MarkdownSender); ok {
		return sender.SendMarkdown(target, markdown)
	}
	return adp.SendMessage(target, utils.MarkdownToPlainText(markdown))
}

func sendReplyMarkdownWithFallback(adp adapter.Adapter, msg *types.Message, target string, markdown string, formatters ...func(string) string) error {
	markdown = strings.TrimSpace(markdown)
	if markdown == "" {
		return fmt.Errorf("消息内容不能为空")
	}
	if sender, ok := adp.(adapter.MarkdownSender); ok {
		return sender.SendMarkdown(target, markdown)
	}
	return adp.SendMessage(target, replyTextFormatter(adp, msg, utils.MarkdownToPlainText(markdown), formatters...))
}

func sendReplyButtonsWithFallback(adp adapter.Adapter, msg *types.Message, target string, text string, buttons [][]types.ButtonOption, formatters ...func(string) string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("消息内容不能为空")
	}
	if sender, ok := adp.(adapter.ButtonSender); ok {
		if err := sender.SendButtons(target, text, buttons); !errors.Is(err, adapter.ErrUnsupported) {
			return err
		}
	}
	return adp.SendMessage(target, replyTextFormatter(adp, msg, text, formatters...))
}

func sendRichWithFallback(adp adapter.Adapter, target string, message types.RichMessage) error {
	message.Parts = utils.RichMessageParts(message)
	if strings.TrimSpace(message.FallbackText) == "" && len(message.Parts) == 0 {
		return fmt.Errorf("消息内容不能为空")
	}
	if richSender, ok := adp.(adapter.RichMessageSender); ok && strings.TrimSpace(message.Prefer) != "markdown" && strings.TrimSpace(message.Prefer) != "split" {
		if err := richSender.SendRichMessage(target, message); err == nil {
			return nil
		}
	}
	platform := ""
	if adp != nil {
		platform = adp.GetPlatform()
	}
	if platform == "qq" && strings.TrimSpace(message.Prefer) != "markdown" && strings.TrimSpace(message.Prefer) != "split" {
		text := utils.RichMessageToCQ(message)
		if text != "" {
			return adp.SendMessage(target, text)
		}
	}
	if markdownSender, ok := adp.(adapter.MarkdownSender); ok && strings.TrimSpace(message.Prefer) != "split" && !isPlainRichFallbackPlatform(platform) && !isSplitRichFallbackPlatform(platform) {
		if markdown := utils.RichMessageToMarkdown(message); markdown != "" {
			if err := markdownSender.SendMarkdown(target, markdown); err == nil {
				return nil
			}
		}
	}
	return sendRichSplitFallback(adp, target, message, nil)
}

func sendReplyRichWithFallback(adp adapter.Adapter, msg *types.Message, target string, message types.RichMessage, formatters ...func(string) string) error {
	formatter := func(text string) string { return replyTextFormatter(adp, msg, text, formatters...) }
	message.Parts = utils.RichMessageParts(message)
	if strings.TrimSpace(message.FallbackText) == "" && len(message.Parts) == 0 {
		return fmt.Errorf("消息内容不能为空")
	}
	if richSender, ok := adp.(adapter.RichMessageSender); ok && strings.TrimSpace(message.Prefer) != "markdown" && strings.TrimSpace(message.Prefer) != "split" {
		if err := richSender.SendRichMessage(target, message); err == nil {
			return nil
		}
	}
	platform := ""
	if adp != nil {
		platform = adp.GetPlatform()
	}
	if platform == "qq" && strings.TrimSpace(message.Prefer) != "markdown" && strings.TrimSpace(message.Prefer) != "split" {
		text := utils.RichMessageToCQ(message)
		if text != "" {
			return adp.SendMessage(target, formatter(text))
		}
	}
	if markdownSender, ok := adp.(adapter.MarkdownSender); ok && strings.TrimSpace(message.Prefer) != "split" && !isPlainRichFallbackPlatform(platform) && !isSplitRichFallbackPlatform(platform) {
		if markdown := utils.RichMessageToMarkdown(message); markdown != "" {
			if err := markdownSender.SendMarkdown(target, markdown); err == nil {
				return nil
			}
		}
	}
	return sendRichSplitFallback(adp, target, message, formatter)
}

func replyTextFormatter(adp adapter.Adapter, msg *types.Message, text string, formatters ...func(string) string) string {
	if len(formatters) > 0 && formatters[0] != nil {
		return formatters[0](text)
	}
	return formatReplyText(adp, msg, text)
}

func formatReplyText(adp adapter.Adapter, msg *types.Message, text string) string {
	if formatter, ok := adp.(adapter.ReplyTextFormatter); ok {
		return formatter.FormatReplyText(msg, text)
	}
	return text
}

func sendRichSplitFallback(adp adapter.Adapter, target string, message types.RichMessage, textFormatter func(string) string) error {
	platform := ""
	if adp != nil {
		platform = adp.GetPlatform()
	}
	if isPlainRichFallbackPlatform(platform) || (strings.TrimSpace(message.FallbackText) != "" && !isSplitRichFallbackPlatform(platform)) {
		return sendRichPlainFallback(adp, target, message, textFormatter)
	}
	var textBuffer strings.Builder
	flushText := func() error {
		text := strings.TrimSpace(textBuffer.String())
		textBuffer.Reset()
		if text == "" {
			return nil
		}
		if textFormatter != nil {
			text = textFormatter(text)
		}
		return adp.SendMessage(target, text)
	}
	for _, part := range message.Parts {
		switch part.Type {
		case "text":
			textBuffer.WriteString(part.Text)
		case "markdown":
			textBuffer.WriteString(utils.MarkdownToPlainText(part.Markdown))
		case "image":
			if part.URL == "" {
				continue
			}
			if err := flushText(); err != nil {
				return err
			}
			if err := adp.SendImage(target, part.URL); err != nil {
				fallback := types.RichMessage{Parts: []types.RichMessagePart{part}}
				if err := sendRichPlainFallback(adp, target, fallback, textFormatter); err != nil {
					return err
				}
			}
		}
	}
	return flushText()
}

func sendRichPlainFallback(adp adapter.Adapter, target string, message types.RichMessage, textFormatter func(string) string) error {
	text := utils.RichMessageToPlainText(message)
	if strings.TrimSpace(text) == "" {
		return nil
	}
	if textFormatter != nil {
		text = textFormatter(text)
	}
	return adp.SendMessage(target, text)
}

func isPlainRichFallbackPlatform(platform string) bool {
	return strings.EqualFold(platform, "wechat_official")
}

func isSplitRichFallbackPlatform(platform string) bool {
	return strings.EqualFold(platform, "feishu")
}

func resolveSendTarget(adp adapter.Adapter, userID string, groupID string) string {
	if resolver, ok := adp.(adapter.SendTargetResolver); ok {
		if target := strings.TrimSpace(resolver.SendTarget(userID, groupID)); target != "" {
			return target
		}
	}
	if groupID != "" {
		return groupID
	}
	return userID
}

func (r *Router) dispatchFakeMessage(pluginID string, action plugincore.FakeMessageAction) error {
	platform := strings.TrimSpace(action.Platform)
	adapterID := strings.TrimSpace(action.AdapterID)
	userID := strings.TrimSpace(action.UserID)
	groupID := strings.TrimSpace(action.GroupID)
	content := strings.TrimSpace(action.Content)
	if platform == "" && adapterID == "" {
		return fmt.Errorf("平台不能为空")
	}
	if userID == "" {
		return fmt.Errorf("用户 ID 不能为空")
	}
	if content == "" {
		return fmt.Errorf("消息内容不能为空")
	}

	resolvedPlatform, resolvedAdapterID, adapterRemark, adapterDescription, err := r.resolveAdapterInfo(platform, adapterID)
	if err != nil {
		return err
	}
	platform = resolvedPlatform
	adapterID = resolvedAdapterID
	if platform == "" {
		return fmt.Errorf("平台不能为空")
	}
	userID, groupID = r.normalizeFakeMessageIdentity(platform, userID, groupID)
	msg := &types.Message{
		ID:        fmt.Sprintf("fake-%s-%d", pluginID, time.Now().UnixNano()),
		Platform:  platform,
		AdapterID: adapterID,
		UserID:    userID,
		GroupID:   groupID,
		Content:   content,
		Metadata: map[string]string{
			"fake":               "true",
			"fake_source_plugin": pluginID,
		},
	}
	if platform == "qq_office" && groupID != "" {
		msg.Metadata["qq_office_group_openid"] = groupID
		msg.Metadata["qq_office_member_openid"] = userID
	}
	if adapterID != "" {
		msg.Metadata["adapter_id"] = adapterID
		msg.Metadata["adapter_platform"] = platform
		msg.Metadata["adapter_remark"] = adapterRemark
		msg.Metadata["adapter_description"] = adapterDescription
	}
	log.Printf("[SYSTEM] Plugin %s fake message: platform=%s adapter_id=%s user=%s group=%s content=%s", pluginID, platform, adapterID, userID, groupID, content)
	go r.HandleMessage(msg)
	return nil
}

func (r *Router) normalizeFakeMessageIdentity(platform, userID, groupID string) (string, string) {
	if strings.EqualFold(strings.TrimSpace(platform), "qq_office") {
		groupID = strings.TrimPrefix(groupID, "group_")
	}
	r.mu.RLock()
	database := r.database
	r.mu.RUnlock()
	if database == nil {
		return userID, groupID
	}
	if _, err := database.GetUserAccount(platform, userID); err == nil {
		return userID, groupID
	}
	accounts, err := database.ListUserAccountsByUnionID(userID)
	if err != nil {
		return userID, groupID
	}
	for _, account := range accounts {
		if account != nil && strings.EqualFold(strings.TrimSpace(account.Platform), strings.TrimSpace(platform)) {
			return account.UserID, groupID
		}
	}
	return userID, groupID
}

func (r *Router) DispatchFakeMessage(pluginID string, platform string, userID string, groupID string, content string) error {
	return r.DispatchFakeMessageWithAdapter(pluginID, platform, "", userID, groupID, content)
}

func (r *Router) DispatchFakeMessageWithAdapter(pluginID string, platform string, adapterID string, userID string, groupID string, content string) error {
	return r.dispatchFakeMessage(pluginID, plugincore.FakeMessageAction{Platform: platform, AdapterID: adapterID, UserID: userID, GroupID: groupID, Content: content})
}

func (r *Router) NotifyScriptTaskTimeout(notification plugincore.ScriptTimeoutNotification) {
	r.mu.RLock()
	database := r.database
	r.mu.RUnlock()
	if database == nil {
		log.Printf("[SYSTEM] 脚本任务超时通知跳过：数据库不可用 log_id=%d", notification.LogID)
		return
	}
	settings, err := database.GetScriptTaskSettings()
	if err != nil {
		log.Printf("[SYSTEM] 读取脚本任务通知设置失败：%v", err)
		return
	}
	if !settings.TimeoutNotifyAdminEnabled {
		return
	}
	item, err := database.GetScriptRunLog(notification.LogID)
	if err != nil || item == nil {
		log.Printf("[SYSTEM] 读取脚本任务超时日志失败：log_id=%d err=%v", notification.LogID, err)
		return
	}
	admins, err := r.startedPlatformAdmins("")
	if err != nil || len(admins) == 0 {
		log.Printf("[SYSTEM] 脚本任务超时通知无可触达管理员：log_id=%d err=%v", notification.LogID, err)
		return
	}
	text := formatScriptTaskTimeoutNotification(item, notification)
	for _, admin := range admins {
		action := plugincore.SendMessageAction{Platform: admin["platform"], AdapterID: admin["adapter_id"], UserID: admin["user_id"], Text: text}
		if unionID := strings.TrimSpace(admin["union_id"]); unionID != "" {
			action.UnionID = unionID
		}
		if err := r.sendPluginMessage(item.PluginID, action); err != nil {
			log.Printf("[SYSTEM] 脚本任务超时通知发送失败：log_id=%d platform=%s user=%s err=%v", notification.LogID, action.Platform, action.UserID, err)
			continue
		}
		return
	}
	log.Printf("[SYSTEM] 脚本任务超时通知全部发送失败：log_id=%d", notification.LogID)
}

func formatScriptTaskTimeoutNotification(item *config.ScriptRunLog, notification plugincore.ScriptTimeoutNotification) string {
	return fmt.Sprintf("脚本任务运行超时，已自动停止\n\n任务ID：%d\n插件：%s\n脚本：%s\n运行模式：%s\n运行环境：%s / %s\n用户：%s\n超时时间：%d 秒\n开始时间：%s\n结束时间：%s\n错误：%s",
		item.ID,
		valueOrDash(item.PluginID),
		valueOrDash(item.ScriptPath),
		valueOrDash(item.RunMode),
		valueOrDash(item.Runtime),
		valueOrDash(item.RuntimeProfile),
		valueOrDash(item.UnionID),
		notification.TimeoutSeconds,
		formatLocalTime(item.StartedAt),
		formatLocalTime(notification.FinishedAt),
		valueOrDash(notification.Error),
	)
}

func (r *Router) NotifyPluginTaskTimeout(notification plugincore.PluginTaskTimeoutNotification) {
	r.mu.RLock()
	database := r.database
	r.mu.RUnlock()
	if database == nil {
		log.Printf("[SYSTEM] 插件任务超时通知跳过：数据库不可用 log_id=%d", notification.LogID)
		return
	}
	settings, err := database.GetPluginTaskSettings()
	if err != nil {
		log.Printf("[SYSTEM] 读取插件任务通知设置失败：%v", err)
		return
	}
	if !settings.TimeoutNotifyAdminEnabled {
		return
	}
	item, err := database.GetPluginTaskLog(notification.LogID)
	if err != nil || item == nil {
		log.Printf("[SYSTEM] 读取插件任务超时日志失败：log_id=%d err=%v", notification.LogID, err)
		return
	}
	admins, err := r.startedPlatformAdmins("")
	if err != nil || len(admins) == 0 {
		log.Printf("[SYSTEM] 插件任务超时通知无可触达管理员：log_id=%d err=%v", notification.LogID, err)
		return
	}
	text := formatPluginTaskTimeoutNotification(item, notification)
	for _, admin := range admins {
		action := plugincore.SendMessageAction{Platform: admin["platform"], AdapterID: admin["adapter_id"], UserID: admin["user_id"], Text: text}
		if unionID := strings.TrimSpace(admin["union_id"]); unionID != "" {
			action.UnionID = unionID
		}
		if err := r.sendPluginMessage(item.PluginID, action); err != nil {
			log.Printf("[SYSTEM] 插件任务超时通知发送失败：log_id=%d platform=%s user=%s err=%v", notification.LogID, action.Platform, action.UserID, err)
			continue
		}
		return
	}
	log.Printf("[SYSTEM] 插件任务超时通知全部发送失败：log_id=%d", notification.LogID)
}

func formatPluginTaskTimeoutNotification(item *config.PluginTaskLog, notification plugincore.PluginTaskTimeoutNotification) string {
	return fmt.Sprintf("插件任务运行超时，已自动停止\n\n任务ID：%d\n插件：%s\n平台：%s\n用户：%s\n消息：%s\n超时时间：%d 秒\n开始时间：%s\n结束时间：%s\n错误：%s",
		item.ID,
		valueOrDash(item.PluginID),
		valueOrDash(item.Platform),
		valueOrDash(item.UserID),
		valueOrDash(item.Content),
		notification.TimeoutSeconds,
		formatLocalTime(item.StartedAt),
		formatLocalTime(notification.FinishedAt),
		valueOrDash(notification.Error),
	)
}

func valueOrDash(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "-"
	}
	return value
}

func formatLocalTime(value time.Time) string {
	if value.IsZero() {
		return "-"
	}
	return value.Local().Format("2006-01-02 15:04:05")
}

func (r *Router) SendPluginMessage(pluginID string, action plugincore.SendMessageAction) plugincore.PluginUserResult {
	if err := r.sendPluginMessage(pluginID, action); err != nil {
		return plugincore.PluginUserResult{Success: false, Error: err.Error()}
	}
	return plugincore.PluginUserResult{Success: true, Data: true}
}

func (r *Router) SendPluginImageMessage(pluginID string, action plugincore.ImageMessageAction) plugincore.PluginUserResult {
	if err := r.sendPluginImageMessage(pluginID, action); err != nil {
		return plugincore.PluginUserResult{Success: false, Error: err.Error()}
	}
	return plugincore.PluginUserResult{Success: true, Data: true}
}

func (r *Router) SendPluginAudioMessage(pluginID string, action plugincore.AudioMessageAction) plugincore.PluginUserResult {
	if err := r.sendPluginMediaMessage(pluginID, action.Platform, action.AdapterID, action.UserID, action.GroupID, action.UnionID, action.URL, "音频", func(adp adapter.Adapter, target, mediaURL string) error {
		sender, ok := adp.(adapter.AudioSender)
		if !ok {
			return adapter.ErrUnsupported
		}
		return sender.SendAudio(target, mediaURL)
	}); err != nil {
		return plugincore.PluginUserResult{Success: false, Error: err.Error()}
	}
	return plugincore.PluginUserResult{Success: true, Data: true}
}

func (r *Router) SendPluginVideoMessage(pluginID string, action plugincore.VideoMessageAction) plugincore.PluginUserResult {
	if err := r.sendPluginMediaMessage(pluginID, action.Platform, action.AdapterID, action.UserID, action.GroupID, action.UnionID, action.URL, "视频", func(adp adapter.Adapter, target, mediaURL string) error {
		sender, ok := adp.(adapter.VideoSender)
		if !ok {
			return adapter.ErrUnsupported
		}
		return sender.SendVideo(target, mediaURL)
	}); err != nil {
		return plugincore.PluginUserResult{Success: false, Error: err.Error()}
	}
	return plugincore.PluginUserResult{Success: true, Data: true}
}

func (r *Router) SendPluginRichMessage(pluginID string, action plugincore.RichMessageAction) plugincore.PluginUserResult {
	return r.sendPluginRichMessage(pluginID, action)
}

func (r *Router) ExecutePluginDBAction(pluginID string, action plugincore.PluginDBAction) plugincore.PluginDBResult {
	r.mu.RLock()
	database := r.database
	r.mu.RUnlock()
	return executePluginDBAction(database, pluginID, action)
}

func (r *Router) sendPluginMessage(pluginID string, action plugincore.SendMessageAction) error {
	platform := strings.TrimSpace(action.Platform)
	adapterID := strings.TrimSpace(action.AdapterID)
	userID := strings.TrimSpace(action.UserID)
	groupID := strings.TrimSpace(action.GroupID)
	unionID := strings.TrimSpace(action.UnionID)
	text := strings.TrimSpace(action.Text)
	if text == "" {
		return fmt.Errorf("消息内容不能为空")
	}
	if platform == "" && adapterID == "" && unionID == "" {
		return fmt.Errorf("平台不能为空")
	}
	if userID == "" && groupID == "" && unionID == "" {
		return fmt.Errorf("用户 ID 和群组 ID 不能同时为空")
	}
	if unionID != "" && groupID == "" {
		if adapterID != "" {
			resolvedPlatform, _, _, _, _, err := r.resolveSendAdapterInfo(platform, adapterID)
			if err != nil {
				return err
			}
			platform = resolvedPlatform
		}
		sent, err := r.sendPluginMessageToUnion(pluginID, unionID, platform, adapterID, text)
		if sent {
			return nil
		}
		if err != nil {
			return err
		}
		if (platform == "" && adapterID == "") || userID == "" {
			return fmt.Errorf("UnionID %s 没有可用平台账号", unionID)
		}
	}
	resolvedPlatform, resolvedAdapterID, _, _, adp, err := r.resolveSendAdapterInfo(platform, adapterID)
	if err != nil {
		return err
	}
	platform = resolvedPlatform
	adapterID = resolvedAdapterID
	if platform == "" {
		return fmt.Errorf("平台不能为空")
	}
	if adp == nil {
		return fmt.Errorf("适配器不存在: %s", platform)
	}
	target := resolveSendTarget(adp, userID, groupID)
	log.Printf("[SYSTEM] Plugin %s send message: platform=%s adapter_id=%s user=%s group=%s text=%s", pluginID, platform, adapterID, userID, groupID, text)
	return adp.SendMessage(target, text)
}

func (r *Router) sendPluginImageMessage(pluginID string, action plugincore.ImageMessageAction) error {
	platform := strings.TrimSpace(action.Platform)
	adapterID := strings.TrimSpace(action.AdapterID)
	userID := strings.TrimSpace(action.UserID)
	groupID := strings.TrimSpace(action.GroupID)
	unionID := strings.TrimSpace(action.UnionID)
	imageURL := strings.TrimSpace(action.URL)
	if imageURL == "" {
		return fmt.Errorf("图片地址不能为空")
	}
	if platform == "" && adapterID == "" && unionID == "" {
		return fmt.Errorf("平台不能为空")
	}
	if userID == "" && groupID == "" && unionID == "" {
		return fmt.Errorf("用户 ID 和群组 ID 不能同时为空")
	}
	if unionID != "" && groupID == "" {
		if adapterID != "" {
			resolvedPlatform, _, _, _, _, err := r.resolveSendAdapterInfo(platform, adapterID)
			if err != nil {
				return err
			}
			platform = resolvedPlatform
		}
		sent, err := r.sendPluginImageMessageToUnion(pluginID, unionID, platform, adapterID, imageURL)
		if sent {
			return nil
		}
		if err != nil {
			return err
		}
		if (platform == "" && adapterID == "") || userID == "" {
			return fmt.Errorf("UnionID %s 没有可用平台账号", unionID)
		}
	}
	resolvedPlatform, resolvedAdapterID, _, _, adp, err := r.resolveSendAdapterInfo(platform, adapterID)
	if err != nil {
		return err
	}
	platform = resolvedPlatform
	adapterID = resolvedAdapterID
	if platform == "" {
		return fmt.Errorf("平台不能为空")
	}
	if adp == nil {
		return fmt.Errorf("适配器不存在: %s", platform)
	}
	target := resolveSendTarget(adp, userID, groupID)
	log.Printf("[SYSTEM] Plugin %s send image message: platform=%s adapter_id=%s user=%s group=%s", pluginID, platform, adapterID, userID, groupID)
	resolved, cleanup := r.prepareMedia(imageURL)
	err = adp.SendImage(target, resolved)
	if err == nil && cleanup != nil {
		cleanup()
	}
	if err != nil {
		log.Printf("[SYSTEM] Plugin %s send image failed: %v", pluginID, err)
	}
	return err
}

func (r *Router) sendPluginMediaMessage(pluginID, platform, adapterID, userID, groupID, unionID, mediaURL, mediaName string, send func(adapter.Adapter, string, string) error) error {
	platform = strings.TrimSpace(platform)
	adapterID = strings.TrimSpace(adapterID)
	userID = strings.TrimSpace(userID)
	groupID = strings.TrimSpace(groupID)
	unionID = strings.TrimSpace(unionID)
	mediaURL = strings.TrimSpace(mediaURL)
	if mediaURL == "" {
		return fmt.Errorf("%s地址不能为空", mediaName)
	}
	if platform == "" && adapterID == "" && unionID == "" {
		return fmt.Errorf("平台不能为空")
	}
	if userID == "" && groupID == "" && unionID == "" {
		return fmt.Errorf("用户 ID 和群组 ID 不能同时为空")
	}
	if unionID != "" && groupID == "" {
		if adapterID != "" {
			resolvedPlatform, _, _, _, _, err := r.resolveSendAdapterInfo(platform, adapterID)
			if err != nil {
				return err
			}
			platform = resolvedPlatform
		}
		sent, err := r.sendPluginActionToUnion(pluginID, unionID, platform, adapterID, strings.ToLower(mediaName), func(account *config.UserAccount, currentAdapterID string) error {
			return r.sendPluginMediaMessage(pluginID, account.Platform, currentAdapterID, account.UserID, "", "", mediaURL, mediaName, send)
		})
		if sent {
			return nil
		}
		if err != nil {
			return err
		}
		if (platform == "" && adapterID == "") || userID == "" {
			return fmt.Errorf("UnionID %s 没有可用平台账号", unionID)
		}
	}
	resolvedPlatform, resolvedAdapterID, _, _, adp, err := r.resolveSendAdapterInfo(platform, adapterID)
	if err != nil {
		return err
	}
	platform = resolvedPlatform
	adapterID = resolvedAdapterID
	if platform == "" {
		return fmt.Errorf("平台不能为空")
	}
	if adp == nil {
		return fmt.Errorf("适配器不存在: %s", platform)
	}
	target := resolveSendTarget(adp, userID, groupID)
	log.Printf("[SYSTEM] Plugin %s send %s message: platform=%s adapter_id=%s user=%s group=%s", pluginID, mediaName, platform, adapterID, userID, groupID)
	resolved, cleanup := r.prepareMedia(mediaURL)
	err = send(adp, target, resolved)
	if err == nil && cleanup != nil {
		cleanup()
	}
	if err != nil {
		log.Printf("[SYSTEM] Plugin %s send %s failed: %v", pluginID, mediaName, err)
	}
	return err
}

func (r *Router) sendPluginRichMessage(pluginID string, action plugincore.RichMessageAction) plugincore.PluginUserResult {
	platform := strings.TrimSpace(action.Platform)
	adapterID := strings.TrimSpace(action.AdapterID)
	userID := strings.TrimSpace(action.UserID)
	groupID := strings.TrimSpace(action.GroupID)
	unionID := strings.TrimSpace(action.UnionID)
	message := types.RichMessage{Parts: action.Parts, FallbackText: action.FallbackText, Prefer: action.Prefer}
	message.Parts = utils.RichMessageParts(message)
	if strings.TrimSpace(message.FallbackText) == "" && len(message.Parts) == 0 {
		return plugincore.PluginUserResult{Success: false, Error: "消息内容不能为空"}
	}
	if platform == "" && adapterID == "" && unionID == "" {
		return plugincore.PluginUserResult{Success: false, Error: "平台不能为空"}
	}
	if userID == "" && groupID == "" && unionID == "" {
		return plugincore.PluginUserResult{Success: false, Error: "用户 ID 和群组 ID 不能同时为空"}
	}
	if unionID != "" && groupID == "" {
		if adapterID != "" {
			resolvedPlatform, _, _, _, _, err := r.resolveSendAdapterInfo(platform, adapterID)
			if err != nil {
				return plugincore.PluginUserResult{Success: false, Error: err.Error()}
			}
			platform = resolvedPlatform
		}
		sent, err := r.sendPluginRichMessageToUnion(pluginID, unionID, platform, adapterID, message)
		if sent {
			return plugincore.PluginUserResult{Success: true, Data: true}
		}
		if err != nil {
			return plugincore.PluginUserResult{Success: false, Error: err.Error()}
		}
		if (platform == "" && adapterID == "") || userID == "" {
			return plugincore.PluginUserResult{Success: false, Error: fmt.Sprintf("UnionID %s 没有可用平台账号", unionID)}
		}
	}
	resolvedPlatform, resolvedAdapterID, _, _, adp, err := r.resolveSendAdapterInfo(platform, adapterID)
	if err != nil {
		return plugincore.PluginUserResult{Success: false, Error: err.Error()}
	}
	platform = resolvedPlatform
	adapterID = resolvedAdapterID
	if platform == "" {
		return plugincore.PluginUserResult{Success: false, Error: "平台不能为空"}
	}
	if adp == nil {
		return plugincore.PluginUserResult{Success: false, Error: fmt.Sprintf("适配器不存在: %s", platform)}
	}
	target := resolveSendTarget(adp, userID, groupID)
	log.Printf("[SYSTEM] Plugin %s send rich message: platform=%s adapter_id=%s user=%s group=%s parts=%d", pluginID, platform, adapterID, userID, groupID, len(message.Parts))
	message, cleanup := r.prepareRichMedia(message)
	err = sendRichWithFallback(adp, target, message)
	if err != nil {
		log.Printf("[SYSTEM] Plugin %s send rich message failed: %v", pluginID, err)
		return plugincore.PluginUserResult{Success: false, Error: err.Error()}
	}
	if cleanup != nil {
		cleanup()
	}
	return plugincore.PluginUserResult{Success: true, Data: true}
}

func (r *Router) sendPluginImageMessageToUnion(pluginID, unionID, platform, adapterID, imageURL string) (bool, error) {
	return r.sendPluginActionToUnion(pluginID, unionID, platform, adapterID, "image", func(account *config.UserAccount, currentAdapterID string) error {
		return r.sendPluginImageMessage(pluginID, plugincore.ImageMessageAction{Platform: account.Platform, AdapterID: currentAdapterID, UserID: account.UserID, URL: imageURL})
	})
}

func (r *Router) sendPluginRichMessageToUnion(pluginID, unionID, platform, adapterID string, message types.RichMessage) (bool, error) {
	return r.sendPluginActionToUnion(pluginID, unionID, platform, adapterID, "rich", func(account *config.UserAccount, currentAdapterID string) error {
		result := r.sendPluginRichMessage(pluginID, plugincore.RichMessageAction{Platform: account.Platform, AdapterID: currentAdapterID, UserID: account.UserID, Parts: message.Parts, FallbackText: message.FallbackText, Prefer: message.Prefer})
		if !result.Success {
			return fmt.Errorf("%s", result.Error)
		}
		return nil
	})
}

func (r *Router) sendPluginMessageToUnion(pluginID, unionID, platform, adapterID, text string) (bool, error) {
	return r.sendPluginActionToUnion(pluginID, unionID, platform, adapterID, "text", func(account *config.UserAccount, currentAdapterID string) error {
		return r.sendPluginMessage(pluginID, plugincore.SendMessageAction{Platform: account.Platform, AdapterID: currentAdapterID, UserID: account.UserID, Text: text})
	})
}

func (r *Router) sendPluginActionToUnion(pluginID, unionID, platform, adapterID, kind string, send func(*config.UserAccount, string) error) (bool, error) {
	platform = strings.TrimSpace(platform)
	adapterID = strings.TrimSpace(adapterID)
	r.mu.RLock()
	database := r.database
	r.mu.RUnlock()
	if database == nil {
		return false, nil
	}
	accounts, err := database.ListUserAccountsByUnionID(unionID)
	if err != nil {
		log.Printf("[SYSTEM] Plugin %s load union accounts failed: union=%s err=%v", pluginID, unionID, err)
		return false, err
	}
	platforms := unionNotifyPlatforms(accounts, platform)
	if len(platforms) == 0 {
		return false, nil
	}
	var lastErr error
	for _, scope := range platforms {
		for _, account := range accounts {
			if account == nil || account.Platform == "" || account.UserID == "" || account.Platform != scope {
				continue
			}
			currentAdapterID := ""
			if scope == platform {
				currentAdapterID = adapterID
			}
			if err := send(account, currentAdapterID); err != nil {
				log.Printf("[SYSTEM] Plugin %s union %s notify failed: union=%s platform=%s user=%s err=%v", pluginID, kind, unionID, account.Platform, account.UserID, err)
				lastErr = err
				continue
			}
			return true, nil
		}
	}
	if lastErr != nil {
		return false, lastErr
	}
	return false, fmt.Errorf("UnionID %s 没有可用平台账号", unionID)
}

func unionNotifyPlatforms(accounts []*config.UserAccount, preferred string) []string {
	seen := make(map[string]bool)
	platforms := make([]string, 0, len(accounts))
	add := func(platform string) {
		platform = strings.TrimSpace(platform)
		if platform == "" || seen[platform] {
			return
		}
		seen[platform] = true
		platforms = append(platforms, platform)
	}
	add(preferred)
	for _, account := range accounts {
		if account != nil {
			add(account.Platform)
		}
	}
	return platforms
}

func (r *Router) resolveAdapterInfo(platform string, adapterID string) (string, string, string, string, error) {
	platform = strings.TrimSpace(platform)
	adapterID = strings.TrimSpace(adapterID)
	r.mu.RLock()
	database := r.database
	r.mu.RUnlock()
	if database == nil {
		return platform, adapterID, "", "", nil
	}
	if adapterID != "" {
		id, err := strconv.ParseInt(adapterID, 10, 64)
		if err != nil || id <= 0 {
			return "", "", "", "", fmt.Errorf("适配器 ID 无效: %s", adapterID)
		}
		item, err := database.GetAdapterByID(id)
		if err != nil {
			return "", "", "", "", fmt.Errorf("加载适配器失败: %w", err)
		}
		if item == nil || !item.Enabled {
			return "", "", "", "", fmt.Errorf("适配器不存在或未启用: %s", adapterID)
		}
		if platform != "" && item.Platform != platform {
			return "", "", "", "", fmt.Errorf("适配器 %s 属于 %s，不属于 %s", adapterID, item.Platform, platform)
		}
		return item.Platform, adapterID, strings.TrimSpace(item.Remark), strings.TrimSpace(item.Description), nil
	}
	adapters, err := database.GetAllAdapters()
	if err != nil {
		log.Printf("[SYSTEM] Load adapter info failed: %v", err)
		return platform, "", "", "", nil
	}
	for _, item := range adapters {
		if item != nil && item.Enabled && item.Platform == platform {
			return platform, strconv.FormatInt(item.ID, 10), strings.TrimSpace(item.Remark), strings.TrimSpace(item.Description), nil
		}
	}
	return platform, "", "", "", nil
}

func (r *Router) resolveSendAdapterInfo(platform string, adapterID string) (string, string, string, string, adapter.Adapter, error) {
	platform = strings.TrimSpace(platform)
	adapterID = strings.TrimSpace(adapterID)
	r.mu.RLock()
	database := r.database
	r.mu.RUnlock()
	if database == nil {
		resolvedPlatform, resolvedAdapterID, remark, description, err := r.resolveAdapterInfo(platform, adapterID)
		if err != nil {
			return "", "", "", "", nil, err
		}
		msg := &types.Message{Platform: resolvedPlatform, AdapterID: resolvedAdapterID, Metadata: map[string]string{}}
		if resolvedAdapterID != "" {
			msg.Metadata["adapter_id"] = resolvedAdapterID
		}
		adp := r.getAdapterForMessage(msg)
		if adp == nil && resolvedAdapterID != "" {
			adp = r.getAdapterForMessage(&types.Message{Platform: resolvedPlatform})
		}
		return resolvedPlatform, resolvedAdapterID, remark, description, adp, nil
	}
	if adapterID != "" {
		id, err := strconv.ParseInt(adapterID, 10, 64)
		if err != nil || id <= 0 {
			return "", "", "", "", nil, fmt.Errorf("适配器 ID 无效: %s", adapterID)
		}
		item, err := database.GetAdapterByID(id)
		if err != nil {
			return "", "", "", "", nil, fmt.Errorf("加载适配器失败: %w", err)
		}
		if item == nil || !item.Enabled {
			return "", "", "", "", nil, fmt.Errorf("适配器不存在或未启用: %s", adapterID)
		}
		if platform != "" && item.Platform != platform {
			return "", "", "", "", nil, fmt.Errorf("适配器 %s 属于 %s，不属于 %s", adapterID, item.Platform, platform)
		}
		adp := r.getRunningAdapterByID(item.Platform, adapterID)
		if adp == nil {
			return "", "", "", "", nil, fmt.Errorf("适配器未运行: %s", adapterID)
		}
		return item.Platform, adapterID, strings.TrimSpace(item.Remark), strings.TrimSpace(item.Description), adp, nil
	}
	if platform == "" {
		return "", "", "", "", nil, fmt.Errorf("平台不能为空")
	}
	adapters, err := database.GetAllAdapters()
	if err != nil {
		return "", "", "", "", nil, fmt.Errorf("加载适配器失败: %w", err)
	}
	for _, item := range adapters {
		if item == nil || !item.Enabled || item.Platform != platform {
			continue
		}
		idText := strconv.FormatInt(item.ID, 10)
		adp := r.getRunningAdapterByID(platform, idText)
		if adp != nil {
			return platform, idText, strings.TrimSpace(item.Remark), strings.TrimSpace(item.Description), adp, nil
		}
	}
	return "", "", "", "", nil, fmt.Errorf("平台没有运行中的适配器: %s", platform)
}

func (r *Router) getRunningAdapterByID(platform string, adapterID string) adapter.Adapter {
	adapterID = strings.TrimSpace(adapterID)
	if adapterID == "" {
		return nil
	}
	r.mu.RLock()
	messageGetter := r.messageGetter
	r.mu.RUnlock()
	if messageGetter == nil {
		return nil
	}
	return messageGetter(&types.Message{Platform: platform, AdapterID: adapterID, Metadata: map[string]string{"adapter_id": adapterID}})
}

func executePluginDBAction(database *config.Database, pluginID string, action plugincore.PluginDBAction) plugincore.PluginDBResult {
	if database == nil {
		return plugincore.PluginDBResult{Success: false, Error: "数据库不可用"}
	}
	if isPluginSystemSettingsAction(action) {
		if action.Action == "db_query" {
			return plugincore.PluginDBResult{Success: true, Data: "123456"}
		}
		return plugincore.PluginDBResult{Success: false, Error: "插件禁止访问 system_settings 表"}
	}

	var data interface{}
	var err error
	switch action.Action {
	case "db_create_table":
		data, err = database.EnsurePluginTable(pluginID, action.Table, action.Columns)
	case "db_query":
		query := action.Query
		if query.Table == "" {
			query.Table = action.Table
		}
		data, err = database.QueryPluginRows(pluginID, query)
	case "db_insert":
		data, err = database.InsertPluginRow(pluginID, action.Table, action.Values)
	case "db_update":
		err = database.UpdatePluginRow(pluginID, action.Table, action.RowID, action.Values)
	case "db_delete":
		err = database.DeletePluginRow(pluginID, action.Table, action.RowID)
	case "db_clear":
		err = database.ClearPluginTable(pluginID, action.Table)
	default:
		err = fmt.Errorf("不支持的数据库动作: %s", action.Action)
	}
	if err != nil {
		return plugincore.PluginDBResult{Success: false, Error: err.Error()}
	}
	return plugincore.PluginDBResult{Success: true, Data: data}
}

func isPluginSystemSettingsAction(action plugincore.PluginDBAction) bool {
	for _, table := range []string{action.Table, action.Query.Table} {
		if strings.EqualFold(strings.TrimSpace(table), "system_settings") {
			return true
		}
	}
	return false
}

func (r *Router) getAdapterForMessage(msg *types.Message) adapter.Adapter {
	if msg == nil {
		return nil
	}
	r.mu.RLock()
	messageGetter := r.messageGetter
	adapterGetter := r.adapterGetter
	adp := r.adapters[msg.Platform]
	r.mu.RUnlock()

	explicitAdapterID := strings.TrimSpace(msg.AdapterID)
	if explicitAdapterID == "" && msg.Metadata != nil {
		explicitAdapterID = strings.TrimSpace(msg.Metadata["adapter_id"])
	}
	if messageGetter != nil {
		if latestAdapter := messageGetter(msg); latestAdapter != nil {
			return latestAdapter
		}
		if explicitAdapterID != "" {
			return nil
		}
	}
	if adapterGetter != nil {
		if latestAdapter := adapterGetter(msg.Platform); latestAdapter != nil {
			return latestAdapter
		}
	}
	return adp
}

func (r *Router) scheduleMessageDeletion(msg *types.Message, delaySeconds int) {
	if msg == nil || delaySeconds <= 0 || strings.TrimSpace(msg.ID) == "" {
		return
	}
	if msg.Metadata != nil && msg.Metadata["fake"] == "true" {
		return
	}
	adp := r.getAdapterForMessage(msg)
	deleter, ok := adp.(adapter.MessageDeleter)
	if !ok {
		return
	}
	go func() {
		timer := time.NewTimer(time.Duration(delaySeconds) * time.Second)
		defer timer.Stop()
		<-timer.C
		if err := deleter.DeleteMessage(msg); err != nil {
			log.Printf("[SYSTEM] 消息撤回失败: platform=%s adapter_id=%s message_id=%s err=%v", msg.Platform, msg.AdapterID, msg.ID, err)
		}
	}()
}

func (r *Router) GetAdapterForMessage(msg *types.Message) adapter.Adapter {
	return r.getAdapterForMessage(msg)
}

func listenLogPrefix(msg *types.Message) string {
	scope := "私聊"
	if msg.GroupID != "" {
		scope = msg.GroupID
	}
	return fmt.Sprintf("[监听][%s][%s(%s)]", msg.Platform, userLogIdentity(msg), scope)
}

func stringDefault(value, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}

func pluginResponseLogPrefix(msg *types.Message, plugin *types.Plugin) string {
	scope := "私聊"
	if msg.GroupID != "" {
		scope = msg.GroupID
	}
	return fmt.Sprintf("[响应][%s][%s][%s%s(%s)][插件:%s]", msg.Platform, adapterLogName(msg), msg.UserID, userNicknameSuffix(msg), scope, plugin.Name)
}

func userLogIdentity(msg *types.Message) string {
	return msg.UserID + userNicknameSuffix(msg)
}

func userNicknameSuffix(msg *types.Message) string {
	if msg == nil || strings.TrimSpace(msg.Nickname) == "" {
		return ""
	}
	return "<" + strings.TrimSpace(msg.Nickname) + ">"
}

func pluginResponseLogMessageID(msg *types.Message) string {
	if msg == nil {
		return "-"
	}
	if id := strings.TrimSpace(msg.ID); id != "" {
		return id
	}
	if msg.Metadata != nil {
		for _, key := range []string{"qq_office_msg_id", "message_id", "msg_id"} {
			if id := strings.TrimSpace(msg.Metadata[key]); id != "" {
				return id
			}
		}
	}
	return "-"
}

func adapterLogName(msg *types.Message) string {
	adapterID := strings.TrimSpace(msg.AdapterID)
	remark := ""
	if msg.Metadata != nil {
		if adapterID == "" {
			adapterID = strings.TrimSpace(msg.Metadata["adapter_id"])
		}
		remark = strings.TrimSpace(msg.Metadata["adapter_remark"])
	}

	base := msg.Platform
	if adapterID != "" {
		base = fmt.Sprintf("%s#%s", msg.Platform, adapterID)
	}
	if remark != "" {
		return fmt.Sprintf("%s(%s)", base, remark)
	}
	return base
}

func (r *Router) GetPlugins() []*types.Plugin {
	r.mu.RLock()
	defer r.mu.RUnlock()

	plugins := make([]*types.Plugin, 0, len(r.plugins))
	for _, plugin := range r.plugins {
		plugins = append(plugins, plugin)
	}
	return plugins
}

func (r *Router) GetPlugin(pluginID string) *types.Plugin {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.plugins[pluginID]
}
