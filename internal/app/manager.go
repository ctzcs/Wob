package app

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"wob/internal/ai"
	"wob/internal/config"
	"wob/internal/updater"
	"wob/internal/winapi"
)

// PopupSessionPayload tells the popup window to load a new translation session.
type PopupSessionPayload struct {
	SessionID          string                 `json:"sessionId"`
	Text               string                 `json:"text"`
	SourceLang         string                 `json:"sourceLang"`
	TargetLang         string                 `json:"targetLang"`
	SecondaryTarget    string                 `json:"secondaryTarget"`
	AggregationMode    config.AggregationMode `json:"aggregationMode"`
	AutoTranslate      bool                   `json:"autoTranslate"`
	Notice             string                 `json:"notice,omitempty"`
}

// Manager owns windows, tray, global shortcuts, mouse selection hook, config, and active translations.
type Manager struct {
	store      *config.Store
	history    *HistoryStore
	aggregator *ai.Aggregator
	updater    *updater.Engine

	mu                 sync.Mutex
	mainWin            *mygo.Window
	popupWin           *mygo.Window
	hoverWin           *mygo.Window
	tray               *mygo.Tray
	trayHoverItem      *mygo.MenuItem
	mouseWatcher       *winapi.MouseSelectionWatcher
	hoverHideTimer     *time.Timer
	popupShownAt       time.Time
	pinned             bool
	quitting           bool
	selfProcessName    string
	registeredHotkeys  []string
	activeSessions     map[string]context.CancelFunc
	sessionSeq         atomic.Uint64
	lastHoverShowAt    time.Time
}

// NewManager initializes stores and the AI aggregator. Call InitDesktop inside mygo.App.WhenReady.
func NewManager(dataDir string) (*Manager, error) {
	store, err := config.NewStore(dataDir)
	if err != nil {
		return nil, fmt.Errorf("init config store: %w", err)
	}
	history, err := NewHistoryStore(dataDir)
	if err != nil {
		return nil, fmt.Errorf("init history store: %w", err)
	}

	selfExe := "wob.exe"
	if exe, err := os.Executable(); err == nil {
		selfExe = strings.ToLower(filepath.Base(exe))
	}

	m := &Manager{
		store:           store,
		history:         history,
		aggregator:      ai.NewAggregator(),
		updater:         updater.NewEngine(),
		selfProcessName: selfExe,
		activeSessions:  make(map[string]context.CancelFunc),
	}
	t := store.Get().Triggers
	m.mouseWatcher = winapi.NewMouseSelectionWatcher(
		toMouseWatcherOptions(t),
		m.shouldBypassMouseTrigger,
		m.handleMouseEvent,
	)
	return m, nil
}

// InitDesktop creates windows, system tray, theme, shortcuts, and optional mouse hook.
func (m *Manager) InitDesktop() {
	cfg := m.store.Get()
	m.applyTheme(cfg.Theme)

	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		m.mu.Lock()
		m.quitting = true
		m.mu.Unlock()
		m.mouseWatcher.Stop()
		mygo.GlobalShortcut.UnregisterAll()
	})

	iconPNG := RenderAppIconPNG(64)
	appVer := updater.CurrentVersion()

	// Main Settings & Workbench window
	mainWin := mygo.NewWindow(mygo.WindowOptions{
		Title:           fmt.Sprintf("Wob v%s — AI 划词翻译", appVer),
		URL:             "/",
		Width:           1000,
		Height:          700,
		MinWidth:        780,
		MinHeight:       540,
		Hidden:          mygo.App.WasOpenedAtLogin(),
		BackgroundColor: "light-dark(#f6f7fb, #0f1117)",
		StateKey:        "wob-main",
	})
	_ = mainWin.SetIcon(iconPNG)
	mainWin.OnClose(func(e *mygo.CloseEvent) {
		m.mu.Lock()
		quitting := m.quitting
		m.mu.Unlock()
		if !quitting {
			e.PreventDefault()
			mainWin.Hide()
		}
	})

	// Floating Translation Popup panel
	popupWin := mygo.NewWindow(mygo.WindowOptions{
		Title:           "Wob 翻译",
		URL:             "/#popup",
		Panel:           true,
		Hidden:          true,
		Frameless:       true,
		AlwaysOnTop:     true,
		SkipTaskbar:     true,
		CornerRadius:    14,
		Width:           520,
		Height:          460,
		MinWidth:        380,
		MinHeight:       260,
		BackgroundColor: "light-dark(#ffffff, #14171f)",
	})
	popupWin.OnClose(func(e *mygo.CloseEvent) {
		m.mu.Lock()
		quitting := m.quitting
		m.mu.Unlock()
		if !quitting {
			e.PreventDefault()
			popupWin.Hide()
		}
	})
	popupWin.OnBlur(func() {
		m.mu.Lock()
		pinned := m.pinned
		shownAt := m.popupShownAt
		m.mu.Unlock()
		if pinned {
			return
		}
		if time.Since(shownAt) < 220*time.Millisecond {
			return
		}
		if m.store.Get().Triggers.HideOnBlur {
			popupWin.Hide()
		}
	})

	// Tiny floating hover trigger icon (never steals keyboard focus)
	hoverWin := mygo.NewWindow(mygo.WindowOptions{
		Title:         "Wob Hover",
		URL:           "/#hover",
		Panel:         true,
		Hidden:        true,
		Frameless:     true,
		Transparent:   true,
		DisableFocus:  true,
		DisableResize: true,
		DisableShadow: true,
		AlwaysOnTop:   true,
		SkipTaskbar:   true,
		Width:         40,
		Height:        40,
	})
	hoverWin.OnClose(func(e *mygo.CloseEvent) {
		m.mu.Lock()
		quitting := m.quitting
		m.mu.Unlock()
		if !quitting {
			e.PreventDefault()
			hoverWin.Hide()
		}
	})

	// System tray icon & menu
	hoverItem := &mygo.MenuItem{
		ID:      "toggle-hover",
		Label:   "鼠标划词悬浮图标",
		Type:    mygo.MenuItemCheckbox,
		Checked: cfg.Triggers.MouseHoverEnabled,
		Click: func(item *mygo.MenuItem, _ *mygo.Window) {
			go m.toggleMouseHover(item.Checked)
		},
	}
	trayMenu := mygo.NewMenu([]*mygo.MenuItem{
		{
			Label: "打开划词翻译面板",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				go m.OpenInputPopup()
			},
		},
		{
			Label: "打开设置与工作台",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				go m.ShowMainWindow()
			},
		},
		mygo.Separator(),
		hoverItem,
		{
			Label: fmt.Sprintf("检查更新 (v%s)...", appVer),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				go m.OpenUpdatesTab()
			},
		},
		mygo.Separator(),
		{
			Label: "退出 Wob",
			Role:  mygo.RoleQuit,
		},
	})

	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "wob-tray",
		Icon:    iconPNG,
		ToolTip: fmt.Sprintf("Wob v%s — AI 划词翻译", appVer),
		Menu:    trayMenu,
	})
	if err != nil {
		log.Printf("create tray failed: %v", err)
	} else {
		tray.OnClick(func() {
			go m.ShowMainWindow()
		})
	}

	m.mu.Lock()
	m.mainWin = mainWin
	m.popupWin = popupWin
	m.hoverWin = hoverWin
	m.tray = tray
	m.trayHoverItem = hoverItem
	m.mu.Unlock()

	if err := m.applyRuntimeConfig(cfg); err != nil {
		log.Printf("apply initial runtime config warning: %v", err)
	}

	// Background silent update check 5s after startup when enabled and configured.
	if cfg.Updates.AutoCheck && (mygo.Updater.Enabled() || cfg.Updates.GitHubRepo != "") {
		go func() {
			time.Sleep(5 * time.Second)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			info, err := m.CheckForUpdates(ctx)
			if err == nil && info.Available {
				_ = UpdateAvailableEvent.Broadcast(info)
			}
		}()
	}
}

func (m *Manager) toggleMouseHover(enabled bool) {
	cfg := m.store.Get()
	cfg.Triggers.MouseHoverEnabled = enabled
	saved, err := m.store.Save(cfg)
	if err != nil {
		log.Printf("save mouse hover toggle failed: %v", err)
		return
	}
	_ = m.applyRuntimeConfig(saved)
	_ = ConfigChangedEvent.Broadcast(saved)
}

func (m *Manager) applyTheme(mode config.ThemeMode) {
	switch mode {
	case config.ThemeLight:
		mygo.Theme.SetSource(mygo.ThemeLight)
	case config.ThemeDark:
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}

func (m *Manager) applyRuntimeConfig(cfg config.AppConfig) error {
	m.applyTheme(cfg.Theme)

	m.mu.Lock()
	if m.trayHoverItem != nil {
		m.trayHoverItem.SetChecked(cfg.Triggers.MouseHoverEnabled)
	}
	m.mu.Unlock()

	// Sync start-at-login if changed
	if mygo.App.OpenAtLogin() != cfg.Triggers.LaunchAtLogin {
		if err := mygo.App.SetOpenAtLogin(cfg.Triggers.LaunchAtLogin); err != nil {
			log.Printf("set open at login failed: %v", err)
		}
	}

	// Sync mouse watcher (runs whenever hover icon OR mouse side-button trigger is active)
	m.mouseWatcher.Configure(toMouseWatcherOptions(cfg.Triggers))
	if cfg.Triggers.MouseHoverEnabled || cfg.Triggers.MouseTriggerButton != config.MouseTriggerNone {
		m.mouseWatcher.Start()
	} else {
		m.mouseWatcher.Stop()
		m.HideHover()
	}
	if !cfg.Triggers.MouseHoverEnabled {
		m.HideHover()
	}

	// Re-register global shortcuts cleanly
	return m.registerShortcuts(cfg.Triggers)
}

func (m *Manager) registerShortcuts(t config.TriggerConfig) error {
	m.mu.Lock()
	for _, old := range m.registeredHotkeys {
		mygo.GlobalShortcut.Unregister(old)
	}
	m.registeredHotkeys = nil
	m.mu.Unlock()

	var errs []string
	var registered []string

	sel := strings.TrimSpace(t.SelectionShortcut)
	if sel != "" {
		if err := mygo.GlobalShortcut.Register(sel, func() {
			go m.TriggerSelectionTranslate()
		}); err != nil {
			errs = append(errs, fmt.Sprintf("划词快捷键 %s 注册失败: %v", sel, err))
		} else {
			registered = append(registered, sel)
		}
	}

	inp := strings.TrimSpace(t.InputShortcut)
	if inp != "" && !strings.EqualFold(inp, sel) {
		if err := mygo.GlobalShortcut.Register(inp, func() {
			go m.OpenInputPopup()
		}); err != nil {
			errs = append(errs, fmt.Sprintf("输入快捷键 %s 注册失败: %v", inp, err))
		} else {
			registered = append(registered, inp)
		}
	}

	m.mu.Lock()
	m.registeredHotkeys = registered
	m.mu.Unlock()

	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

// ShowMainWindow reveals and focuses the main settings & workbench window.
func (m *Manager) ShowMainWindow() {
	m.mu.Lock()
	win := m.mainWin
	m.mu.Unlock()
	if win == nil {
		return
	}
	if win.IsMinimized() {
		win.Restore()
	}
	win.Show()
	win.Focus()
}

// HidePopup hides the floating translation popup and cancels its active stream.
func (m *Manager) HidePopup() {
	m.mu.Lock()
	win := m.popupWin
	m.mu.Unlock()
	if win != nil {
		win.Hide()
	}
}

// SetPinned toggles whether the floating translation popup stays open on blur.
func (m *Manager) SetPinned(pinned bool) bool {
	m.mu.Lock()
	m.pinned = pinned
	m.mu.Unlock()
	return pinned
}

// IsPinned returns the current pin state of the popup window.
func (m *Manager) IsPinned() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pinned
}

// HideHover hides the floating hover trigger button.
func (m *Manager) HideHover() {
	m.mu.Lock()
	if m.hoverHideTimer != nil {
		m.hoverHideTimer.Stop()
		m.hoverHideTimer = nil
	}
	win := m.hoverWin
	m.mu.Unlock()
	if win != nil {
		win.Hide()
	}
}

func (m *Manager) handleMouseEvent(ev winapi.MouseEvent) {
	cfg := m.store.Get()

	m.mu.Lock()
	hoverWin := m.hoverWin
	popupWin := m.popupWin
	mainWin := m.mainWin
	m.mu.Unlock()

	if ev.Kind == winapi.MouseEventSideTrigger {
		if popupWin != nil && popupWin.IsVisible() && winapi.ForegroundWindowHandle() == popupWin.NativeHandle() {
			m.HidePopup()
			return
		}
		go m.TriggerSelectionTranslate()
		return
	}

	if !cfg.Triggers.MouseHoverEnabled {
		return
	}

	if ev.Kind == winapi.MouseEventDismiss {
		// Ignore clicks inside the hover button itself so its web click fires cleanly!
		if hoverWin != nil && winapi.PointInWindow(hoverWin.NativeHandle(), ev.X, ev.Y) {
			return
		}
		m.HideHover()
		return
	}

	// MouseEventSelect
	if hoverWin == nil {
		return
	}
	// Do not trigger when selecting text inside Wob's own windows.
	if (popupWin != nil && winapi.PointInWindow(popupWin.NativeHandle(), ev.X, ev.Y)) ||
		(mainWin != nil && winapi.PointInWindow(mainWin.NativeHandle(), ev.X, ev.Y)) ||
		winapi.PointInWindow(hoverWin.NativeHandle(), ev.X, ev.Y) {
		return
	}
	proc := winapi.ForegroundProcessName()
	if proc != "" {
		if proc == m.selfProcessName {
			return
		}
		for _, blocked := range cfg.Triggers.ProcessBlacklist {
			if blocked != "" && proc == blocked {
				return
			}
		}
	}

	// Position hover badge slightly below-right of cursor using DIP coordinates.
	cursor := mygo.Screen.CursorScreenPoint()
	disp := mygo.Screen.DisplayNearestPoint(cursor)
	w, h := hoverWin.Size()
	x := clampInt(cursor.X+14, disp.WorkArea.X+4, disp.WorkArea.X+disp.WorkArea.Width-w-4)
	y := clampInt(cursor.Y+14, disp.WorkArea.Y+4, disp.WorkArea.Y+disp.WorkArea.Height-h-4)

	hoverWin.SetPosition(x, y)
	hoverWin.ShowInactive()

	m.mu.Lock()
	m.lastHoverShowAt = time.Now()
	if m.hoverHideTimer != nil {
		m.hoverHideTimer.Stop()
		m.hoverHideTimer = nil
	}
	if cfg.Triggers.MouseHoverDelayMs > 0 {
		delay := time.Duration(cfg.Triggers.MouseHoverDelayMs) * time.Millisecond
		m.hoverHideTimer = time.AfterFunc(delay, func() {
			m.HideHover()
		})
	}
	m.mu.Unlock()
}

// TriggerSelectionTranslate captures the currently selected text from the active Windows app
// and displays the floating translation popup near the cursor.
func (m *Manager) TriggerSelectionTranslate() {
	m.HideHover()
	cfg := m.store.Get()

	text, ok := m.captureSelectionText(cfg.Triggers.RestoreClipboard)
	text = strings.TrimSpace(text)

	notice := ""
	autoTranslate := true
	if !ok || text == "" {
		autoTranslate = false
		notice = "未检测到选中文本，你可以直接输入或粘贴后按 Ctrl+Enter 翻译"
	}

	m.openPopupWithText(text, autoTranslate, notice)
}

// OpenInputPopup opens the floating popup ready for manual input/paste.
func (m *Manager) OpenInputPopup() {
	m.HideHover()
	m.openPopupWithText("", false, "")
}

func (m *Manager) openPopupWithText(text string, autoTranslate bool, notice string) {
	m.mu.Lock()
	win := m.popupWin
	m.mu.Unlock()
	if win == nil {
		return
	}

	cfg := m.store.Get()
	sessionID := m.nextSessionID()

	cursor := mygo.Screen.CursorScreenPoint()
	disp := mygo.Screen.DisplayNearestPoint(cursor)
	w, h := win.Size()
	if w <= 0 {
		w = 520
	}
	if h <= 0 {
		h = 460
	}

	x := cursor.X + 12
	y := cursor.Y + 16
	if x+w > disp.WorkArea.X+disp.WorkArea.Width-12 {
		x = cursor.X - w - 12
	}
	if y+h > disp.WorkArea.Y+disp.WorkArea.Height-12 {
		y = cursor.Y - h - 12
	}
	x = clampInt(x, disp.WorkArea.X+12, disp.WorkArea.X+disp.WorkArea.Width-w-12)
	y = clampInt(y, disp.WorkArea.Y+12, disp.WorkArea.Y+disp.WorkArea.Height-h-12)

	m.mu.Lock()
	m.popupShownAt = time.Now()
	m.mu.Unlock()

	win.SetPosition(x, y)
	win.Show()
	win.Focus()

	payload := PopupSessionPayload{
		SessionID:       sessionID,
		Text:            text,
		SourceLang:      cfg.Translation.SourceLang,
		TargetLang:      cfg.Translation.TargetLang,
		SecondaryTarget: cfg.Translation.SecondaryTarget,
		AggregationMode: cfg.Translation.AggregationMode,
		AutoTranslate:   autoTranslate,
		Notice:          notice,
	}
	_ = PopupSessionEvent.Emit(win, payload)

	if autoTranslate && text != "" {
		go func() {
			_, _ = m.RunTranslation(context.Background(), win, ai.TranslateRequest{
				SessionID:       sessionID,
				Text:            text,
				SourceLang:      cfg.Translation.SourceLang,
				TargetLang:      cfg.Translation.TargetLang,
				SecondaryTarget: cfg.Translation.SecondaryTarget,
				AggregationMode: cfg.Translation.AggregationMode,
				EnableWordMode:  cfg.Translation.EnableWordMode,
				SystemPrompt:    cfg.Translation.SystemPrompt,
			})
		}()
	}
}

func (m *Manager) captureSelectionText(restoreClipboard bool) (string, bool) {
	var prevText string
	if restoreClipboard {
		prevText = mygo.Clipboard.ReadText()
	}
	seqBefore := winapi.ClipboardSequenceNumber()

	winapi.SendCopyShortcut()

	changed := false
	deadline := time.Now().Add(280 * time.Millisecond)
	for time.Now().Before(deadline) {
		if winapi.ClipboardSequenceNumber() != seqBefore {
			changed = true
			break
		}
		time.Sleep(12 * time.Millisecond)
	}
	if !changed {
		return "", false
	}

	// Small settle pause for Electron/Chromium clipboard flush.
	time.Sleep(15 * time.Millisecond)
	captured := mygo.Clipboard.ReadText()

	if restoreClipboard && prevText != "" && prevText != captured {
		go func(old string) {
			time.Sleep(90 * time.Millisecond)
			mygo.Clipboard.WriteText(old)
		}(prevText)
	}
	return captured, strings.TrimSpace(captured) != ""
}

// RunTranslation executes an aggregated translation and emits StreamEvents to targetWin (or broadcasts if nil).
func (m *Manager) RunTranslation(ctx context.Context, targetWin *mygo.Window, req ai.TranslateRequest) ([]ai.ProviderResult, error) {
	cfg := m.store.Get()
	if req.SessionID == "" {
		req.SessionID = m.nextSessionID()
	}
	if req.SourceLang == "" {
		req.SourceLang = cfg.Translation.SourceLang
	}
	if req.TargetLang == "" {
		req.TargetLang = cfg.Translation.TargetLang
	}
	if req.SecondaryTarget == "" {
		req.SecondaryTarget = cfg.Translation.SecondaryTarget
	}
	if req.AggregationMode == "" {
		req.AggregationMode = cfg.Translation.AggregationMode
	}
	if req.SystemPrompt == "" {
		req.SystemPrompt = cfg.Translation.SystemPrompt
	}

	runCtx, cancel := context.WithCancel(ctx)
	m.mu.Lock()
	if oldCancel, exists := m.activeSessions[req.SessionID]; exists {
		oldCancel()
	}
	m.activeSessions[req.SessionID] = cancel
	m.mu.Unlock()

	defer func() {
		cancel()
		m.mu.Lock()
		delete(m.activeSessions, req.SessionID)
		m.mu.Unlock()
	}()

	emit := func(ev ai.StreamEvent) {
		if targetWin != nil {
			_ = TranslationStreamEvent.Emit(targetWin, ev)
		} else {
			_ = TranslationStreamEvent.Broadcast(ev)
		}
	}

	results, prompt, err := m.aggregator.Translate(runCtx, cfg.Providers, req, emit)
	if err != nil {
		return nil, err
	}

	// Record history if at least one provider produced output and this was not a single-card retry.
	hasSuccess := false
	for _, r := range results {
		if r.Error == "" && strings.TrimSpace(r.Content) != "" {
			hasSuccess = true
			break
		}
	}
	if hasSuccess && len(req.ProviderIDs) == 0 {
		m.history.Add(HistoryEntry{
			ID:              req.SessionID,
			CreatedAt:       time.Now().Format(time.RFC3339),
			SourceText:      prompt.OriginalText,
			SourceLang:      prompt.DetectedSourceLang,
			EffectiveTarget: prompt.EffectiveTarget,
			Results:         results,
		}, cfg.Translation.MaxHistory)
	}
	return results, nil
}

// CancelSession cancels an in-flight translation session by ID.
func (m *Manager) CancelSession(sessionID string) {
	m.mu.Lock()
	cancel, ok := m.activeSessions[sessionID]
	m.mu.Unlock()
	if ok {
		cancel()
	}
}

func (m *Manager) nextSessionID() string {
	n := m.sessionSeq.Add(1)
	return fmt.Sprintf("s-%d-%d", time.Now().UnixMilli(), n)
}

// OpenUpdatesTab brings up the main window on the About & Updates tab.
func (m *Manager) OpenUpdatesTab() {
	m.ShowMainWindow()
	m.mu.Lock()
	win := m.mainWin
	m.mu.Unlock()
	if win != nil {
		_ = NavigateTabEvent.Emit(win, "updates")
	}
}

// AppInfo returns current app version and updater status.
func (m *Manager) AppInfo() updater.AppInfo {
	cfg := m.store.Get()
	return m.updater.Info(cfg.Updates.GitHubRepo)
}

// CheckForUpdates checks MyGo signed feed or configured GitHub Releases.
func (m *Manager) CheckForUpdates(ctx context.Context) (updater.UpdateInfo, error) {
	cfg := m.store.Get()
	info, err := m.updater.Check(ctx, cfg.Updates.GitHubRepo, cfg.Updates.IncludePrereleases)
	if err == nil && info.Available {
		_ = UpdateAvailableEvent.Broadcast(info)
	}
	return info, err
}

// InstallUpdate downloads and installs the pending update, broadcasting progress.
func (m *Manager) InstallUpdate(ctx context.Context) (updater.InstallResult, error) {
	return m.updater.Install(ctx, func(p updater.UpdateProgress) {
		_ = UpdateProgressEvent.Broadcast(p)
	})
}

// CaptureMouseResult holds the bound mouse button and the underlying Win32 signal observed.
type CaptureMouseResult struct {
	Button config.MouseTriggerButton `json:"button"`
	Detail string                    `json:"detail"`
}

// CaptureMouseButton waits for the user to press a mouse side/middle button (or browser back/forward key) and returns it.
func (m *Manager) CaptureMouseButton(ctx context.Context) (CaptureMouseResult, error) {
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	res, err := m.mouseWatcher.CaptureNextButton(cctx)
	if err != nil {
		return CaptureMouseResult{}, err
	}
	return CaptureMouseResult{
		Button: fromWinMouseButton(res.Button),
		Detail: res.Detail,
	}, nil
}

func (m *Manager) shouldBypassMouseTrigger() bool {
	m.mu.Lock()
	mainWin := m.mainWin
	m.mu.Unlock()

	fg := winapi.ForegroundWindowHandle()
	if mainWin != nil && fg != 0 && fg == mainWin.NativeHandle() {
		return true
	}

	proc := winapi.ForegroundProcessName()
	if proc == "" {
		return false
	}
	for _, blocked := range m.store.Get().Triggers.ProcessBlacklist {
		if blocked != "" && proc == blocked {
			return true
		}
	}
	return false
}

func toMouseWatcherOptions(t config.TriggerConfig) winapi.MouseWatcherOptions {
	return winapi.MouseWatcherOptions{
		HoverEnabled:     t.MouseHoverEnabled,
		MinDragPx:        t.MouseMinDragPx,
		TriggerButton:    toWinMouseButton(t.MouseTriggerButton),
		InterceptTrigger: t.InterceptMouseTrigger,
	}
}

func toWinMouseButton(b config.MouseTriggerButton) winapi.MouseButton {
	switch b {
	case config.MouseTriggerXButton1:
		return winapi.MouseButtonX1
	case config.MouseTriggerXButton2:
		return winapi.MouseButtonX2
	case config.MouseTriggerMiddle:
		return winapi.MouseButtonMiddle
	default:
		return winapi.MouseButtonNone
	}
}

func fromWinMouseButton(b winapi.MouseButton) config.MouseTriggerButton {
	switch b {
	case winapi.MouseButtonX1:
		return config.MouseTriggerXButton1
	case winapi.MouseButtonX2:
		return config.MouseTriggerXButton2
	case winapi.MouseButtonMiddle:
		return config.MouseTriggerMiddle
	default:
		return config.MouseTriggerNone
	}
}

func clampInt(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
