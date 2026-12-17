package app

import (
	"context"
	"strings"

	"github.com/egoist/mygo"

	"wob/internal/ai"
	"wob/internal/config"
	"wob/internal/updater"
)

// Typed events emitted from Go to web pages (auto-exported to src/mygo.ts by `mygo generate`).
var (
	// PopupSessionEvent notifies the floating popup window of a new selection/input session.
	PopupSessionEvent = mygo.NewEvent[PopupSessionPayload]("popup:session")
	// TranslationStreamEvent streams incremental translation chunks from AI providers.
	TranslationStreamEvent = mygo.NewEvent[ai.StreamEvent]("translation:stream")
	// ConfigChangedEvent broadcasts configuration updates across windows.
	ConfigChangedEvent = mygo.NewEvent[config.AppConfig]("config:changed")
	// UpdateProgressEvent streams download and installation progress during in-app updates.
	UpdateProgressEvent = mygo.NewEvent[updater.UpdateProgress]("update:progress")
	// UpdateAvailableEvent notifies pages when a newer release is discovered.
	UpdateAvailableEvent = mygo.NewEvent[updater.UpdateInfo]("update:available")
	// NavigateTabEvent requests the main window to switch to a specific tab (e.g. "updates").
	NavigateTabEvent = mygo.NewEvent[string]("app:navigate-tab")
)

// TranslatorService exposes translation and window interaction methods to the frontend.
type TranslatorService struct {
	mgr *Manager
}

// NewTranslatorService constructs the bound Translator service.
func NewTranslatorService(mgr *Manager) *TranslatorService {
	return &TranslatorService{mgr: mgr}
}

// Translate runs an aggregated translation request and streams chunks back to the calling window.
func (s *TranslatorService) Translate(ctx context.Context, req ai.TranslateRequest) ([]ai.ProviderResult, error) {
	return s.mgr.RunTranslation(ctx, mygo.CallerWindow(ctx), req)
}

// Cancel stops an active translation session.
func (s *TranslatorService) Cancel(sessionID string) {
	s.mgr.CancelSession(sessionID)
}

// Languages returns the supported language catalog.
func (s *TranslatorService) Languages() []ai.LanguageOption {
	return ai.SupportedLanguages()
}

// CopyText copies text to the Windows clipboard.
func (s *TranslatorService) CopyText(text string) {
	mygo.Clipboard.WriteText(text)
}

// ReadClipboard reads plain text from the Windows clipboard.
func (s *TranslatorService) ReadClipboard() string {
	return mygo.Clipboard.ReadText()
}

// TriggerHoverTranslate is called when the user clicks the floating hover icon.
func (s *TranslatorService) TriggerHoverTranslate() {
	go s.mgr.TriggerSelectionTranslate()
}

// HidePopup hides the floating translation popup window.
func (s *TranslatorService) HidePopup() {
	s.mgr.HidePopup()
}

// SetPinned toggles whether the floating popup stays open when losing focus.
func (s *TranslatorService) SetPinned(pinned bool) bool {
	return s.mgr.SetPinned(pinned)
}

// IsPinned returns whether the floating popup is currently pinned.
func (s *TranslatorService) IsPinned() bool {
	return s.mgr.IsPinned()
}

// OpenSettings reveals and focuses the main settings & workbench window.
func (s *TranslatorService) OpenSettings() {
	go s.mgr.ShowMainWindow()
}

// OpenPopup opens the floating translation panel.
func (s *TranslatorService) OpenPopup() {
	go s.mgr.OpenInputPopup()
}

// SettingsService manages app configuration, AI providers, presets, and connection tests.
type SettingsService struct {
	mgr *Manager
}

// NewSettingsService constructs the bound Settings service.
func NewSettingsService(mgr *Manager) *SettingsService {
	return &SettingsService{mgr: mgr}
}

// GetConfig returns the current saved application configuration.
func (s *SettingsService) GetConfig() config.AppConfig {
	return s.mgr.store.Get()
}

// SaveConfig validates, persists, and hot-applies a new configuration.
func (s *SettingsService) SaveConfig(next config.AppConfig) (config.AppConfig, error) {
	saved, err := s.mgr.store.Save(next)
	if err != nil {
		return config.AppConfig{}, err
	}
	if err := s.mgr.applyRuntimeConfig(saved); err != nil {
		_ = ConfigChangedEvent.Broadcast(saved)
		return saved, err
	}
	_ = ConfigChangedEvent.Broadcast(saved)
	return saved, nil
}

// ConfigPath returns the config.json path on disk.
func (s *SettingsService) ConfigPath() string {
	return s.mgr.store.Path()
}

// Presets returns built-in AI provider templates.
func (s *SettingsService) Presets() []config.ProviderPreset {
	return config.BuiltinPresets()
}

// TestProvider verifies a provider's credentials, endpoint, and protocol.
func (s *SettingsService) TestProvider(ctx context.Context, p config.Provider) ai.TestResult {
	p.BaseURL = strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	p.Model = strings.TrimSpace(p.Model)
	return s.mgr.aggregator.TestProvider(ctx, p)
}

// FetchModels fetches available model IDs from the provider's API when supported.
func (s *SettingsService) FetchModels(ctx context.Context, p config.Provider) ([]string, error) {
	p.BaseURL = strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	return s.mgr.aggregator.FetchModels(ctx, p)
}

// CaptureMouseButton listens for the next side or middle mouse button press to bind it.
func (s *SettingsService) CaptureMouseButton(ctx context.Context) (CaptureMouseResult, error) {
	return s.mgr.CaptureMouseButton(ctx)
}

// HistoryService manages translation history.
type HistoryService struct {
	mgr *Manager
}

// NewHistoryService constructs the bound History service.
func NewHistoryService(mgr *Manager) *HistoryService {
	return &HistoryService{mgr: mgr}
}

// List returns matching translation history entries.
func (s *HistoryService) List(query string, limit int) []HistoryEntry {
	return s.mgr.history.List(query, limit)
}

// Delete removes one history entry by ID.
func (s *HistoryService) Delete(id string) error {
	return s.mgr.history.Delete(id)
}

// Clear removes all saved translation history.
func (s *HistoryService) Clear() error {
	return s.mgr.history.Clear()
}

// UpdatesService exposes version metadata and in-app update actions to the frontend.
type UpdatesService struct {
	mgr *Manager
}

// NewUpdatesService constructs the bound Updates service.
func NewUpdatesService(mgr *Manager) *UpdatesService {
	return &UpdatesService{mgr: mgr}
}

// AppInfo returns current app version, runtime details, and updater mode.
func (s *UpdatesService) AppInfo() updater.AppInfo {
	return s.mgr.AppInfo()
}

// Check queries for a newer Wob release.
func (s *UpdatesService) Check(ctx context.Context) (updater.UpdateInfo, error) {
	return s.mgr.CheckForUpdates(ctx)
}

// Install downloads and installs the pending update, emitting update:progress events.
func (s *UpdatesService) Install(ctx context.Context) (updater.InstallResult, error) {
	return s.mgr.InstallUpdate(ctx)
}

// Relaunch restarts Wob to activate an installed signed update.
func (s *UpdatesService) Relaunch() {
	mygo.App.Relaunch()
}

// OpenExternal opens a release URL in the user's default browser.
func (s *UpdatesService) OpenExternal(url string) error {
	return mygo.Shell.OpenExternal(url)
}
