//go:build windows

package main

// In-window Settings and About pages, modelled on Sona Windows'
// settings page: a full page inside the main window with organised
// sections (appearance, language, save folder, background/tray,
// updates), reached from a small nav row under the header — NOT a
// separate settings icon/dialog (joe had that removed because it
// broke the app). Every control here is wired to real behaviour and
// applies immediately, then persists to settings.json.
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

func toggleRow(btn **walk.PushButton, onClicked func()) Widget {
	return PushButton{AssignTo: btn, OnClicked: onClicked}
}

// settingsPageWidget is the full Settings page (scrollable).
func (g *gui) settingsPageWidget() Widget {
	s := g.s()
	g.sectionComps = make([]*walk.Composite, 5)
	i := 0
	mk := func(title **walk.Label, titleText string, children ...Widget) Widget {
		idx := i
		i++
		return Composite{
			AssignTo: &g.sectionComps[idx],
			Layout:   VBox{Margins: Margins{Left: 14, Top: 10, Right: 14, Bottom: 12}, Spacing: 8},
			Children: append([]Widget{
				Label{
					AssignTo: title,
					Text:     titleText,
					Font:     Font{Family: "Segoe UI", PointSize: 12, Bold: true},
				},
			}, children...),
		}
	}
	return Composite{
		AssignTo:      &g.settingsPage,
		Visible:       false,
		StretchFactor: 1,
		Layout:        VBox{MarginsZero: true, Spacing: 0},
		Children: []Widget{
			ScrollView{
				AssignTo:        &g.settingsScroll,
				StretchFactor:   1,
				HorizontalFixed: true,
				Layout:          VBox{Margins: Margins{Left: 10, Top: 10, Right: 10, Bottom: 10}, Spacing: 10},
				Children: []Widget{
					Label{
						AssignTo: &g.settingsTitleLbl,
						Text:     s.SettingsTitle,
						Font:     Font{Family: "Segoe UI", PointSize: 16, Bold: true},
					},
					mk(&g.secAppearanceLbl, s.SecAppearance,
						Composite{
							Layout: HBox{MarginsZero: true, Spacing: 6},
							Children: []Widget{
								toggleRow(&g.btnThemeLight, func() { g.setTheme("light") }),
								toggleRow(&g.btnThemeDark, func() { g.setTheme("dark") }),
								HSpacer{},
							},
						}),
					mk(&g.secLanguageLbl, s.SecLanguage,
						Composite{
							Layout: HBox{MarginsZero: true, Spacing: 6},
							Children: []Widget{
								toggleRow(&g.btnLangAR, func() { g.setLanguage("ar") }),
								toggleRow(&g.btnLangEN, func() { g.setLanguage("en") }),
								HSpacer{},
							},
						}),
					mk(&g.secSaveDirLbl, s.SecSaveDir,
						Label{AssignTo: &g.settingsSaveLbl, EllipsisMode: EllipsisPath},
						Composite{
							Layout: HBox{MarginsZero: true, Spacing: 6},
							Children: []Widget{
								PushButton{AssignTo: &g.btnChangeSave, Text: s.ChangeSaveDir, OnClicked: g.pickSaveDir},
								PushButton{AssignTo: &g.btnResetSave, Text: s.ResetSaveDir, OnClicked: g.resetSaveDir},
								PushButton{AssignTo: &g.btnOpenSave2, Text: s.OpenSaveDir, OnClicked: func() {
									_ = exec.Command("explorer", g.app.saveDir).Start()
								}},
								HSpacer{},
							},
						}),
					mk(&g.secBackgroundLbl, s.SecBackground,
						toggleRow(&g.btnCloseTray, func() {
							g.settings.CloseToTray = !g.settings.CloseToTray
							g.persistSettings()
							g.syncSettingsWidgets()
						}),
						toggleRow(&g.btnMinTray, func() {
							g.settings.MinimizeToTray = !g.settings.MinimizeToTray
							g.persistSettings()
							g.syncSettingsWidgets()
						})),
					mk(&g.secUpdatesLbl, s.SecUpdates,
						toggleRow(&g.btnAutoUpdate, func() {
							g.settings.AutoUpdateCheck = !g.settings.AutoUpdateCheck
							g.persistSettings()
							g.syncSettingsWidgets()
						}),
						Composite{
							Layout: HBox{MarginsZero: true, Spacing: 6},
							Children: []Widget{
								PushButton{
									AssignTo:  &g.btnCheckUpdate,
									Text:      s.CheckUpdates,
									Font:      Font{Family: "Segoe UI", PointSize: 11, Bold: true},
									OnClicked: func() { g.checkUpdates(true) },
								},
								Label{AssignTo: &g.updateStatusLbl, StretchFactor: 1, EllipsisMode: EllipsisEnd},
							},
						}),
					Label{AssignTo: &g.settingsSavedLbl, Text: ""},
					VSpacer{},
				},
			},
		},
	}
}

// aboutPageWidget is the About page: identity, version, developer,
// licence, repo link and the same update check.
func (g *gui) aboutPageWidget() Widget {
	s := g.s()
	return Composite{
		AssignTo:      &g.aboutPage,
		Visible:       false,
		StretchFactor: 1,
		Layout:        VBox{Margins: Margins{Left: 10, Top: 10, Right: 10, Bottom: 10}, Spacing: 10},
		Children: []Widget{
			Composite{
				AssignTo: &g.aboutCard,
				Layout:   VBox{Margins: Margins{Left: 18, Top: 16, Right: 18, Bottom: 16}, Spacing: 8},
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
								Layout: VBox{MarginsZero: true, Spacing: 2},
								Children: []Widget{
									Label{
										Text: AppName,
										Font: Font{Family: "Segoe UI", PointSize: 20, Bold: true},
									},
									Label{AssignTo: &g.aboutVersionLbl},
								},
							},
							HSpacer{},
						},
					},
					Label{AssignTo: &g.aboutTitleLbl, Text: s.AboutTitle,
						Font: Font{Family: "Segoe UI", PointSize: 13, Bold: true}},
					Label{AssignTo: &g.aboutDescLbl, Text: s.AboutDesc},
					Label{AssignTo: &g.aboutDevLbl},
					Label{AssignTo: &g.aboutLicenseLbl},
					Label{AssignTo: &g.aboutRepoLbl, Text: s.AboutRepo},
					Label{Text: RepoURL, Font: Font{Family: "Segoe UI", PointSize: 11, Bold: true}},
					Composite{
						Layout: HBox{MarginsZero: true, Spacing: 6},
						Children: []Widget{
							PushButton{AssignTo: &g.btnOpenRepo, Text: s.OpenRepo, OnClicked: func() {
								_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", RepoURL).Start()
							}},
							PushButton{
								AssignTo:  &g.btnCheckUpdate2,
								Text:      s.CheckUpdates,
								Font:      Font{Family: "Segoe UI", PointSize: 11, Bold: true},
								OnClicked: func() { g.checkUpdates(true) },
							},
							HSpacer{},
						},
					},
					Label{AssignTo: &g.updateStatusLbl2, EllipsisMode: EllipsisEnd},
				},
			},
			VSpacer{},
		},
	}
}

// showPage switches the visible page: 0 home, 1 settings, 2 about.
func (g *gui) showPage(page int) {
	g.page = page
	g.homePage.SetVisible(page == 0)
	g.settingsPage.SetVisible(page == 1)
	g.aboutPage.SetVisible(page == 2)
	for i, b := range []*walk.PushButton{g.navHome, g.navSettings, g.navAbout} {
		font, _ := walk.NewFont("Segoe UI", 11, walk.FontBold)
		if i != page {
			font, _ = walk.NewFont("Segoe UI", 11, 0)
		}
		if font != nil {
			b.SetFont(font)
		}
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

// syncSettingsWidgets redraws every settings control from g.settings.
func (g *gui) syncSettingsWidgets() {
	s := g.s()
	g.btnThemeLight.SetText(checkGlyph(g.settings.Theme == "light") + s.ThemeLight)
	g.btnThemeDark.SetText(checkGlyph(g.settings.Theme == "dark") + s.ThemeDark)
	g.btnLangAR.SetText(checkGlyph(g.settings.Language == "ar") + s.LangArabic)
	g.btnLangEN.SetText(checkGlyph(g.settings.Language == "en") + s.LangEnglish)
	g.settingsSaveLbl.SetText(fmt.Sprintf(s.SaveDirCurrent, g.app.saveDir))
	g.btnCloseTray.SetText(checkGlyph(g.settings.CloseToTray) + s.CloseToTray)
	g.btnMinTray.SetText(checkGlyph(g.settings.MinimizeToTray) + s.MinimizeToTray)
	g.btnAutoUpdate.SetText(checkGlyph(g.settings.AutoUpdateCheck) + s.AutoUpdateCheck)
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
	g.navHome.SetText(s.NavHome)
	g.navSettings.SetText(s.NavSettings)
	g.navAbout.SetText(s.NavAbout)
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
	// Settings page
	g.settingsTitleLbl.SetText(s.SettingsTitle)
	g.secAppearanceLbl.SetText(s.SecAppearance)
	g.secLanguageLbl.SetText(s.SecLanguage)
	g.secSaveDirLbl.SetText(s.SecSaveDir)
	g.secBackgroundLbl.SetText(s.SecBackground)
	g.secUpdatesLbl.SetText(s.SecUpdates)
	g.btnChangeSave.SetText(s.ChangeSaveDir)
	g.btnResetSave.SetText(s.ResetSaveDir)
	g.btnOpenSave2.SetText(s.OpenSaveDir)
	g.btnCheckUpdate.SetText(s.CheckUpdates)
	g.setUpdateStatus(fmt.Sprintf(s.UpdateIdle, Version))
	// About page
	g.aboutTitleLbl.SetText(s.AboutTitle)
	g.aboutVersionLbl.SetText(fmt.Sprintf(s.AboutVersion, Version))
	g.aboutDescLbl.SetText(s.AboutDesc)
	g.aboutDevLbl.SetText(fmt.Sprintf(s.AboutDeveloper, DeveloperName))
	g.aboutLicenseLbl.SetText(fmt.Sprintf(s.AboutLicense, LicenseName))
	g.aboutRepoLbl.SetText(s.AboutRepo)
	g.btnOpenRepo.SetText(s.OpenRepo)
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
