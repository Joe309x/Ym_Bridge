package main

// uiStrings is every visible laptop-UI string. The Windows GUI
// defaults to Arabic (joe's choice) and can switch to English live
// from the in-window Settings page; both tables must stay complete.
type uiStrings struct {
	Title           string
	Waiting         string
	Connected       string
	ScanQR          string
	PairCode        string // prefix, code appended
	MostLikely      string // suffix marking the best address
	HotspotHint     string
	History         string
	Preview         string
	PreviewEmpty    string
	Copy            string
	Pin             string
	OpenFile        string
	OpenFolder      string
	Delete          string
	ClearAll        string
	InputTip        string
	SendText        string
	AttachFiles     string
	AttachFolder    string
	DragHint        string
	NoTransfer      string
	SaveDirPrefix   string
	OpenSaveDir     string
	PickFilesTitle  string
	PickFolderTitle string
	AllFilesFilter  string
	AttachFailed    string
	ClearConfirm    string
	FileMissing     string
	FromPhone       string
	FromLaptop      string
	FileTag         string
	DirUp           string // phone -> laptop
	DirDown         string // laptop -> phone
	Transferring    string // fmt: name, dir, percent, done, total
	TransferDone    string // fmt: name, dir, total
	TransferErr     string // fmt: name, dir, err, done, total
	Zipping         string // fmt: folder name, percent, done, total
	ZipPreparing    string // fmt: folder name
	ZipDone         string // fmt: zip name, size
	ZipFailed       string
	ZipSkipped      string // title; body lists skipped paths
	PreviewFile     string // fmt: name, size, from, when, path
	PreviewText     string // fmt: from, when, text
	TrayShow        string
	TrayExit        string
	TrayRunning     string
	TrayHint        string

	// Layered navigation + Settings page + About page + updates.
	// Settings/About are full pages of their own (Sona-style): the
	// home page carries the entry buttons, each full page carries a
	// back button (arrow pointing towards the start side: → in
	// Arabic RTL, ← in English) and its title.
	OpenSettings       string // home-page entry button
	OpenAbout          string // home-page entry button
	Back               string // back button on Settings/About pages
	ToggleOn           string // switch state shown on toggle rows
	ToggleOff          string
	SettingsTitle      string
	SecLanguage        string
	RowLanguage        string
	LangArabic         string
	LangEnglish        string
	SecAppearance      string
	RowTheme           string
	ThemeLight         string
	ThemeDark          string
	SecSaveDir         string
	RowSaveDir         string
	ChangeSaveDir      string
	ResetSaveDir       string
	PickSaveDirTitle   string
	SecBackground      string
	CloseToTray        string // row title
	CloseToTrayDesc    string // row value/description
	MinimizeToTray     string // row title
	MinimizeToTrayDesc string // row value/description
	SecUpdates         string
	AutoUpdateCheck    string // row title
	AutoUpdateDesc     string // row value/description
	RowCheckUpdate     string
	CheckUpdates       string
	UpdateIdle         string // fmt: current version
	UpdateChecking     string
	UpdateUpToDate     string // fmt: current version
	UpdateCheckFailed  string // fmt: error
	UpdateAvailable    string // fmt: new version, current, size, notes
	UpdateApplying     string
	UpdateApplied      string // fmt: new version (data files only)
	UpdateExeRestart   string // fmt: new version
	UpdateFailed       string // fmt: error
	AboutTitle         string
	AboutVersion       string // row title; value is the version itself
	AboutDesc          string
	AboutDeveloper     string // row title; value is the developer name
	AboutLicense       string // fmt: license (row value)
	AboutLicenseTitle  string // row title
	AboutRepo          string // row title; value is the repo URL
	OpenRepo           string
	SettingsSaved      string
	TransferActiveWarn string
	WelcomeTitle       string
	WelcomeIntro       string
	WelcomeStep1       string
	WelcomeStep2       string
	WelcomeStep3       string
	WelcomeStart       string
	WelcomeAgain       string
}

var stringsAR = uiStrings{
	Title:           "Ym_Bridge — جسر النصوص والملفات",
	Waiting:         "في انتظار الموبايل…",
	Connected:       "الموبايل متصل ✓",
	ScanQR:          "امسح الكود بالموبايل للربط",
	PairCode:        "كود الربط: ",
	MostLikely:      " (الأرجح)",
	HotspotHint:     "شغّل الهوت سبوت من الموبايل ووصّل اللاب بيه،\nأو وصّل الاتنين بنفس الواي فاي.",
	History:         "السجل (نصوص وملفات)",
	Preview:         "معاينة العنصر المحدد",
	PreviewEmpty:    "اختار عنصر من السجل عشان تشوفه كامل هنا.",
	Copy:            "نسخ",
	Pin:             "تثبيت / إلغاء",
	OpenFile:        "فتح الملف",
	OpenFolder:      "فتح مجلده",
	Delete:          "حذف",
	ClearAll:        "حذف الكل",
	InputTip:        "اكتب نص هنا ودوس «إرسال النص»",
	SendText:        "إرسال النص للموبايل",
	AttachFiles:     "إرفاق ملفات…",
	AttachFolder:    "إرسال مجلد مضغوط…",
	DragHint:        "أو اسحب ملفات أو مجلد وارميهم على النافذة",
	NoTransfer:      "مفيش نقل شغال دلوقتي",
	SaveDirPrefix:   "مجلد حفظ الملفات المستلمة: ",
	OpenSaveDir:     "فتح مجلد الحفظ",
	PickFilesTitle:  "اختار ملفات للإرسال للموبايل",
	PickFolderTitle: "اختار مجلد — هيتضغط zip ويتبعت للموبايل",
	AllFilesFilter:  "كل الملفات (*.*)|*.*",
	AttachFailed:    "Ym_Bridge — ملفات ما اترفقتش",
	ClearConfirm:    "حذف السجل كله من اللاب والموبايل؟\n(الملفات المحفوظة على اللاب هتفضل مكانها)",
	FileMissing:     "الملف ده مش مسجل على اللاب (يمكن اتحذف من السجل قبل كده).",
	FromPhone:       "الموبايل",
	FromLaptop:      "اللاب",
	FileTag:         "[ملف]",
	DirUp:           "من الموبايل للاب",
	DirDown:         "من اللاب للموبايل",
	Transferring:    "بينقل %s (%s): %d%% — %s من %s",
	TransferDone:    "اكتمل نقل %s (%s) — %s",
	TransferErr:     "نقل %s (%s): %s — وصل %s من %s",
	Zipping:         "بيضغط مجلد %s: %d%% — %s من %s",
	ZipPreparing:    "بيجهّز ضغط مجلد %s…",
	ZipDone:         "اتضغط %s (%s) واترفق في السجل للإرسال للموبايل",
	ZipFailed:       "Ym_Bridge — ضغط المجلد فشل",
	ZipSkipped:      "Ym_Bridge — حاجات اتخطّت أثناء الضغط",
	PreviewFile:     "📎 %s\nالحجم: %s • من %s • %s\nالمكان على اللاب: %s",
	PreviewText:     "من %s • %s\n\n%s",
	TrayShow:        "فتح Ym_Bridge",
	TrayExit:        "خروج",
	TrayRunning:     "Ym_Bridge شغال — النقل بيكمل في الخلفية",
	TrayHint:        "Ym_Bridge لسه شغال في علبة النظام والنقل بيكمل. دوس على الأيقونة عشان تفتحه، أو كليك يمين واختار خروج عشان تقفله خالص.",

	OpenSettings:       "الإعدادات",
	OpenAbout:          "حول",
	Back:               "→ رجوع",
	ToggleOn:           "مفعّل",
	ToggleOff:          "مقفول",
	SettingsTitle:      "الإعدادات",
	SecLanguage:        "اللغة",
	RowLanguage:        "لغة التطبيق",
	LangArabic:         "العربية",
	LangEnglish:        "English",
	SecAppearance:      "المظهر",
	RowTheme:           "وضع المظهر",
	ThemeLight:         "فاتح",
	ThemeDark:          "داكن",
	SecSaveDir:         "مجلد الحفظ",
	RowSaveDir:         "مجلد حفظ الملفات المستلمة",
	ChangeSaveDir:      "تغيير المجلد…",
	ResetSaveDir:       "رجوع للافتراضي",
	PickSaveDirTitle:   "اختار مجلد حفظ الملفات المستلمة",
	SecBackground:      "التشغيل في الخلفية / علبة النظام",
	CloseToTray:        "الإخفاء في علبة النظام عند القفل",
	CloseToTrayDesc:    "النقل بيكمل في الخلفية — ولو مقفول، قفل النافذة بيقفل البرنامج كله.",
	MinimizeToTray:     "الإخفاء في علبة النظام عند التصغير",
	MinimizeToTrayDesc: "بدل ما تفضل ظاهرة في شريط المهام.",
	SecUpdates:         "التحديثات",
	AutoUpdateCheck:    "الفحص التلقائي",
	AutoUpdateDesc:     "عند فتح البرنامج.",
	RowCheckUpdate:     "فحص يدوي",
	CheckUpdates:       "فحص التحديثات دلوقتي",
	UpdateIdle:         "الإصدار الحالي: %s",
	UpdateChecking:     "بيفحص التحديثات…",
	UpdateUpToDate:     "إنت على أحدث إصدار (%s) ✓",
	UpdateCheckFailed:  "فحص التحديثات فشل: %s",
	UpdateAvailable:    "فيه إصدار أحدث: %s (الحالي %s).\nحجم التنزيل: %s — بينزّل الملفات المتغيرة بس.\n\n%s\n\nتنزّله وتثبّته دلوقتي؟",
	UpdateApplying:     "بينزّل التحديث وبيتحقق منه…",
	UpdateApplied:      "اتثبّت تحديث %s ✓ (الملفات القديمة محفوظة .bak)",
	UpdateExeRestart:   "اتثبّت إصدار %s ✓\nالبرنامج هيعيد تشغيل نفسه دلوقتي، والنسخة القديمة محفوظة جنبه .bak.",
	UpdateFailed:       "التحديث فشل واترجع كل حاجة زي ما كانت: %s",
	AboutTitle:         "حول Ym_Bridge",
	AboutVersion:       "الإصدار",
	AboutDesc:          "تبادل نصوص وملفات (أي حجم، اتجاهين وقابل للاستئناف) بين الموبايل واللاب على نفس الهوت سبوت أو الواي فاي، من غير نت فعلي — كل التواصل محلي بين الجهازين.",
	AboutDeveloper:     "المطوّر",
	AboutLicense:       "%s (مفتوح المصدر)",
	AboutLicenseTitle:  "الرخصة",
	AboutRepo:          "المشروع على GitHub",
	OpenRepo:           "فتح رابط المشروع",
	SettingsSaved:      "اتحفظ ✓",
	TransferActiveWarn: "\n\n⚠️ فيه نقل شغال دلوقتي — التحديث هيعيد تشغيل البرنامج والنقل هيقف ويكمل بعدين بالاستئناف.",
	WelcomeTitle:       "أهلاً بيك في Ym_Bridge 👋",
	WelcomeIntro:       "اربط موبايلك باللاب في 3 خطوات، وبعدها ابعت نصوص وملفات بأي حجم من غير نت.",
	WelcomeStep1:       "1️⃣ خلي الموبايل واللاب على نفس الهوت سبوت أو الواي فاي، وسيب البرنامج مفتوح هنا على اللاب.",
	WelcomeStep2:       "2️⃣ افتح Ym_Bridge على الموبايل ودوس «مسح QR» وامسح الكود اللي هيظهر في الصفحة الرئيسية.",
	WelcomeStep3:       "3️⃣ ابعت نص أو ملف من أي جهاز، أو شارك أي حاجة من برنامج تاني على Ym_Bridge في الموبايل.",
	WelcomeStart:       "ابدأ الربط 🚀",
	WelcomeAgain:       "شرح الربط من الأول",
}

var stringsEN = uiStrings{
	Title:           "Ym_Bridge — Text & file bridge",
	Waiting:         "Waiting for the phone…",
	Connected:       "Phone connected ✓",
	ScanQR:          "Scan the code with the phone to pair",
	PairCode:        "Pairing code: ",
	MostLikely:      " (most likely)",
	HotspotHint:     "Turn on the phone hotspot and connect the laptop to it,\nor put both on the same Wi-Fi.",
	History:         "History (texts & files)",
	Preview:         "Selected item preview",
	PreviewEmpty:    "Pick an item from the history to see it in full here.",
	Copy:            "Copy",
	Pin:             "Pin / unpin",
	OpenFile:        "Open file",
	OpenFolder:      "Open its folder",
	Delete:          "Delete",
	ClearAll:        "Delete all",
	InputTip:        "Type text here and press “Send text”",
	SendText:        "Send text to phone",
	AttachFiles:     "Attach files…",
	AttachFolder:    "Send zipped folder…",
	DragHint:        "or drag files or a folder onto the window",
	NoTransfer:      "No transfer running right now",
	SaveDirPrefix:   "Received files folder: ",
	OpenSaveDir:     "Open save folder",
	PickFilesTitle:  "Pick files to send to the phone",
	PickFolderTitle: "Pick a folder — it will be zipped and sent to the phone",
	AllFilesFilter:  "All files (*.*)|*.*",
	AttachFailed:    "Ym_Bridge — some files were not attached",
	ClearConfirm:    "Delete the whole history from laptop and phone?\n(Files saved on the laptop stay where they are)",
	FileMissing:     "This file is not registered on the laptop (it may have been deleted from history).",
	FromPhone:       "phone",
	FromLaptop:      "laptop",
	FileTag:         "[file]",
	DirUp:           "phone to laptop",
	DirDown:         "laptop to phone",
	Transferring:    "Transferring %s (%s): %d%% — %s of %s",
	TransferDone:    "Finished %s (%s) — %s",
	TransferErr:     "Transfer %s (%s): %s — reached %s of %s",
	Zipping:         "Zipping folder %s: %d%% — %s of %s",
	ZipPreparing:    "Preparing to zip folder %s…",
	ZipDone:         "Zipped %s (%s) and attached it for the phone",
	ZipFailed:       "Ym_Bridge — zipping the folder failed",
	ZipSkipped:      "Ym_Bridge — items skipped while zipping",
	PreviewFile:     "📎 %s\nSize: %s • from %s • %s\nLocation on laptop: %s",
	PreviewText:     "From %s • %s\n\n%s",
	TrayShow:        "Open Ym_Bridge",
	TrayExit:        "Exit",
	TrayRunning:     "Ym_Bridge is running — transfers continue in the background",
	TrayHint:        "Ym_Bridge is still running in the system tray and transfers continue. Click the icon to open it, or right-click and choose Exit to quit fully.",

	OpenSettings:       "Settings",
	OpenAbout:          "About",
	Back:               "← Back",
	ToggleOn:           "On",
	ToggleOff:          "Off",
	SettingsTitle:      "Settings",
	SecLanguage:        "Language",
	RowLanguage:        "App language",
	LangArabic:         "العربية",
	LangEnglish:        "English",
	SecAppearance:      "Appearance",
	RowTheme:           "Theme mode",
	ThemeLight:         "Light",
	ThemeDark:          "Dark",
	SecSaveDir:         "Save folder",
	RowSaveDir:         "Received files folder",
	ChangeSaveDir:      "Change folder…",
	ResetSaveDir:       "Back to default",
	PickSaveDirTitle:   "Pick the folder for received files",
	SecBackground:      "Background / system tray",
	CloseToTray:        "Hide in system tray on close",
	CloseToTrayDesc:    "Transfers continue in the background. When off, closing quits the whole program.",
	MinimizeToTray:     "Hide in system tray on minimise",
	MinimizeToTrayDesc: "Instead of staying on the taskbar.",
	SecUpdates:         "Updates",
	AutoUpdateCheck:    "Automatic check",
	AutoUpdateDesc:     "When the app opens.",
	RowCheckUpdate:     "Manual check",
	CheckUpdates:       "Check for updates now",
	UpdateIdle:         "Current version: %s",
	UpdateChecking:     "Checking for updates…",
	UpdateUpToDate:     "You are on the latest version (%s) ✓",
	UpdateCheckFailed:  "Update check failed: %s",
	UpdateAvailable:    "A newer version is available: %s (current %s).\nDownload size: %s — only changed files download.\n\n%s\n\nDownload and install it now?",
	UpdateApplying:     "Downloading the update and verifying it…",
	UpdateApplied:      "Update %s installed ✓ (old files kept as .bak)",
	UpdateExeRestart:   "Version %s installed ✓\nYm_Bridge will restart itself now; the old version is kept beside it as .bak.",
	UpdateFailed:       "Update failed and everything was rolled back: %s",
	AboutTitle:         "About Ym_Bridge",
	AboutVersion:       "Version",
	AboutDesc:          "Exchange texts and files (any size, both ways, resumable) between phone and laptop on the same hotspot or Wi-Fi, with no real internet — all traffic stays local between the two devices.",
	AboutDeveloper:     "Developer",
	AboutLicense:       "%s (open source)",
	AboutLicenseTitle:  "License",
	AboutRepo:          "Project on GitHub",
	OpenRepo:           "Open project page",
	SettingsSaved:      "Saved ✓",
	TransferActiveWarn: "\n\n⚠️ A transfer is running — updating restarts the app; the transfer will stop and can resume afterwards.",
	WelcomeTitle:       "Welcome to Ym_Bridge 👋",
	WelcomeIntro:       "Pair your phone with this laptop in 3 steps, then send texts and files of any size with no internet.",
	WelcomeStep1:       "1️⃣ Put the phone and laptop on the same hotspot or Wi-Fi, and keep Ym_Bridge open here on the laptop.",
	WelcomeStep2:       "2️⃣ Open Ym_Bridge on the phone, tap “Scan QR”, and scan the code on the home page.",
	WelcomeStep3:       "3️⃣ Send a text or file from either device, or share anything from another app to Ym_Bridge on the phone.",
	WelcomeStart:       "Start pairing 🚀",
	WelcomeAgain:       "How pairing works",
}

// stringsFor returns the string table for a settings language value.
func stringsFor(lang string) uiStrings {
	if lang == "en" {
		return stringsEN
	}
	return stringsAR
}
