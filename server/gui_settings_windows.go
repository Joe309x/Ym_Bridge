//go:build windows

package main

// Settings and About as a second layer, modelled on Sona's settings
// page: each is a full page of its own (the home header and home
// content are hidden while it is open) with a back button and page
// title in its top bar, organised sections, and every row in the
// Sona shape — icon/symbol + title + current value or description,
// with the control (choice buttons or an on/off switch button) at
// the row's end. They are opened only from the labelled buttons in
// the home header: no permanent nav bar, no side section, and no
// separate settings icon/dialog (joe had that removed because it
// broke the app). Every control is wired to real behaviour, applies
// immediately, and persists to settings.json.
//
// Toggle/radio choices are PushButtons with a ✓/○ state glyph rather
// than native CheckBox/RadioButton controls: lxn/walk cannot set the
// text colour of those, so in the dark theme their labels would be
// black-on-dark. Buttons stay OS-light in both themes, like every
// other button in the app, and remain readable.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

// pageBar is the top bar of a full second-layer page: a clear back
// button (arrow towards the start side, so → in Arabic RTL and ←
// in English) that returns to the home page, then the page title.
func (g *gui) pageBar(bar **walk.Composite, back **walk.PushButton,
	title **walk.Label, titleText string, trailing ...Widget) Widget {
	s := g.s()
	children := []Widget{
		PushButton{
			AssignTo:  back,
			Text:      s.Back,
			Font:      Font{Family: "Segoe UI", PointSize: 12, Bold: true},
			MinSize:   Size{Width: 110, Height: 38},
			OnClicked: func() { g.showPage(0) },
		},
		Label{
			AssignTo: title,
			Text:     titleText,
			Font:     Font{Family: "Segoe UI", PointSize: 17, Bold: true},
		},
		HSpacer{},
	}
	children = append(children, trailing...)
	return Composite{
		AssignTo: bar,
		Layout:   HBox{Margins: Margins{Left: 12, Top: 10, Right: 12, Bottom: 6}, Spacing: 12},
		Children: children,
	}
}

// settingRow is one Sona-style row: icon/symbol, then title with the
// current value (or a short description) under it, then the row's
// controls at the end. value may be nil only via a real label —
// every row here shows a value/status.
func (g *gui) settingRow(icon string, title **walk.Label, titleText string,
	value **walk.Label, ellipsis EllipsisMode, controls ...Widget) Widget {
	idx := g.iconIdx
	g.iconIdx++
	children := []Widget{
		Label{
			AssignTo:      &g.iconLbls[idx],
			Text:          icon,
			Font:          Font{Family: "Segoe UI", PointSize: 16},
			MinSize:       Size{Width: 38},
			TextAlignment: AlignCenter,
		},
		Composite{
			StretchFactor: 1,
			Layout:        VBox{MarginsZero: true, Spacing: 2},
			Children: []Widget{
				Label{
					AssignTo: title,
					Text:     titleText,
					Font:     Font{Family: "Segoe UI", PointSize: 12, Bold: true},
				},
				Label{
					AssignTo:     value,
					Font:         Font{Family: "Segoe UI", PointSize: 10},
					EllipsisMode: ellipsis,
				},
			},
		},
	}
	children = append(children, controls...)
	return Composite{
		Layout:   HBox{Margins: Margins{Left: 8, Top: 8, Right: 8, Bottom: 8}, Spacing: 12},
		Children: children,
	}
}

// switchButton is the on/off control at a toggle row's end; its
// text (✓ مفعّل / ○ مقفول, ✓ On / ○ Off) is set by
// syncSettingsWidgets from the real setting.
func switchButton(btn **walk.PushButton, onClicked func()) Widget {
	return PushButton{
		AssignTo:  btn,
		MinSize:   Size{Width: 104, Height: 34},
		Font:      Font{Family: "Segoe UI", PointSize: 11, Bold: true},
		OnClicked: onClicked,
	}
}

func choiceButtons(btns ...Widget) Widget {
	return Composite{
		Layout:   HBox{MarginsZero: true, Spacing: 6},
		Children: btns,
	}
}

// settingsPageWidget is the full Settings page: back+title bar over
// a scrollable column of sections in the order language, appearance,
// save folder, background/tray, updates.
func (g *gui) settingsPageWidget() Widget {
	s := g.s()
	g.sectionComps = make([]*walk.Composite, 5)
	g.iconLbls = make([]*walk.Label, 20)
	g.iconIdx = 0
	i := 0
	// mk is one section: accent section title above a rounded card
	// holding its rows (the card is what applyColors paints).
	mk := func(title **walk.Label, titleText string, rows ...Widget) Widget {
		idx := i
		i++
		return Composite{
			Layout: VBox{MarginsZero: true, Spacing: 6},
			Children: []Widget{
				Label{
					AssignTo: title,
					Text:     titleText,
					Font:     Font{Family: "Segoe UI", PointSize: 12, Bold: true},
				},
				Composite{
					AssignTo: &g.sectionComps[idx],
					Layout:   VBox{Margins: Margins{Left: 8, Top: 4, Right: 8, Bottom: 4}, Spacing: 2},
					Children: rows,
				},
			},
		}
	}
	return Composite{
		AssignTo:      &g.settingsPage,
		Visible:       false,
		StretchFactor: 1,
		Layout:        VBox{MarginsZero: true, Spacing: 0},
		Children: []Widget{
			g.pageBar(&g.settingsBarComp, &g.btnBackSettings,
				&g.settingsTitleLbl, s.SettingsTitle,
				Label{AssignTo: &g.settingsSavedLbl, Text: ""}),
			ScrollView{
				AssignTo:        &g.settingsScroll,
				StretchFactor:   1,
				HorizontalFixed: true,
				Layout:          VBox{Margins: Margins{Left: 14, Top: 6, Right: 14, Bottom: 14}, Spacing: 16},
				Children: []Widget{
					mk(&g.secLanguageLbl, s.SecLanguage,
						g.settingRow("🌐", &g.rowLanguageLbl, s.RowLanguage,
							&g.langValueLbl, EllipsisEnd,
							choiceButtons(
								PushButton{AssignTo: &g.btnLangAR, OnClicked: func() { g.setLanguage("ar") }},
								PushButton{AssignTo: &g.btnLangEN, OnClicked: func() { g.setLanguage("en") }},
							))),
					mk(&g.secAppearanceLbl, s.SecAppearance,
						g.settingRow("🌙", &g.rowThemeLbl, s.RowTheme,
							&g.themeValueLbl, EllipsisEnd,
							choiceButtons(
								PushButton{AssignTo: &g.btnThemeLight, OnClicked: func() { g.setTheme("light") }},
								PushButton{AssignTo: &g.btnThemeDark, OnClicked: func() { g.setTheme("dark") }},
							))),
					mk(&g.secSaveDirLbl, s.SecSaveDir,
						g.settingRow("📁", &g.rowSaveDirLbl, s.RowSaveDir,
							&g.settingsSaveLbl, EllipsisPath,
							choiceButtons(
								PushButton{AssignTo: &g.btnChangeSave, Text: s.ChangeSaveDir, OnClicked: g.pickSaveDir},
								PushButton{AssignTo: &g.btnResetSave, Text: s.ResetSaveDir, OnClicked: g.resetSaveDir},
								PushButton{AssignTo: &g.btnOpenSave2, Text: s.OpenSaveDir, OnClicked: func() {
									_ = exec.Command("explorer", g.app.saveDir).Start()
								}},
							))),
					mk(&g.secBackgroundLbl, s.SecBackground,
						g.settingRow("▣", &g.rowCloseTrayLbl, s.CloseToTray,
							&g.closeTrayDescLbl, EllipsisEnd,
							switchButton(&g.btnCloseTray, func() {
								g.settings.CloseToTray = !g.settings.CloseToTray
								g.persistSettings()
								g.syncSettingsWidgets()
							})),
						g.settingRow("▁", &g.rowMinTrayLbl, s.MinimizeToTray,
							&g.minTrayDescLbl, EllipsisEnd,
							switchButton(&g.btnMinTray, func() {
								g.settings.MinimizeToTray = !g.settings.MinimizeToTray
								g.persistSettings()
								g.syncSettingsWidgets()
							}))),
					mk(&g.secUpdatesLbl, s.SecUpdates,
						g.settingRow("🔄", &g.rowAutoUpdateLbl, s.AutoUpdateCheck,
							&g.autoUpdateDescLbl, EllipsisEnd,
							switchButton(&g.btnAutoUpdate, func() {
								g.settings.AutoUpdateCheck = !g.settings.AutoUpdateCheck
								g.persistSettings()
								g.syncSettingsWidgets()
							})),
						g.settingRow("🔍", &g.rowCheckUpdateLbl, s.RowCheckUpdate,
							&g.updateStatusLbl, EllipsisEnd,
							PushButton{
								AssignTo:  &g.btnCheckUpdate,
								Text:      s.CheckUpdates,
								Font:      Font{Family: "Segoe UI", PointSize: 11, Bold: true},
								OnClicked: func() { g.checkUpdates(true) },
							})),
					VSpacer{},
				},
			},
		},
	}
}

// aboutPageWidget is the full About page in the same style:
// back+title bar, identity card, then icon+title+value rows for
// version, developer, licence, repo and the update check.
func (g *gui) aboutPageWidget() Widget {
	s := g.s()
	return Composite{
		AssignTo:      &g.aboutPage,
		Visible:       false,
		StretchFactor: 1,
		Layout:        VBox{MarginsZero: true, Spacing: 0},
		Children: []Widget{
			g.pageBar(&g.aboutBarComp, &g.btnBackAbout,
				&g.aboutTitleLbl, s.AboutTitle),
			Composite{
				StretchFactor: 1,
				Layout:        VBox{Margins: Margins{Left: 14, Top: 6, Right: 14, Bottom: 14}, Spacing: 10},
				Children: []Widget{
					Composite{
						AssignTo: &g.aboutCard,
						Layout:   VBox{Margins: Margins{Left: 14, Top: 12, Right: 14, Bottom: 8}, Spacing: 6},
						Children: []Widget{
							Composite{
								Layout: HBox{MarginsZero: true, Spacing: 14},
								Children: []Widget{
									ImageView{
										AssignTo: &g.aboutLogo,
										MinSize:  Size{Width: 72, Height: 72},
										MaxSize:  Size{Width: 72, Height: 72},
										Mode:     ImageViewModeShrink,
									},
									Composite{
										StretchFactor: 1,
										Layout:        VBox{MarginsZero: true, Spacing: 4},
										Children: []Widget{
											Label{
												AssignTo: &g.aboutNameLbl,
												Text:     AppName,
												Font:     Font{Family: "Segoe UI", PointSize: 20, Bold: true},
											},
											Label{AssignTo: &g.aboutDescLbl, Text: s.AboutDesc},
										},
									},
								},
							},
							g.settingRow("ℹ", &g.aboutVersionTitle, s.AboutVersion,
								&g.aboutVersionLbl, EllipsisEnd),
							g.settingRow("👤", &g.aboutDevTitle, s.AboutDeveloper,
								&g.aboutDevLbl, EllipsisEnd),
							g.settingRow("📜", &g.aboutLicenseTitle, s.AboutLicenseTitle,
								&g.aboutLicenseLbl, EllipsisEnd),
							g.settingRow("🔗", &g.aboutRepoTitle, s.AboutRepo,
								&g.aboutRepoLbl, EllipsisEnd,
								PushButton{AssignTo: &g.btnOpenRepo, Text: s.OpenRepo, OnClicked: func() {
									_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", RepoURL).Start()
								}}),
							g.settingRow("👋", &g.aboutWelcomeTitle, s.WelcomeAgain,
							&g.aboutWelcomeLbl, EllipsisEnd,
							PushButton{AssignTo: &g.btnOpenWelcome, Text: s.WelcomeStart, OnClicked: func() { g.showPage(3) }}),
						g.settingRow("🔄", &g.aboutUpdateTitle, s.SecUpdates,
								&g.updateStatusLbl2, EllipsisEnd,
								PushButton{
									AssignTo:  &g.btnCheckUpdate2,
									Text:      s.CheckUpdates,
									Font:      Font{Family: "Segoe UI", PointSize: 11, Bold: true},
									OnClicked: func() { g.checkUpdates(true) },
								}),
						},
					},
					VSpacer{},
				},
			},
		},
	}
}

// welcomePageWidget is the first-run pairing guide: a full page in
// the same second layer, three steps, one start button. Shown once
// (Settings.WelcomeSeen), reopenable from About.
func (g *gui) welcomePageWidget() Widget {
	s := g.s()
	step := func(lbl **walk.Label, text string) Widget {
		return Label{
			AssignTo: lbl, Text: text,
			Font: Font{Family: "Segoe UI", PointSize: 13},
		}
	}
	return Composite{
		AssignTo:      &g.welcomePage,
		Visible:       false,
		StretchFactor: 1,
		Layout:        VBox{MarginsZero: true, Spacing: 0},
		Children: []Widget{
			g.pageBar(&g.welcomeBarComp, &g.btnBackWelcome,
				&g.welcomeTitleLbl, s.WelcomeTitle),
			Composite{
				StretchFactor: 1,
				Layout:        VBox{Margins: Margins{Left: 14, Top: 6, Right: 14, Bottom: 14}, Spacing: 14},
				Children: []Widget{
					Composite{
						AssignTo: &g.welcomeCard,
						Layout:   VBox{Margins: Margins{Left: 18, Top: 16, Right: 18, Bottom: 16}, Spacing: 14},
						Children: []Widget{
							Label{
								AssignTo: &g.welcomeIntroLbl, Text: s.WelcomeIntro,
								Font: Font{Family: "Segoe UI", PointSize: 14, Bold: true},
							},
							step(&g.welcomeStep1Lbl, s.WelcomeStep1),
							step(&g.welcomeStep2Lbl, s.WelcomeStep2),
							step(&g.welcomeStep3Lbl, s.WelcomeStep3),
						},
					},
					PushButton{
						AssignTo:  &g.btnWelcomeStart,
						Text:      s.WelcomeStart,
						Font:      Font{Family: "Segoe UI", PointSize: 14, Bold: true},
						MinSize:   Size{Height: 48},
						OnClicked: g.dismissWelcome,
					},
					VSpacer{},
				},
			},
		},
	}
}

// dismissWelcome marks the guide seen and lands on Home, where the
// QR code for pairing is.
func (g *gui) dismissWelcome() {
	if !g.settings.WelcomeSeen {
		g.settings.WelcomeSeen = true
		g.persistSettings()
	}
	g.showPage(0)
}

// showPage switches the visible layer: 0 home, 1 settings, 2 about,
// 3 welcome.
// Settings/About replace the whole window content — the home header
// (with the entry buttons) and the home page hide, and the full
// page's own back+title bar is the only way back. There is no
// permanent nav bar.
func (g *gui) showPage(page int) {
	if g.page == 3 && page == 0 && !g.settings.WelcomeSeen {
		g.settings.WelcomeSeen = true
		g.persistSettings()
	}
	g.page = page
	g.headerComp.SetVisible(page == 0)
	g.homePage.SetVisible(page == 0)
	g.settingsPage.SetVisible(page == 1)
	g.aboutPage.SetVisible(page == 2)
	if g.welcomePage != nil {
		g.welcomePage.SetVisible(page == 3)
	}
	g.mw.Invalidate()
}

// persistSettings saves settings.json and confirms briefly on the page.
func (g *gui) persistSettings() {
	g.app.settings = g.settings
	if err := g.settings.save(g.app.dir); err != nil {
		walk.MsgBox(g.mw, AppName, err.Error(), walk.MsgBoxIconWarning|walk.MsgBoxOK)
		return
	}
	if g.settingsSavedLbl != nil {
		g.settingsSavedLbl.SetText(g.s().SettingsSaved)
	}
}

func checkGlyph(on bool) string {
	if on {
		return "✓ "
	}
	return "○ "
}

func switchText(on bool, s uiStrings) string {
	if on {
		return "✓ " + s.ToggleOn
	}
	return "○ " + s.ToggleOff
}

// syncSettingsWidgets redraws every settings row from g.settings:
// each row's value under its title plus its control's state.
func (g *gui) syncSettingsWidgets() {
	s := g.s()
	if g.settings.Language == "en" {
		g.langValueLbl.SetText(s.LangEnglish)
	} else {
		g.langValueLbl.SetText(s.LangArabic)
	}
	g.btnLangAR.SetText(checkGlyph(g.settings.Language == "ar") + s.LangArabic)
	g.btnLangEN.SetText(checkGlyph(g.settings.Language == "en") + s.LangEnglish)
	if g.settings.Theme == "dark" {
		g.themeValueLbl.SetText(s.ThemeDark)
	} else {
		g.themeValueLbl.SetText(s.ThemeLight)
	}
	g.btnThemeLight.SetText(checkGlyph(g.settings.Theme == "light") + s.ThemeLight)
	g.btnThemeDark.SetText(checkGlyph(g.settings.Theme == "dark") + s.ThemeDark)
	g.settingsSaveLbl.SetText(g.app.saveDir)
	g.btnCloseTray.SetText(switchText(g.settings.CloseToTray, s))
	g.btnMinTray.SetText(switchText(g.settings.MinimizeToTray, s))
	g.btnAutoUpdate.SetText(switchText(g.settings.AutoUpdateCheck, s))
}

func (g *gui) setTheme(theme string) {
	if g.settings.Theme == theme {
		return
	}
	g.settings.Theme = theme
	g.persistSettings()
	g.applyColors()
	g.syncSettingsWidgets()
}

func (g *gui) setLanguage(lang string) {
	if g.settings.Language == lang {
		return
	}
	g.settings.Language = lang
	g.persistSettings()
	g.applyLanguage()
}

// pickSaveDir / resetSaveDir change where received files land, live:
// the FileStore switches immediately (old files keep their absolute
// registry paths) and the choice persists in settings.json.
func (g *gui) pickSaveDir() {
	dlg := &walk.FileDialog{Title: g.s().PickSaveDirTitle, FilePath: g.app.saveDir}
	ok, err := dlg.ShowBrowseFolder(g.mw)
	if err != nil {
		walk.MsgBox(g.mw, AppName, err.Error(), walk.MsgBoxIconError|walk.MsgBoxOK)
		return
	}
	if ok && dlg.FilePath != "" {
		g.applySaveDir(dlg.FilePath, dlg.FilePath)
	}
}

func (g *gui) resetSaveDir() {
	g.applySaveDir(resolveSaveDir(g.app.dir), "")
}

func (g *gui) applySaveDir(dir, stored string) {
	if err := g.app.files.setSaveDir(dir); err != nil {
		walk.MsgBox(g.mw, AppName, err.Error(), walk.MsgBoxIconError|walk.MsgBoxOK)
		return
	}
	g.app.saveDir = dir
	g.settings.SaveDir = stored
	g.persistSettings()
	g.saveLbl.SetText(g.s().SaveDirPrefix + dir)
	g.syncSettingsWidgets()
}

// applyLanguage re-renders every visible string in the new language,
// including tray menu, history lines and progress, and flips RTL.
func (g *gui) applyLanguage() {
	s := g.s()
	rtl := g.rtl()
	_ = g.mw.SetTitle(s.Title)
	_ = g.mw.SetRightToLeftLayout(rtl)
	_ = g.mw.SetRightToLeftReading(rtl)
	g.titleLbl.SetText(s.Title)
	g.setStatus(g.conns)
	g.btnOpenSettings.SetText("⚙ " + s.OpenSettings)
	g.btnOpenAbout.SetText("ℹ " + s.OpenAbout)
	g.btnBackSettings.SetText(s.Back)
	g.btnBackAbout.SetText(s.Back)
	if g.btnBackWelcome != nil {
		g.btnBackWelcome.SetText(s.Back)
	}
	g.welcomeTitleLbl.SetText(s.WelcomeTitle)
	g.welcomeIntroLbl.SetText(s.WelcomeIntro)
	g.welcomeStep1Lbl.SetText(s.WelcomeStep1)
	g.welcomeStep2Lbl.SetText(s.WelcomeStep2)
	g.welcomeStep3Lbl.SetText(s.WelcomeStep3)
	g.btnWelcomeStart.SetText(s.WelcomeStart)
	g.aboutWelcomeTitle.SetText(s.WelcomeAgain)
	g.aboutWelcomeLbl.SetText(s.WelcomeIntro)
	g.btnOpenWelcome.SetText(s.WelcomeStart)
	g.scanLbl.SetText(s.ScanQR)
	g.hintLbl.SetText(s.HotspotHint)
	g.histLbl.SetText(s.History)
	g.previewLbl.SetText(s.Preview)
	g.btnCopy.SetText(s.Copy)
	g.btnPin.SetText(s.Pin)
	g.btnOpen.SetText(s.OpenFile)
	g.btnOpenDir.SetText(s.OpenFolder)
	g.btnDelete.SetText(s.Delete)
	g.btnClear.SetText(s.ClearAll)
	g.input.SetToolTipText(s.InputTip)
	g.btnSend.SetText(s.SendText)
	g.btnAttach.SetText(s.AttachFiles)
	g.btnFolder.SetText(s.AttachFolder)
	g.dragLbl.SetText(s.DragHint)
	g.saveLbl.SetText(s.SaveDirPrefix + g.app.saveDir)
	g.btnOpenSave.SetText(s.OpenSaveDir)
	for _, w := range []interface{ SetRightToLeftReading(bool) error }{
		g.list, g.preview, g.input,
	} {
		_ = w.SetRightToLeftReading(rtl)
	}
	// Settings page: section titles, row titles and descriptions
	// (row values and switch states come from syncSettingsWidgets).
	g.settingsTitleLbl.SetText(s.SettingsTitle)
	g.secLanguageLbl.SetText(s.SecLanguage)
	g.rowLanguageLbl.SetText(s.RowLanguage)
	g.secAppearanceLbl.SetText(s.SecAppearance)
	g.rowThemeLbl.SetText(s.RowTheme)
	g.secSaveDirLbl.SetText(s.SecSaveDir)
	g.rowSaveDirLbl.SetText(s.RowSaveDir)
	g.btnChangeSave.SetText(s.ChangeSaveDir)
	g.btnResetSave.SetText(s.ResetSaveDir)
	g.btnOpenSave2.SetText(s.OpenSaveDir)
	g.secBackgroundLbl.SetText(s.SecBackground)
	g.rowCloseTrayLbl.SetText(s.CloseToTray)
	g.closeTrayDescLbl.SetText(s.CloseToTrayDesc)
	g.rowMinTrayLbl.SetText(s.MinimizeToTray)
	g.minTrayDescLbl.SetText(s.MinimizeToTrayDesc)
	g.secUpdatesLbl.SetText(s.SecUpdates)
	g.rowAutoUpdateLbl.SetText(s.AutoUpdateCheck)
	g.autoUpdateDescLbl.SetText(s.AutoUpdateDesc)
	g.rowCheckUpdateLbl.SetText(s.RowCheckUpdate)
	g.btnCheckUpdate.SetText(s.CheckUpdates)
	g.setUpdateStatus(fmt.Sprintf(s.UpdateIdle, Version))
	// About page
	g.aboutTitleLbl.SetText(s.AboutTitle)
	g.aboutDescLbl.SetText(s.AboutDesc)
	g.aboutVersionTitle.SetText(s.AboutVersion)
	g.aboutVersionLbl.SetText(Version)
	g.aboutDevTitle.SetText(s.AboutDeveloper)
	g.aboutDevLbl.SetText(DeveloperName)
	g.aboutLicenseTitle.SetText(s.AboutLicenseTitle)
	g.aboutLicenseLbl.SetText(fmt.Sprintf(s.AboutLicense, LicenseName))
	g.aboutRepoTitle.SetText(s.AboutRepo)
	g.aboutRepoLbl.SetText(RepoURL)
	g.btnOpenRepo.SetText(s.OpenRepo)
	g.aboutUpdateTitle.SetText(s.SecUpdates)
	g.btnCheckUpdate2.SetText(s.CheckUpdates)
	// Tray
	if g.tray != nil {
		_ = g.tray.SetToolTip(s.TrayRunning)
		_ = g.trayShow.SetText(s.TrayShow)
		_ = g.trayExit.SetText(s.TrayExit)
	}
	g.syncSettingsWidgets()
	g.setNotes(g.notes) // history lines carry language-specific words
	g.renderProgress()
	g.qrSig = "" // force QR code/address labels to redraw
	g.refreshQR()
	g.showPage(g.page)
	g.mw.Invalidate()
}

func (g *gui) setUpdateStatus(text string) {
	if g.updateStatusLbl != nil {
		g.updateStatusLbl.SetText(text)
	}
	if g.updateStatusLbl2 != nil {
		g.updateStatusLbl2.SetText(text)
	}
}

// checkUpdates fetches update.json off the UI thread. Automatic
// (startup) checks are silent on error and when up to date — no
// internet must never disturb the app. A newer version is offered in
// a dialog; nothing downloads without the user's approval.
func (g *gui) checkUpdates(manual bool) {
	if g.updating {
		return
	}
	g.updating = true
	if manual {
		g.setUpdateStatus(g.s().UpdateChecking)
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		m, newer, err := checkForUpdate(ctx, updateHTTPClient(), UpdateManifestURL, Version)
		g.mw.Synchronize(func() {
			g.updating = false
			s := g.s()
			if err != nil {
				if manual {
					g.setUpdateStatus(fmt.Sprintf(s.UpdateCheckFailed, err))
				}
				return // silent offline for the automatic check
			}
			if !newer {
				if manual {
					g.setUpdateStatus(fmt.Sprintf(s.UpdateUpToDate, Version))
				} else {
					g.setUpdateStatus(fmt.Sprintf(s.UpdateIdle, Version))
				}
				return
			}
			msg := fmt.Sprintf(s.UpdateAvailable, m.Version, Version,
				humanSizeLang(m.totalDownloadSize(), g.lang()), m.Notes)
			if g.lastProg != nil && !g.lastProg.Finished && g.lastProg.Err == "" {
				msg += s.TransferActiveWarn
			}
			if walk.MsgBox(g.mw, AppName, msg,
				walk.MsgBoxIconQuestion|walk.MsgBoxYesNo) == walk.DlgCmdYes {
				g.applyUpdate(m)
			} else {
				g.setUpdateStatus(fmt.Sprintf(s.UpdateIdle, Version))
			}
		})
	}()
}

// applyUpdate downloads and installs an approved update: changed data
// files first (partial, .bak + rollback in update.go), then the exe
// if the manifest carries one, followed by a self-restart.
func (g *gui) applyUpdate(m *UpdateManifest) {
	if g.updating {
		return
	}
	g.updating = true
	g.setUpdateStatus(g.s().UpdateApplying)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		client := updateHTTPClient()
		base := exeDir()
		err := applyDataFiles(ctx, client, base, m.Files)
		exeSwapped := false
		if err == nil && m.Exe != nil {
			var staged string
			if staged, err = stageExeUpdate(ctx, client, base, m.Exe); err == nil {
				var exePath string
				if exePath, err = os.Executable(); err == nil {
					_, err = swapExe(exePath, staged)
					exeSwapped = err == nil
				}
			}
		}
		g.mw.Synchronize(func() {
			g.updating = false
			s := g.s()
			if err != nil {
				g.setUpdateStatus(fmt.Sprintf(s.UpdateFailed, err))
				walk.MsgBox(g.mw, AppName, fmt.Sprintf(s.UpdateFailed, err),
					walk.MsgBoxIconWarning|walk.MsgBoxOK)
				return
			}
			if exeSwapped {
				g.setUpdateStatus(fmt.Sprintf(s.UpdateExeRestart, m.Version))
				walk.MsgBox(g.mw, AppName, fmt.Sprintf(s.UpdateExeRestart, m.Version),
					walk.MsgBoxIconInformation|walk.MsgBoxOK)
				g.restartAfterUpdate()
				return
			}
			g.setUpdateStatus(fmt.Sprintf(s.UpdateApplied, m.Version))
			walk.MsgBox(g.mw, AppName, fmt.Sprintf(s.UpdateApplied, m.Version),
				walk.MsgBoxIconInformation|walk.MsgBoxOK)
		})
	}()
}

// restartAfterUpdate launches the freshly swapped exe (it waits for
// this process to release the single-instance mutex and port via
// YMBRIDGE_AFTER_UPDATE) and exits this process for real.
func (g *gui) restartAfterUpdate() {
	exePath, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command(exePath)
	cmd.Dir = filepath.Dir(exePath)
	cmd.Env = append(os.Environ(), "YMBRIDGE_AFTER_UPDATE=1")
	if err := cmd.Start(); err != nil {
		walk.MsgBox(g.mw, AppName, err.Error(), walk.MsgBoxIconError|walk.MsgBoxOK)
		return
	}
	g.exiting = true
	if g.tray != nil {
		_ = g.tray.SetVisible(false)
		_ = g.tray.Dispose()
	}
	_ = g.mw.Close()
}
