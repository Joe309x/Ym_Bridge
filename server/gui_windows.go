//go:build windows

package main

// Native Windows GUI (lxn/walk over Win32): no browser, no console.
// Arabic right-to-left by default in the approved colours. Settings
// and About are a second layer, Sona-style (gui_settings_windows.go):
// full pages of their own with a back button and page title, opened
// from clearly labelled buttons in the home header — no permanent
// nav bar, no side section, no separate settings icon/dialog. The
// home page is the simple fixed arrangement joe approved: header, QR
// beside history/preview, one history-button row, composer,
// progress, save folder. Closing the window quits the whole
// program (server and tray included) by default; hiding to the
// system tray on
// close/minimise is an opt-in in Settings. The QR code
// refreshes itself whenever the laptop's network addresses change.

import (
	"bytes"
	_ "embed"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
	"github.com/lxn/win"
	qrcode "github.com/skip2/go-qrcode"
)

//go:embed icon.png
var iconPNG []byte

func fatalStart(msg string) {
	walk.MsgBox(nil, "Ym_Bridge", msg, walk.MsgBoxIconError|walk.MsgBoxOK)
}

// palette is the fixed approved Ym_Bridge colour scheme.
type palette struct {
	bg, surface, text, muted, accent, header, headerText walk.Color
}

func approvedPalette() palette { return paletteFor("light") }

// paletteFor returns the light (approved) or dark colour scheme.
func paletteFor(theme string) palette {
	if theme == "dark" {
		return palette{
			bg: walk.RGB(18, 24, 24), surface: walk.RGB(30, 38, 38),
			text: walk.RGB(235, 240, 240), muted: walk.RGB(170, 180, 180),
			accent: walk.RGB(128, 203, 196), header: walk.RGB(0, 105, 92),
			headerText: walk.RGB(255, 255, 255),
		}
	}
	return palette{
		bg: walk.RGB(244, 247, 247), surface: walk.RGB(255, 255, 255),
		text: walk.RGB(30, 30, 30), muted: walk.RGB(90, 90, 90),
		accent: walk.RGB(0, 77, 64), header: walk.RGB(0, 121, 107),
		headerText: walk.RGB(255, 255, 255),
	}
}

type gui struct {
	app *App
	mw  *walk.MainWindow

	// Widgets kept for live language/theme switching.
	headerComp  *walk.Composite
	contentComp *walk.Composite
	titleLbl    *walk.Label
	statusLbl   *walk.Label
	scanLbl     *walk.Label
	qrView      *walk.ImageView
	codeLbl     *walk.Label
	addrLbl     *walk.Label
	hintLbl     *walk.Label
	histLbl     *walk.Label
	list        *walk.ListBox
	previewLbl  *walk.Label
	preview     *walk.TextEdit
	btnCopy     *walk.PushButton
	btnPin      *walk.PushButton
	btnOpen     *walk.PushButton
	btnOpenDir  *walk.PushButton
	btnDelete   *walk.PushButton
	btnClear    *walk.PushButton
	input       *walk.TextEdit
	btnSend     *walk.PushButton
	btnAttach   *walk.PushButton
	btnFolder   *walk.PushButton
	dragLbl     *walk.Label
	progLbl     *walk.Label
	progBar     *walk.ProgressBar
	saveLbl     *walk.Label
	btnOpenSave *walk.PushButton

	notes     []Note // mirrors the list model, same order
	qrSig     string // last candidate signature the QR was drawn for
	conns     int
	progID    string    // transfer currently shown in the progress bar
	lastProg  *Progress // re-rendered on language change
	zipName   string    // folder being zipped ("" = none)
	zipDone   int64
	zipTotal  int64
	zipResult string // finished-zip line, cleared like transfer-done
	brushes   []*walk.SolidColorBrush

	// Settings / About full pages (gui_settings_windows.go), a
	// second layer over home: entry buttons live in the home
	// header, each page has its own back button + title bar.
	settings          Settings
	page              int // 0 home, 1 settings, 2 about, 3 welcome
	updating          bool
	btnOpenSettings   *walk.PushButton
	btnOpenAbout      *walk.PushButton
	homePage          *walk.Composite
	settingsPage      *walk.Composite
	settingsBarComp   *walk.Composite
	btnBackSettings   *walk.PushButton
	settingsScroll    *walk.ScrollView
	aboutPage         *walk.Composite
	aboutBarComp      *walk.Composite
	btnBackAbout      *walk.PushButton
	aboutCard         *walk.Composite
	sectionComps      []*walk.Composite
	iconLbls          []*walk.Label // row icons, coloured per theme
	iconIdx           int
	settingsTitleLbl  *walk.Label
	secLanguageLbl    *walk.Label
	rowLanguageLbl    *walk.Label
	langValueLbl      *walk.Label
	btnLangAR         *walk.PushButton
	btnLangEN         *walk.PushButton
	secAppearanceLbl  *walk.Label
	rowThemeLbl       *walk.Label
	themeValueLbl     *walk.Label
	btnThemeLight     *walk.PushButton
	btnThemeDark      *walk.PushButton
	secSaveDirLbl     *walk.Label
	rowSaveDirLbl     *walk.Label
	settingsSaveLbl   *walk.Label // value: current save-folder path
	btnChangeSave     *walk.PushButton
	btnResetSave      *walk.PushButton
	btnOpenSave2      *walk.PushButton
	secBackgroundLbl  *walk.Label
	rowCloseTrayLbl   *walk.Label
	closeTrayDescLbl  *walk.Label
	btnCloseTray      *walk.PushButton
	rowMinTrayLbl     *walk.Label
	minTrayDescLbl    *walk.Label
	btnMinTray        *walk.PushButton
	secUpdatesLbl     *walk.Label
	rowAutoUpdateLbl  *walk.Label
	autoUpdateDescLbl *walk.Label
	btnAutoUpdate     *walk.PushButton
	rowCheckUpdateLbl *walk.Label
	btnCheckUpdate    *walk.PushButton
	updateStatusLbl   *walk.Label // value of the manual-check row
	settingsSavedLbl  *walk.Label
	aboutLogo         *walk.ImageView
	aboutNameLbl      *walk.Label
	aboutTitleLbl     *walk.Label
	aboutDescLbl      *walk.Label
	aboutVersionTitle *walk.Label
	aboutVersionLbl   *walk.Label // value: version
	aboutDevTitle     *walk.Label
	aboutDevLbl       *walk.Label // value: developer name
	aboutLicenseTitle *walk.Label
	aboutLicenseLbl   *walk.Label // value: license
	aboutRepoTitle    *walk.Label
	aboutRepoLbl      *walk.Label // value: repo URL
	btnOpenRepo       *walk.PushButton
	aboutUpdateTitle  *walk.Label
	btnCheckUpdate2   *walk.PushButton
	updateStatusLbl2  *walk.Label // value of the about update row
	welcomePage       *walk.Composite
	welcomeBarComp    *walk.Composite
	btnBackWelcome    *walk.PushButton
	welcomeCard       *walk.Composite
	welcomeTitleLbl   *walk.Label
	welcomeIntroLbl   *walk.Label
	welcomeStep1Lbl   *walk.Label
	welcomeStep2Lbl   *walk.Label
	welcomeStep3Lbl   *walk.Label
	btnWelcomeStart   *walk.PushButton
	aboutWelcomeTitle *walk.Label
	aboutWelcomeLbl   *walk.Label
	btnOpenWelcome    *walk.PushButton

	// System tray: closing the window only hides it here.
	tray          *walk.NotifyIcon
	trayShow      *walk.Action
	trayExit      *walk.Action
	exiting       bool
	trayHintShown bool
}

func (g *gui) s() uiStrings { return stringsFor(g.settings.Language) }
func (g *gui) lang() string { return g.settings.Language }
func (g *gui) rtl() bool    { return g.settings.Language != "en" }

func runApp(app *App) {
	g := &gui{app: app, settings: app.settings}
	s := g.s()
	pal := paletteFor(g.settings.Theme)

	var winIcon *walk.Icon
	if img, err := png.Decode(bytes.NewReader(iconPNG)); err == nil {
		winIcon, _ = walk.NewIconFromImage(img)
	}

	err := MainWindow{
		AssignTo:           &g.mw,
		Title:              s.Title,
		Icon:               winIcon,
		MinSize:            Size{Width: 880, Height: 680},
		Size:               Size{Width: 1040, Height: 780},
		RightToLeftLayout:  g.rtl(),
		RightToLeftReading: g.rtl(),
		Font:               Font{Family: "Segoe UI", PointSize: 11},
		OnDropFiles: func(files []string) {
			g.attach(files)
		},
		Layout: VBox{MarginsZero: true, Spacing: 0},
		Children: []Widget{
			// Header band — home layer only: showPage hides it while
			// Settings/About (full pages with their own back+title
			// bar) are open. The labelled Settings/About buttons
			// here are the only entry into that second layer.
			Composite{
				AssignTo:   &g.headerComp,
				Background: SolidColorBrush{Color: pal.header},
				Layout:     HBox{Margins: Margins{Left: 14, Top: 10, Right: 14, Bottom: 10}, Spacing: 10},
				Children: []Widget{
					Label{
						AssignTo:  &g.titleLbl,
						Text:      s.Title,
						Font:      Font{Family: "Segoe UI", PointSize: 16, Bold: true},
						TextColor: pal.headerText,
					},
					HSpacer{},
					Label{
						AssignTo:  &g.statusLbl,
						Text:      s.Waiting,
						Font:      Font{Family: "Segoe UI", PointSize: 11, Bold: true},
						TextColor: pal.headerText,
					},
					PushButton{
						AssignTo:  &g.btnOpenSettings,
						Text:      "⚙ " + s.OpenSettings,
						Font:      Font{Family: "Segoe UI", PointSize: 11, Bold: true},
						OnClicked: func() { g.showPage(1) },
					},
					PushButton{
						AssignTo:  &g.btnOpenAbout,
						Text:      "ℹ " + s.OpenAbout,
						Font:      Font{Family: "Segoe UI", PointSize: 11, Bold: true},
						OnClicked: func() { g.showPage(2) },
					},
				},
			},
			Composite{
				AssignTo:      &g.homePage,
				StretchFactor: 1,
				Layout:        VBox{Margins: Margins{Left: 10, Top: 10, Right: 10, Bottom: 10}, Spacing: 8},
				Children: []Widget{
					// QR panel + history/preview
					Composite{
						AssignTo:      &g.contentComp,
						StretchFactor: 1,
						Layout:        HBox{MarginsZero: true, Spacing: 10},
						Children: []Widget{
							Composite{
								MinSize: Size{Width: 248},
								Layout:  VBox{MarginsZero: true, Spacing: 6},
								Children: []Widget{
									Label{
										AssignTo:      &g.scanLbl,
										Text:          s.ScanQR,
										Font:          Font{Family: "Segoe UI", PointSize: 12, Bold: true},
										TextColor:     pal.accent,
										TextAlignment: AlignCenter,
									},
									ImageView{
										AssignTo:   &g.qrView,
										MinSize:    Size{Width: 224, Height: 224},
										MaxSize:    Size{Width: 320, Height: 320},
										Mode:       ImageViewModeShrink,
										Background: SolidColorBrush{Color: walk.RGB(255, 255, 255)},
									},
									Label{
										AssignTo:      &g.codeLbl,
										Font:          Font{Family: "Segoe UI", PointSize: 14, Bold: true},
										TextAlignment: AlignCenter,
									},
									Label{
										AssignTo:      &g.addrLbl,
										Font:          Font{Family: "Segoe UI", PointSize: 9},
										TextColor:     pal.muted,
										TextAlignment: AlignCenter,
									},
									Label{
										AssignTo:      &g.hintLbl,
										Text:          s.HotspotHint,
										Font:          Font{Family: "Segoe UI", PointSize: 9},
										TextColor:     pal.muted,
										TextAlignment: AlignCenter,
									},
								},
							},
							Composite{
								StretchFactor: 1,
								MinSize:       Size{Width: 320},
								Layout:        VBox{MarginsZero: true, Spacing: 6},
								Children: []Widget{
									Label{
										AssignTo:  &g.histLbl,
										Text:      s.History,
										Font:      Font{Family: "Segoe UI", PointSize: 12, Bold: true},
										TextColor: pal.accent,
									},
									ListBox{
										AssignTo:           &g.list,
										StretchFactor:      1,
										MinSize:            Size{Height: 190},
										RightToLeftReading: g.rtl(),
										OnItemActivated:    func() { g.openSelected(false) },
										OnCurrentIndexChanged: func() {
											g.updatePreview()
										},
									},
									Label{
										AssignTo:  &g.previewLbl,
										Text:      s.Preview,
										Font:      Font{Family: "Segoe UI", PointSize: 11, Bold: true},
										TextColor: pal.accent,
									},
									TextEdit{
										AssignTo:           &g.preview,
										MinSize:            Size{Height: 118},
										ReadOnly:           true,
										VScroll:            true,
										RightToLeftReading: g.rtl(),
									},
									Composite{
										Layout: HBox{MarginsZero: true, Spacing: 6},
										Children: []Widget{
											PushButton{AssignTo: &g.btnCopy, Text: s.Copy, OnClicked: g.copySelected},
											PushButton{AssignTo: &g.btnPin, Text: s.Pin, OnClicked: g.pinSelected},
											PushButton{AssignTo: &g.btnOpen, Text: s.OpenFile, OnClicked: func() { g.openSelected(false) }},
											PushButton{AssignTo: &g.btnOpenDir, Text: s.OpenFolder, OnClicked: func() { g.openSelected(true) }},
											PushButton{AssignTo: &g.btnDelete, Text: s.Delete, OnClicked: g.deleteSelected},
											PushButton{AssignTo: &g.btnClear, Text: s.ClearAll, OnClicked: g.clearAll},
											HSpacer{},
										},
									},
								},
							},
						},
					},
					// Compose + attach
					TextEdit{
						AssignTo:           &g.input,
						MinSize:            Size{Height: 86},
						VScroll:            true,
						RightToLeftReading: g.rtl(),
						ToolTipText:        s.InputTip,
					},
					Composite{
						Layout: HBox{MarginsZero: true, Spacing: 6},
						Children: []Widget{
							PushButton{
								AssignTo:  &g.btnSend,
								Text:      s.SendText,
								Font:      Font{Family: "Segoe UI", PointSize: 11, Bold: true},
								OnClicked: g.sendText,
							},
							PushButton{
								AssignTo:  &g.btnAttach,
								Text:      s.AttachFiles,
								Font:      Font{Family: "Segoe UI", PointSize: 11, Bold: true},
								OnClicked: g.pickFiles,
							},
							PushButton{
								AssignTo:  &g.btnFolder,
								Text:      s.AttachFolder,
								Font:      Font{Family: "Segoe UI", PointSize: 11, Bold: true},
								OnClicked: g.pickFolder,
							},
							Label{
								AssignTo:  &g.dragLbl,
								Text:      s.DragHint,
								TextColor: pal.muted,
							},
							HSpacer{},
						},
					},
					// Transfer / zip progress
					Label{
						AssignTo:     &g.progLbl,
						Text:         s.NoTransfer,
						TextColor:    pal.muted,
						EllipsisMode: EllipsisEnd,
					},
					ProgressBar{
						AssignTo: &g.progBar,
						MinValue: 0,
						MaxValue: 1000,
					},
					// Save folder
					Composite{
						Layout: HBox{MarginsZero: true, Spacing: 6},
						Children: []Widget{
							Label{
								AssignTo:      &g.saveLbl,
								Text:          s.SaveDirPrefix + app.saveDir,
								StretchFactor: 1,
								EllipsisMode:  EllipsisPath,
							},
							PushButton{AssignTo: &g.btnOpenSave, Text: s.OpenSaveDir, OnClicked: func() {
								_ = exec.Command("explorer", app.saveDir).Start()
							}},
						},
					},
				},
			},
			g.settingsPageWidget(),
			g.aboutPageWidget(),
			g.welcomePageWidget(),
		},
	}.Create()
	if err != nil {
		fatalStart("Ym_Bridge ما قدرش يفتح النافذة.\nاقفل البرنامج وحاول تاني.")
		return
	}

	// Wire server events into the UI thread.
	app.hub.onSync = func(notes []Note) {
		g.mw.Synchronize(func() { g.setNotes(notes) })
	}
	app.hub.onConns = func(count int) {
		g.mw.Synchronize(func() { g.setStatus(count) })
	}
	app.files.onProgress = func(p Progress) {
		g.mw.Synchronize(func() { g.setProgress(p) })
	}

	if img, err := png.Decode(bytes.NewReader(iconPNG)); err == nil {
		if bmp, err := walk.NewBitmapFromImage(img); err == nil {
			_ = g.aboutLogo.SetImage(bmp)
		}
	}
	g.applyColors()
	g.setNotes(app.store.sorted())
	g.setStatus(app.hub.connCount())
	g.updatePreview()
	g.refreshQR()
	g.roundAll()
	g.setupTray(winIcon)
	registerShowWindow(func() {
		g.mw.Synchronize(g.showFromTray)
	})
	g.applyLanguage() // fills Settings/About/tray texts in the saved language
	if g.settings.WelcomeSeen {
		g.showPage(0)
	} else {
		g.showPage(3) // first-run pairing guide, once
	}
	if g.settings.AutoUpdateCheck {
		g.checkUpdates(false) // silent when offline / up to date
	}

	// The QR must follow network changes (hotspot connected after
	// start, IP changed): poll the candidate list and redraw on change.
	go func() {
		for range time.Tick(2 * time.Second) {
			g.mw.Synchronize(g.refreshQR)
		}
	}()

	g.mw.Run()
}

// --- soft rounded corners -------------------------------------------
// Win32 controls are square by default, which looks rigid. Every
// visible element (header band, QR, history list, preview, buttons,
// composer, progress bar) gets a rounded window region, reapplied on
// resize. The window frame itself is left to Windows.

var (
	gdi32               = syscall.NewLazyDLL("gdi32.dll")
	user32              = syscall.NewLazyDLL("user32.dll")
	procCreateRoundRect = gdi32.NewProc("CreateRoundRectRgn")
	procDeleteObject    = gdi32.NewProc("DeleteObject")
	procSetWindowRgn    = user32.NewProc("SetWindowRgn")
)

func roundCorners(w walk.Window, radius int) {
	if w == nil {
		return
	}
	apply := func() {
		b := w.BoundsPixels()
		if b.Width <= 0 || b.Height <= 0 {
			return
		}
		r := radius
		if r*2 > b.Height {
			r = b.Height / 2
		}
		rgn, _, _ := procCreateRoundRect.Call(
			0, 0, uintptr(b.Width+1), uintptr(b.Height+1),
			uintptr(r*2), uintptr(r*2))
		if rgn == 0 {
			return
		}
		// On success the system owns the region; on failure we do.
		if ok, _, _ := procSetWindowRgn.Call(
			uintptr(w.Handle()), rgn, 1); ok == 0 {
			procDeleteObject.Call(rgn)
		}
	}
	apply()
	w.SizeChanged().Attach(apply)
}

func (g *gui) roundAll() {
	roundCorners(g.headerComp, 14)
	roundCorners(g.qrView, 14)
	roundCorners(g.list, 14)
	roundCorners(g.preview, 14)
	roundCorners(g.input, 14)
	roundCorners(g.progBar, 7)
	for _, b := range []*walk.PushButton{
		g.btnCopy, g.btnPin, g.btnOpen, g.btnOpenDir,
		g.btnDelete, g.btnClear, g.btnSend, g.btnAttach, g.btnFolder,
		g.btnOpenSave, g.btnOpenSettings, g.btnOpenAbout,
		g.btnBackSettings, g.btnBackAbout, g.btnBackWelcome, g.btnWelcomeStart, g.btnOpenWelcome,
		g.btnThemeLight, g.btnThemeDark, g.btnLangAR, g.btnLangEN,
		g.btnChangeSave, g.btnResetSave, g.btnOpenSave2,
		g.btnCloseTray, g.btnMinTray, g.btnAutoUpdate,
		g.btnCheckUpdate, g.btnOpenRepo, g.btnCheckUpdate2,
	} {
		roundCorners(b, 10)
	}
	for _, c := range g.sectionComps {
		roundCorners(c, 14)
	}
	roundCorners(g.aboutCard, 14)
	roundCorners(g.aboutLogo, 14)
}

// setupTray puts the icon in the system tray. Window-close quits
// everything by default; only if the user opted into CloseToTray in
// Settings does close hide here instead, keeping the server and any
// running transfer going. Exit in the tray menu always quits.
func (g *gui) setupTray(icon *walk.Icon) {
	ni, err := walk.NewNotifyIcon(g.mw)
	if err != nil {
		return // no tray available: close keeps its old meaning
	}
	g.tray = ni
	if icon != nil {
		_ = ni.SetIcon(icon)
	}
	_ = ni.SetToolTip(g.s().TrayRunning)

	show := walk.NewAction()
	_ = show.SetText(g.s().TrayShow)
	show.Triggered().Attach(func() { g.showFromTray() })
	exit := walk.NewAction()
	_ = exit.SetText(g.s().TrayExit)
	exit.Triggered().Attach(func() {
		g.exiting = true
		_ = ni.SetVisible(false)
		_ = ni.Dispose()
		_ = g.mw.Close()
	})
	g.trayShow, g.trayExit = show, exit
	_ = ni.ContextMenu().Actions().Add(show)
	_ = ni.ContextMenu().Actions().Add(walk.NewSeparatorAction())
	_ = ni.ContextMenu().Actions().Add(exit)
	ni.MouseDown().Attach(func(_, _ int, button walk.MouseButton) {
		if button == walk.LeftButton {
			g.showFromTray()
		}
	})
	_ = ni.SetVisible(true)

	// Minimising also goes to the tray instead of the taskbar
	// (unless the user turned that off in Settings).
	g.mw.SizeChanged().Attach(func() {
		if g.settings.MinimizeToTray && win.IsIconic(g.mw.Handle()) {
			g.hideToTray()
		}
	})
	g.mw.Closing().Attach(func(canceled *bool, _ walk.CloseReason) {
		if g.exiting || !g.settings.CloseToTray {
			// Real quit: remove the tray icon now so no ghost icon
			// is left behind; mw.Run returns, main returns, and the
			// process (server included) ends with it.
			if g.tray != nil {
				_ = g.tray.SetVisible(false)
				_ = g.tray.Dispose()
				g.tray = nil
			}
			return
		}
		*canceled = true
		g.hideToTray()
	})
}

func (g *gui) hideToTray() {
	g.mw.Hide()
	if g.tray != nil && !g.trayHintShown {
		g.trayHintShown = true
		_ = g.tray.ShowInfo("Ym_Bridge", g.s().TrayHint)
	}
}

func (g *gui) showFromTray() {
	win.ShowWindow(g.mw.Handle(), win.SW_RESTORE)
	g.mw.Show()
	// Bring it to the front even if it was minimised behind others.
	_ = g.mw.Activate()
}

// applyColors applies the selected theme's colours to every page.
func (g *gui) applyColors() {
	pal := paletteFor(g.settings.Theme)
	for _, b := range g.brushes {
		b.Dispose()
	}
	g.brushes = nil
	brush := func(c walk.Color) *walk.SolidColorBrush {
		b, err := walk.NewSolidColorBrush(c)
		if err != nil {
			return nil
		}
		g.brushes = append(g.brushes, b)
		return b
	}
	bg, surface, header := brush(pal.bg), brush(pal.surface), brush(pal.header)
	g.mw.SetBackground(bg)
	if g.contentComp != nil {
		g.contentComp.SetBackground(bg)
	}
	g.headerComp.SetBackground(header)
	for _, c := range []*walk.Composite{
		g.homePage, g.settingsPage, g.aboutPage, g.welcomePage,
		g.settingsBarComp, g.aboutBarComp, g.welcomeBarComp,
	} {
		if c != nil {
			c.SetBackground(bg)
		}
	}
	if g.settingsScroll != nil {
		g.settingsScroll.SetBackground(bg)
	}
	for _, c := range g.sectionComps {
		if c != nil {
			c.SetBackground(surface)
		}
	}
	if g.welcomeCard != nil {
		g.welcomeCard.SetBackground(surface)
	}
	if g.aboutCard != nil {
		g.aboutCard.SetBackground(surface)
	}
	// Page titles + every Sona-style row title in the main text
	// colour; section headers and row icons in the accent colour;
	// every row value/description muted.
	for _, lbl := range []*walk.Label{
		g.settingsTitleLbl, g.aboutTitleLbl, g.aboutNameLbl,
		g.rowLanguageLbl, g.rowThemeLbl, g.rowSaveDirLbl,
		g.rowCloseTrayLbl, g.rowMinTrayLbl,
		g.rowAutoUpdateLbl, g.rowCheckUpdateLbl,
		g.aboutVersionTitle, g.aboutDevTitle,
		g.aboutLicenseTitle, g.aboutRepoTitle, g.aboutUpdateTitle,
	} {
		if lbl != nil {
			lbl.SetTextColor(pal.text)
		}
	}
	for _, lbl := range []*walk.Label{
		g.secLanguageLbl, g.secAppearanceLbl, g.secSaveDirLbl,
		g.secBackgroundLbl, g.secUpdatesLbl,
	} {
		if lbl != nil {
			lbl.SetTextColor(pal.accent)
		}
	}
	for _, lbl := range g.iconLbls {
		if lbl != nil {
			lbl.SetTextColor(pal.accent)
		}
	}
	for _, lbl := range []*walk.Label{
		g.langValueLbl, g.themeValueLbl, g.settingsSaveLbl,
		g.closeTrayDescLbl, g.minTrayDescLbl, g.autoUpdateDescLbl,
		g.updateStatusLbl, g.settingsSavedLbl,
		g.aboutVersionLbl, g.aboutDescLbl, g.aboutDevLbl,
		g.aboutLicenseLbl, g.aboutRepoLbl, g.updateStatusLbl2,
	} {
		if lbl != nil {
			lbl.SetTextColor(pal.muted)
		}
	}
	if g.list != nil {
		g.list.SetBackground(surface)
	}
	for _, lbl := range []*walk.Label{g.titleLbl, g.statusLbl} {
		lbl.SetTextColor(pal.headerText)
	}
	for _, lbl := range []*walk.Label{g.scanLbl, g.histLbl, g.previewLbl} {
		lbl.SetTextColor(pal.accent)
	}
	for _, lbl := range []*walk.Label{g.addrLbl, g.hintLbl, g.dragLbl, g.progLbl} {
		lbl.SetTextColor(pal.muted)
	}
	for _, lbl := range []*walk.Label{g.codeLbl, g.saveLbl} {
		lbl.SetTextColor(pal.text)
	}
	for _, te := range []*walk.TextEdit{g.input, g.preview} {
		te.SetBackground(surface)
		te.SetTextColor(pal.text)
	}
	// QR stays on white so phones can scan it.
	g.qrView.SetBackground(brush(walk.RGB(255, 255, 255)))
	g.mw.Invalidate()
}

func (g *gui) setStatus(count int) {
	g.conns = count
	if count > 0 {
		g.statusLbl.SetText(g.s().Connected)
	} else {
		g.statusLbl.SetText(g.s().Waiting)
	}
}

// refreshQR redraws the QR + address list when candidates change.
func (g *gui) refreshQR() {
	cands := candidates()
	hosts := make([]string, len(cands))
	for i, c := range cands {
		hosts[i] = c.IP
	}
	sig := strings.Join(hosts, ",")
	if sig == g.qrSig {
		return
	}
	g.qrSig = sig
	if pngBytes, err := qrcode.Encode(pairURL(g.app.code, cands), qrcode.Medium, 600); err == nil {
		if img, err := png.Decode(bytes.NewReader(pngBytes)); err == nil {
			if bmp, err := walk.NewBitmapFromImage(img); err == nil {
				_ = g.qrView.SetImage(bmp)
			}
		}
	}
	g.codeLbl.SetText(g.s().PairCode + g.app.code)
	lines := make([]string, len(cands))
	for i, c := range cands {
		mark := ""
		if i == 0 {
			mark = g.s().MostLikely
		}
		lines[i] = fmt.Sprintf("%s:%d — %s%s", c.IP, httpPort, c.Iface, mark)
	}
	g.addrLbl.SetText(strings.Join(lines, "\n"))
}

func (g *gui) noteLine(n Note) string {
	s := g.s()
	who := s.FromPhone
	if n.From == "laptop" {
		who = s.FromLaptop
	}
	when := time.UnixMilli(n.Time).Format("15:04")
	pin := ""
	if n.Pinned {
		pin = "★ "
	}
	if n.Kind == "file" {
		return fmt.Sprintf("%s%s %s  •  %s  •  %s  •  %s",
			pin, s.FileTag, n.FileName, humanSizeLang(n.Size, g.lang()), who, when)
	}
	text := strings.Join(strings.Fields(n.Text), " ")
	if r := []rune(text); len(r) > 140 {
		text = string(r[:140]) + "…"
	}
	return fmt.Sprintf("%s%s  •  %s  •  %s", pin, text, who, when)
}

func (g *gui) setNotes(notes []Note) {
	selectedID := ""
	if i := g.list.CurrentIndex(); i >= 0 && i < len(g.notes) {
		selectedID = g.notes[i].ID
	}
	g.notes = notes
	lines := make([]string, len(notes))
	for i, n := range notes {
		lines[i] = g.noteLine(n)
	}
	_ = g.list.SetModel(lines)
	for i, n := range notes {
		if n.ID == selectedID {
			_ = g.list.SetCurrentIndex(i)
			break
		}
	}
	g.updatePreview()
}

// updatePreview shows the selected item in full: whole text, or file
// details including where it lives on the laptop.
func (g *gui) updatePreview() {
	s := g.s()
	n, ok := g.selected()
	if !ok {
		_ = g.preview.SetText(s.PreviewEmpty)
		return
	}
	who := s.FromPhone
	if n.From == "laptop" {
		who = s.FromLaptop
	}
	when := time.UnixMilli(n.Time).Format("2006-01-02 15:04")
	if n.Kind == "file" {
		path := "—"
		if rec, found := g.app.files.lookup(n.TransferID); found {
			path = rec.Path
		}
		_ = g.preview.SetText(fmt.Sprintf(s.PreviewFile,
			n.FileName, humanSizeLang(n.Size, g.lang()), who, when, path))
		return
	}
	_ = g.preview.SetText(fmt.Sprintf(s.PreviewText, who, when, n.Text))
}

func (g *gui) selected() (Note, bool) {
	i := g.list.CurrentIndex()
	if i < 0 || i >= len(g.notes) {
		return Note{}, false
	}
	return g.notes[i], true
}

func (g *gui) sendText() {
	text := strings.TrimSpace(g.input.Text())
	if text == "" {
		return
	}
	g.app.hub.addNote(Note{Kind: "text", Text: text, From: "laptop"})
	_ = g.input.SetText("")
}

func (g *gui) pickFiles() {
	s := g.s()
	dlg := &walk.FileDialog{
		Title:  s.PickFilesTitle,
		Filter: s.AllFilesFilter,
	}
	ok, err := dlg.ShowOpenMultiple(g.mw)
	if err != nil {
		walk.MsgBox(g.mw, "Ym_Bridge", err.Error(), walk.MsgBoxIconError|walk.MsgBoxOK)
		return
	}
	if ok && len(dlg.FilePaths) > 0 {
		g.attach(dlg.FilePaths)
	}
}

func (g *gui) pickFolder() {
	dlg := &walk.FileDialog{Title: g.s().PickFolderTitle}
	ok, err := dlg.ShowBrowseFolder(g.mw)
	if err != nil {
		walk.MsgBox(g.mw, "Ym_Bridge", err.Error(), walk.MsgBoxIconError|walk.MsgBoxOK)
		return
	}
	if ok && dlg.FilePath != "" {
		g.attach([]string{dlg.FilePath})
	}
}

// attach handles picked/dropped paths: files attach directly,
// folders are zipped (streaming, in the background) into
// saveDir/outgoing and then attached as ordinary file notes.
func (g *gui) attach(paths []string) {
	var files []string
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			go g.zipAndAttach(p)
		} else {
			files = append(files, p)
		}
	}
	if len(files) == 0 {
		return
	}
	_, errs := g.app.files.Attach(files)
	if len(errs) > 0 {
		msgs := make([]string, len(errs))
		for i, e := range errs {
			msgs[i] = e.Error()
		}
		walk.MsgBox(g.mw, g.s().AttachFailed,
			strings.Join(msgs, "\n"), walk.MsgBoxIconWarning|walk.MsgBoxOK)
	}
}

// zipAndAttach runs on its own goroutine; all UI updates marshal
// back through Synchronize. Progress shares the transfer bar.
func (g *gui) zipAndAttach(dir string) {
	name := filepath.Base(dir)
	g.mw.Synchronize(func() {
		g.zipName, g.zipDone, g.zipTotal, g.zipResult = name, 0, 0, ""
		g.lastProg = nil
		g.renderProgress()
	})
	var last time.Time
	zipPath, skipped, err := zipFolder(dir, outgoingDir(g.app.saveDir),
		func(done, total int64, _ string) {
			if time.Since(last) < 100*time.Millisecond && done < total {
				return
			}
			last = time.Now()
			g.mw.Synchronize(func() {
				g.zipDone, g.zipTotal = done, total
				g.renderProgress()
			})
		})
	if err != nil {
		g.mw.Synchronize(func() {
			g.zipName = ""
			g.renderProgress()
			walk.MsgBox(g.mw, g.s().ZipFailed,
				fmt.Sprintf("%s: %v", name, err),
				walk.MsgBoxIconError|walk.MsgBoxOK)
		})
		return
	}
	notes, errs := g.app.files.Attach([]string{zipPath})
	g.mw.Synchronize(func() {
		g.zipName = ""
		if len(notes) > 0 {
			g.zipResult = fmt.Sprintf(g.s().ZipDone,
				notes[0].FileName, humanSizeLang(notes[0].Size, g.lang()))
		}
		g.renderProgress()
		// Clear the finished line after a few seconds, like transfers.
		time.AfterFunc(6*time.Second, func() {
			g.mw.Synchronize(func() {
				if g.zipName == "" && g.lastProg == nil {
					g.zipResult = ""
					g.renderProgress()
				}
			})
		})
		if len(errs) > 0 {
			walk.MsgBox(g.mw, g.s().AttachFailed, errs[0].Error(),
				walk.MsgBoxIconWarning|walk.MsgBoxOK)
		}
		if len(skipped) > 0 {
			shown := skipped
			more := ""
			if len(shown) > 20 {
				more = fmt.Sprintf("\n… +%d", len(shown)-20)
				shown = shown[:20]
			}
			walk.MsgBox(g.mw, g.s().ZipSkipped,
				strings.Join(shown, "\n")+more,
				walk.MsgBoxIconWarning|walk.MsgBoxOK)
		}
	})
}

func (g *gui) copySelected() {
	n, ok := g.selected()
	if !ok {
		return
	}
	text := n.Text
	if n.Kind == "file" {
		text = n.FileName
		if rec, found := g.app.files.lookup(n.TransferID); found {
			text = rec.Path
		}
	}
	_ = walk.Clipboard().SetText(text)
}

func (g *gui) pinSelected() {
	if n, ok := g.selected(); ok {
		g.app.hub.apply(Msg{Type: "pin", ID: n.ID})
	}
}

func (g *gui) deleteSelected() {
	if n, ok := g.selected(); ok {
		g.app.hub.apply(Msg{Type: "delete", ID: n.ID})
	}
}

func (g *gui) clearAll() {
	if len(g.notes) == 0 {
		return
	}
	if walk.MsgBox(g.mw, "Ym_Bridge", g.s().ClearConfirm,
		walk.MsgBoxIconQuestion|walk.MsgBoxYesNo) == walk.DlgCmdYes {
		g.app.hub.apply(Msg{Type: "clear"})
	}
}

// openSelected opens the selected file, or its folder with the file
// highlighted. Text notes just copy to the clipboard on double-click.
func (g *gui) openSelected(folder bool) {
	n, ok := g.selected()
	if !ok {
		return
	}
	if n.Kind != "file" {
		if !folder {
			g.copySelected()
		}
		return
	}
	rec, found := g.app.files.lookup(n.TransferID)
	if !found {
		walk.MsgBox(g.mw, "Ym_Bridge", g.s().FileMissing,
			walk.MsgBoxIconWarning|walk.MsgBoxOK)
		return
	}
	if folder {
		_ = exec.Command("explorer", "/select,"+rec.Path).Start()
	} else {
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", rec.Path).Start()
	}
}

func (g *gui) setProgress(p Progress) {
	g.progID = p.ID
	cp := p
	g.lastProg = &cp
	g.renderProgress()
	if p.Finished && p.Err == "" {
		id := p.ID
		time.AfterFunc(6*time.Second, func() {
			g.mw.Synchronize(func() {
				if g.progID == id && g.zipName == "" {
					g.lastProg = nil
					g.renderProgress()
				}
			})
		})
	}
}

// renderProgress draws whichever is active: zipping, a transfer, a
// finished-zip line, or idle. Called on language change too.
func (g *gui) renderProgress() {
	s := g.s()
	percent := func(done, total int64) int {
		if total <= 0 {
			return 0
		}
		p := int(done * 100 / total)
		if p > 100 {
			p = 100
		}
		return p
	}
	switch {
	case g.zipName != "":
		if g.zipTotal == 0 && g.zipDone == 0 {
			g.progLbl.SetText(fmt.Sprintf(s.ZipPreparing, g.zipName))
			g.progBar.SetValue(0)
		} else {
			p := percent(g.zipDone, g.zipTotal)
			g.progLbl.SetText(fmt.Sprintf(s.Zipping, g.zipName, p,
				humanSizeLang(g.zipDone, g.lang()), humanSizeLang(g.zipTotal, g.lang())))
			g.progBar.SetValue(p * 10)
		}
	case g.lastProg != nil:
		p := *g.lastProg
		dir := s.DirUp
		if p.Dir == "down" {
			dir = s.DirDown
		}
		pc := percent(p.Done, p.Total)
		switch {
		case p.Err != "":
			g.progLbl.SetText(fmt.Sprintf(s.TransferErr, p.Name, dir, p.Err,
				humanSizeLang(p.Done, g.lang()), humanSizeLang(p.Total, g.lang())))
		case p.Finished:
			g.progLbl.SetText(fmt.Sprintf(s.TransferDone, p.Name, dir,
				humanSizeLang(p.Total, g.lang())))
		default:
			g.progLbl.SetText(fmt.Sprintf(s.Transferring, p.Name, dir, pc,
				humanSizeLang(p.Done, g.lang()), humanSizeLang(p.Total, g.lang())))
		}
		g.progBar.SetValue(pc * 10)
	case g.zipResult != "":
		g.progLbl.SetText(g.zipResult)
		g.progBar.SetValue(1000)
	default:
		g.progLbl.SetText(s.NoTransfer)
		g.progBar.SetValue(0)
	}
}
