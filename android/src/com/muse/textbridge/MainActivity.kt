package com.muse.textbridge

import android.Manifest
import android.app.Activity
import android.app.AlertDialog
import android.app.PendingIntent
import android.content.ClipData
import android.content.ClipboardManager
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.content.pm.PackageManager
import android.content.res.ColorStateList
import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Color
import android.graphics.Outline
import android.graphics.Typeface
import android.graphics.drawable.ClipDrawable
import android.graphics.drawable.GradientDrawable
import android.graphics.drawable.LayerDrawable
import android.media.MediaScannerConnection
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.Environment
import android.provider.DocumentsContract
import android.provider.MediaStore
import android.provider.Settings
import android.provider.OpenableColumns
import android.text.Editable
import android.text.TextUtils
import android.text.TextWatcher
import android.view.Gravity
import android.view.View
import android.view.ViewOutlineProvider
import android.view.ViewGroup
import android.webkit.MimeTypeMap
import android.widget.*
import org.json.JSONArray
import org.json.JSONObject
import java.io.BufferedOutputStream
import java.io.File
import java.io.FileInputStream
import java.io.FileOutputStream
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.text.SimpleDateFormat
import java.util.*
import java.util.concurrent.Executors
import java.util.zip.ZipEntry
import java.util.zip.ZipOutputStream
import kotlin.concurrent.thread

/**
 * Ym_Bridge phone side: texts + files (any size, streamed, resumable)
 * with the laptop. Files go over HTTP on the same host:8765 with the
 * pairing code header (see FileTransfer); texts/history over WebSocket.
 * Uploads queue while disconnected and survive process death (stable id
 * + persisted read permission); a whole folder is zipped (streamed) into
 * the app cache first, then queued like any file. Downloads resume from
 * a .part file and land in Downloads/Ym_Bridge via MediaStore.
 * Language (ar/en, RTL/LTR) and theme (dark/light/system) live in prefs
 * and are applied by recreating the activity from the full-screen
 * settings page (a layer over the home page in this same activity, so
 * pairing/transfers keep running; system Back returns home).
 */
class MainActivity : Activity() {

    // ---- transfer state -------------------------------------------------
    private enum class UpState { ZIPPING, WAITING, RUNNING, PAUSED, FAILED }
    private class UploadItem(val id: String, val uri: String, val name: String,
                             var size: Long, val mime: String) {
        var state = UpState.WAITING
        var sent = 0L; var speed = 0.0; var error = ""
        var enqueued = false
        var token: FileTransfer.CancelToken? = null
        /** Zipped-folder file in the app cache; "" for a normal picked file. */
        var localFile = ""
        var isFolderZip = false
        var zipDone = 0L; var zipTotal = 0L; var zipFiles = 0
    }
    private enum class DlState { NONE, RUNNING, PAUSED, FAILED, DONE }
    private class DownloadItem(val transferId: String, val name: String,
                               val size: Long, val mime: String) {
        var state = DlState.NONE
        var received = 0L; var speed = 0.0; var error = ""
        var savedUri = ""; var savedPath = ""
        var enqueued = false
        var token: FileTransfer.CancelToken? = null
    }

    // ---- UI refs ---------------------------------------------------------
    private lateinit var statusDot: TextView
    private lateinit var statusText: TextView
    private lateinit var listBox: LinearLayout
    private lateinit var transfersBox: LinearLayout
    private lateinit var transfersHeader: TextView
    private lateinit var input: EditText
    private lateinit var hostInput: EditText
    private lateinit var codeInput: EditText
    private lateinit var manualBox: LinearLayout
    private val upViews = mutableMapOf<String, Pair<ProgressBar, TextView>>()
    private val dlViews = mutableMapOf<String, Pair<ProgressBar, TextView>>()
    private val thumbViews = mutableMapOf<String, ImageView>()
    private val thumbCache = mutableMapOf<String, Bitmap>()

    // ---- app state -------------------------------------------------------
    private var notes: List<Note> = emptyList()
    private var ws: WsClient? = null
    @Volatile private var connected = false
    @Volatile private var currentHost: String? = null
    @Volatile private var currentCode: String = ""
    private var authFailed = false
    private val uploads = mutableListOf<UploadItem>()
    private val downloads = mutableMapOf<String, DownloadItem>()
    private var pendingDownloadNote: Note? = null
    private val prefs by lazy { getSharedPreferences("tb", Context.MODE_PRIVATE) }
    private val uploadExec = Executors.newSingleThreadExecutor { r ->
        Thread(r, "tb-upload").apply { isDaemon = true } }
    private val downloadExec = Executors.newSingleThreadExecutor { r ->
        Thread(r, "tb-download").apply { isDaemon = true } }
    private val metaExec = Executors.newSingleThreadExecutor { r ->
        Thread(r, "tb-meta").apply { isDaemon = true } }
    private val zipExec = Executors.newSingleThreadExecutor { r ->
        Thread(r, "tb-zip").apply { isDaemon = true } }
    // Full-screen layers inside this activity: home, settings, about.
    private enum class Page { HOME, SETTINGS, ABOUT, WELCOME }
    private var page = Page.HOME
    private lateinit var homeRoot: View
    private lateinit var settingsRoot: View
    private lateinit var aboutRoot: View
    private lateinit var welcomeRoot: View
    @Volatile private var lastNotifAt = 0L
    @Volatile private var lastNotifKey = ""
    private var notifPermissionAsked = false
    private val instanceId = UUID.randomUUID().toString()
    // Downloaded update waiting for install permission / retry.
    private var pendingUpdateFile: File? = null
    private var pendingUpdateVersion = ""
    private var installInFlight = false

    /**
     * Keeps the foreground-service notification in sync with whatever
     * transfer is running (upload, download or folder zipping), so a
     * big file keeps moving when the user leaves the app. Hides the
     * service when nothing is active. Progress updates are throttled.
     */
    private fun updateTransferNotification(force: Boolean = false) {
        // Settings toggle: no persistent notification (and no foreground
        // service keeping the process alive) when the user turned it off.
        if (!prefs.getBoolean("transfer_notif", true)) {
            lastNotifKey = ""
            TransferService.hide(this, instanceId)
            return
        }
        val up = synchronized(uploads) {
            uploads.firstOrNull { it.state == UpState.ZIPPING || it.state == UpState.RUNNING }
        }
        val dl = downloads.values.firstOrNull { it.state == DlState.RUNNING }
        if (up == null && dl == null) {
            lastNotifKey = ""
            TransferService.hide(this, instanceId)
            return
        }
        if (Build.VERSION.SDK_INT >= 33 && !notifPermissionAsked &&
            checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) !=
                PackageManager.PERMISSION_GRANTED) {
            notifPermissionAsked = true
            runOnUiThread {
                try {
                    requestPermissions(
                        arrayOf(Manifest.permission.POST_NOTIFICATIONS), REQ_NOTIF)
                } catch (_: Exception) {}
            }
        }
        val (key, text, pct) = when {
            up != null && up.state == UpState.ZIPPING -> Triple(
                "zip:" + up.id, s.zippingNotif(up.name),
                if (up.zipTotal > 0) (up.zipDone * 100 / up.zipTotal).toInt() else -1)
            up != null -> Triple(
                "up:" + up.id, s.uploadingNotif(up.name),
                if (up.size > 0) (up.sent * 100 / up.size).toInt() else -1)
            else -> Triple(
                "dl:" + dl!!.transferId, s.downloadingNotif(dl.name),
                if (dl.size > 0) (dl.received * 100 / dl.size).toInt() else -1)
        }
        val now = System.currentTimeMillis()
        if (!force && key == lastNotifKey && now - lastNotifAt < 700) return
        lastNotifKey = key; lastNotifAt = now
        TransferService.show(this, instanceId, s.transferNotifTitle, text, pct)
    }

    // ---- language / theme / palette --------------------------------------
    private var lang = "ar"
    private var themePref = "dark" // "dark" | "light" | "system"
    private var dark = true // resolved from themePref (+ system uiMode)
    private lateinit var s: Strings

    private fun dp(v: Int) = (v * resources.displayMetrics.density).toInt()
    private fun col(darkHex: String, lightHex: String) =
        Color.parseColor(if (dark) darkHex else lightHex)
    private val cBg get() = col("#0E1119", "#F4F6FB")
    private val cCard get() = col("#1A2033", "#FFFFFF")
    private val cCardAlt get() = col("#232B42", "#E8ECF5")
    private val cStroke get() = col("#2C3552", "#D5DBEA")
    private val cAccent get() = col("#5B8CFF", "#3B6FE0")
    private val cGreen get() = col("#34D399", "#0E9F6E")
    private val cAmber get() = col("#FBBF24", "#B7791F")
    private val cRed get() = col("#F87171", "#D64545")
    private val cDanger get() = col("#5B2A35", "#C0392B")
    private val cText get() = col("#F2F4FF", "#16203A")
    private val cMuted get() = col("#9AA3B8", "#5B657A")

    private fun rounded(bg: Int, radius: Int = 18, stroke: Int? = null) =
        GradientDrawable().apply {
            shape = GradientDrawable.RECTANGLE
            cornerRadius = dp(radius).toFloat()
            setColor(bg)
            if (stroke != null) setStroke(dp(1), stroke)
        }

    private fun label(t: String, size: Float = 15f, color: Int = cText, bold: Boolean = false) =
        TextView(this).apply {
            text = t; textSize = size; setTextColor(color)
            if (bold) setTypeface(typeface, Typeface.BOLD)
        }

    private fun btn(t: String, bg: Int = cAccent, size: Float = 15f) = Button(this).apply {
        text = t; textSize = size
        setTextColor(if (bg == cAccent || bg == cDanger) Color.WHITE else cText)
        setTypeface(typeface, Typeface.BOLD)
        background = rounded(bg, 14)
        setPadding(dp(14), dp(10), dp(14), dp(10))
        isAllCaps = false
    }

    private fun smallBtn(t: String, bg: Int = cCardAlt) = btn(t, bg, 13f).apply {
        setPadding(dp(10), dp(6), dp(10), dp(6))
    }

    private fun field(hint: String) = EditText(this).apply {
        this.hint = hint; setTextColor(cText); setHintTextColor(cMuted); textSize = 15f
        gravity = Gravity.START or Gravity.CENTER_VERTICAL
        background = rounded(cCardAlt, 14, cStroke)
        setPadding(dp(14), dp(12), dp(14), dp(12))
    }

    private fun card(): LinearLayout = LinearLayout(this).apply {
        orientation = LinearLayout.VERTICAL
        background = rounded(cCard, 18, cStroke)
        setPadding(dp(16), dp(14), dp(16), dp(14))
        layoutParams = LinearLayout.LayoutParams(
            ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT
        ).apply { topMargin = dp(10) }
    }

    private fun rowOf(vararg views: View, weights: FloatArray? = null): LinearLayout =
        LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            views.forEachIndexed { i, v ->
                val w = weights?.getOrNull(i) ?: 0f
                v.layoutParams = LinearLayout.LayoutParams(
                    if (w > 0) 0 else ViewGroup.LayoutParams.WRAP_CONTENT,
                    ViewGroup.LayoutParams.WRAP_CONTENT, w
                ).apply { if (i > 0) marginStart = dp(8) }
                addView(v)
            }
        }

    /** Clips a view (image/thumbnail) to soft rounded corners. */
    private fun roundClip(v: View, radiusDp: Int) {
        v.outlineProvider = object : ViewOutlineProvider() {
            override fun getOutline(view: View, outline: Outline) {
                outline.setRoundRect(0, 0, view.width, view.height,
                    dp(radiusDp).toFloat())
            }
        }
        v.clipToOutline = true
    }

    private fun progressBar() = ProgressBar(this, null,
        android.R.attr.progressBarStyleHorizontal).apply {
        max = 1000; isIndeterminate = false
        // Fully rounded track + fill instead of square bars.
        val track = rounded(cCardAlt, 999)
        val fill = ClipDrawable(rounded(cAccent, 999),
            Gravity.START, ClipDrawable.HORIZONTAL)
        val secondary = ClipDrawable(rounded(cMuted, 999),
            Gravity.START, ClipDrawable.HORIZONTAL)
        progressDrawable = LayerDrawable(arrayOf(track, secondary, fill)).apply {
            setId(0, android.R.id.background)
            setId(1, android.R.id.secondaryProgress)
            setId(2, android.R.id.progress)
        }
        layoutParams = LinearLayout.LayoutParams(
            ViewGroup.LayoutParams.MATCH_PARENT, dp(10)).apply { topMargin = dp(10) }
    }

    // ---- lifecycle -------------------------------------------------------
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        lang = if ((prefs.getString("lang", "ar") ?: "ar") == "en") "en" else "ar"
        themePref = when (prefs.getString("theme", "dark")) {
            "light" -> "light"; "system" -> "system"; else -> "dark"
        }
        // "system" follows the phone's night mode. uiMode is not in the
        // manifest configChanges, so flipping the system theme recreates
        // the activity and this resolves again.
        dark = when (themePref) {
            "light" -> false
            "system" -> (resources.configuration.uiMode and
                Configuration.UI_MODE_NIGHT_MASK) == Configuration.UI_MODE_NIGHT_YES
            else -> true
        }
        s = stringsFor(lang)
        setTheme(if (dark) R.style.Theme_YmBridge else R.style.Theme_YmBridge_Light)
        window.statusBarColor = cBg
        window.navigationBarColor = cBg
        if (!dark) @Suppress("DEPRECATION") {
            window.decorView.systemUiVisibility =
                View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR or
                    View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR
        }
        window.decorView.layoutDirection =
            if (lang == "en") View.LAYOUT_DIRECTION_LTR else View.LAYOUT_DIRECTION_RTL
        buildUi()
        // Language/theme changes recreate the activity; land back on the
        // page the user was on instead of dumping them home.
        showPage(when (savedInstanceState?.getString("page")) {
            "SETTINGS" -> Page.SETTINGS
            "ABOUT" -> Page.ABOUT
            "WELCOME" -> Page.WELCOME
            else -> if (prefs.getBoolean("welcome_seen", false)) Page.HOME else Page.WELCOME
        })
        loadCache(); loadTransfers()
        renderTransfers(); renderNotes()
        handleIntent(intent)
        discover()
        val h = prefs.getString("host", "") ?: ""
        val c = prefs.getString("code", "") ?: ""
        if (h.isNotEmpty() && c.isNotEmpty()) connect(h.split(","), c)
        if (prefs.getBoolean("auto_update", true)) checkUpdates(manual = false)
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        handleIntent(intent)
    }

    override fun onResume() {
        super.onResume()
        UpdateInstallReceiver.listener = { status, message, intent ->
            runOnUiThread { onInstallResult(status, message, intent) }
        }
        // A result may have landed while this activity was recreated
        // (system install screen, theme flip): surface it once.
        val at = prefs.getLong("update_install_at", 0L)
        if (at > 0 && at != prefs.getLong("update_install_seen", 0L)) {
            prefs.edit().putLong("update_install_seen", at).apply()
            val status = prefs.getInt("update_install_status", -999)
            if (status != PackageInstaller.STATUS_PENDING_USER_ACTION)
                onInstallResult(status,
                    prefs.getString("update_install_message", "") ?: "", null)
        }
    }

    override fun onDestroy() {
        UpdateInstallReceiver.listener = null
        super.onDestroy()
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        outState.putString("page", page.name)
    }

    /** System Back walks the layers (About -> Settings -> Home) and only
     *  leaves the app from Home. */
    @Deprecated("classic back handling, no AndroidX on purpose")
    override fun onBackPressed() {
        when (page) {
            Page.ABOUT -> showPage(Page.SETTINGS)
            Page.WELCOME -> dismissWelcome()
            Page.SETTINGS -> showPage(Page.HOME)
            Page.HOME -> super.onBackPressed()
        }
    }

    private fun showPage(p: Page) {
        page = p
        homeRoot.visibility = if (p == Page.HOME) View.VISIBLE else View.GONE
        settingsRoot.visibility = if (p == Page.SETTINGS) View.VISIBLE else View.GONE
        aboutRoot.visibility = if (p == Page.ABOUT) View.VISIBLE else View.GONE
        welcomeRoot.visibility = if (p == Page.WELCOME) View.VISIBLE else View.GONE
    }

    private fun buildUi() {
        val home = ScrollView(this).apply { setBackgroundColor(cBg) }
        val col = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(dp(16), dp(18), dp(16), dp(28))
        }
        home.addView(col)

        val headerIcon = ImageView(this).apply {
            setImageResource(R.drawable.ic_launcher)
            scaleType = ImageView.ScaleType.CENTER_CROP
            background = rounded(cCardAlt, 14, cStroke)
            contentDescription = "Ym_Bridge"
            layoutParams = LinearLayout.LayoutParams(dp(46), dp(46))
        }.also { roundClip(it, 14) }
        val tagline = label(s.tagline, 14f, cMuted).apply { setLineSpacing(0f, 1.15f) }
        val settingsBtn = btn("⚙️", cCardAlt, 18f).apply {
            contentDescription = s.settings
            setPadding(dp(13), dp(8), dp(13), dp(8))
            setOnClickListener { showPage(Page.SETTINGS) }
        }
        col.addView(rowOf(headerIcon, tagline, settingsBtn,
            weights = floatArrayOf(0f, 1f, 0f)))
        col.addView(View(this).apply {
            layoutParams = LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, dp(14))
        })

        // status pill
        statusDot = label("●", 16f, cMuted)
        statusText = label(s.statusDisconnected, 14f)
        val pill = rowOf(statusDot, statusText, weights = floatArrayOf(0f, 1f)).apply {
            background = rounded(cCard, 999, cStroke)
            setPadding(dp(14), dp(9), dp(14), dp(9))
            layoutParams = LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
        }
        col.addView(pill)

        val scanBtn = btn(s.scanQr, cAccent, 17f).apply {
            setPadding(dp(14), dp(14), dp(14), dp(14))
            layoutParams = LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT
            ).apply { topMargin = dp(12) }
            setOnClickListener { startScan() }
        }
        col.addView(scanBtn)

        // manual connect (collapsible)
        val manualToggle = label(s.manualConnect, 13f, cMuted).apply {
            setPadding(0, dp(12), 0, dp(4))
            setOnClickListener {
                manualBox.visibility =
                    if (manualBox.visibility == View.VISIBLE) View.GONE else View.VISIBLE
            }
        }
        col.addView(manualToggle)
        manualBox = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        hostInput = field(s.hostHint).apply {
            textDirection = View.TEXT_DIRECTION_LTR
        }
        hostInput.setText(prefs.getString("host", ""))
        codeInput = field(s.codeHint).apply {
            textDirection = View.TEXT_DIRECTION_LTR
            layoutParams = LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT
            ).apply { topMargin = dp(8) }
        }
        codeInput.setText(prefs.getString("code", ""))
        val connectBtn = btn(s.connect).apply {
            layoutParams = LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT
            ).apply { topMargin = dp(8) }
            setOnClickListener {
                connect(listOf(hostInput.text.toString()), codeInput.text.toString().trim())
            }
        }
        manualBox.addView(hostInput); manualBox.addView(codeInput); manualBox.addView(connectBtn)
        manualBox.visibility =
            if ((prefs.getString("host", "") ?: "").isEmpty()) View.VISIBLE else View.GONE
        col.addView(manualBox)

        // composer
        val composer = card()
        input = field(s.inputHint).apply {
            minLines = 2; maxLines = 6; gravity = Gravity.TOP or Gravity.START
            setText(prefs.getString("draft", ""))
            addTextChangedListener(object : TextWatcher {
                override fun afterTextChanged(s: Editable?) {
                    prefs.edit().putString("draft", s?.toString() ?: "").apply()
                }
                override fun beforeTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
                override fun onTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
            })
        }
        composer.addView(input)
        val attachBtn = btn(s.attach, cCardAlt, 15f).apply {
            setOnClickListener { pickFiles() }
        }
        val folderBtn = btn(s.folder, cCardAlt, 15f).apply {
            setOnClickListener { pickFolder() }
        }
        val sendBtn = btn(s.send, cAccent, 16f).apply {
            setOnClickListener { sendText() }
        }
        composer.addView(rowOf(attachBtn, folderBtn, sendBtn,
            weights = floatArrayOf(1f, 1f, 1.3f)).apply {
            layoutParams = LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT
            ).apply { topMargin = dp(10) }
        })
        composer.addView(label(s.composerHint, 12f, cMuted)
            .apply { setPadding(0, dp(8), 0, 0); setLineSpacing(0f, 1.15f) })
        col.addView(composer)

        // active uploads
        transfersHeader = label(s.sendingFiles, 16f, bold = true).apply {
            setPadding(0, dp(18), 0, 0); visibility = View.GONE
        }
        col.addView(transfersHeader)
        transfersBox = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        col.addView(transfersBox)

        // history
        val clearBtn = smallBtn(s.clearHistory).apply {
            setOnClickListener { confirmClear() }
        }
        col.addView(rowOf(label(s.history, 16f, bold = true), View(this), clearBtn,
            weights = floatArrayOf(0f, 1f, 0f)).apply {
            layoutParams = LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT
            ).apply { topMargin = dp(20) }
        })
        listBox = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        col.addView(listBox)

        // Home + full-screen Settings/About layers in one activity: the
        // home page (composer, transfers, pairing) stays alive under
        // them, and Back walks back instead of leaving the app.
        homeRoot = home
        settingsRoot = buildSettingsPage()
        aboutRoot = buildAboutPage()
        welcomeRoot = buildWelcomePage()
        val frame = FrameLayout(this).apply { setBackgroundColor(cBg) }
        val full = FrameLayout.LayoutParams(
            ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT)
        frame.addView(homeRoot, full)
        frame.addView(settingsRoot, full)
        frame.addView(aboutRoot, full)
        frame.addView(welcomeRoot, full)
        setContentView(frame)
    }

    // ---- Settings / About full pages (Sona-style) ------------------------
    // Each is a full-screen layer over Home in this same activity:
    // back-arrow header, organised sections, and every row is
    // icon + title + current value (tap to pick) or a Switch.
    // Changes save to prefs immediately; language/theme recreate the
    // activity and land back on the same page (see onSaveInstanceState).

    /** Scroll page with a back-arrow + big title header. Starts hidden;
     *  [showPage] reveals the active layer. */
    private fun pageScaffold(title: String, onBack: () -> Unit):
            Pair<ScrollView, LinearLayout> {
        val scroll = ScrollView(this).apply {
            setBackgroundColor(cBg); visibility = View.GONE
        }
        val col = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(dp(16), dp(18), dp(16), dp(28))
        }
        scroll.addView(col)
        val backBtn = btn(if (lang == "en") "←" else "→", cCardAlt, 20f).apply {
            contentDescription = s.back
            setPadding(dp(15), dp(5), dp(15), dp(5))
            setOnClickListener { onBack() }
        }
        col.addView(rowOf(backBtn, label(title, 22f, bold = true),
            weights = floatArrayOf(0f, 1f)))
        return scroll to col
    }

    /** Section label + rounded card that rows go into. */
    private fun sectionCard(col: LinearLayout, title: String?): LinearLayout {
        if (title != null) {
            col.addView(label(title, 14f, cAccent, bold = true).apply {
                setPadding(dp(4), dp(20), dp(4), dp(2))
            })
        }
        val card = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            background = rounded(cCard, 18, cStroke)
            outlineProvider = ViewOutlineProvider.BACKGROUND
            clipToOutline = true
            layoutParams = LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT,
                ViewGroup.LayoutParams.WRAP_CONTENT
            ).apply { topMargin = dp(8) }
        }
        col.addView(card)
        return card
    }

    /** Adds a row to a section card, with a hairline divider between rows. */
    private fun addRow(card: LinearLayout, row: View) {
        if (card.childCount > 0) {
            card.addView(View(this).apply {
                setBackgroundColor(cStroke)
                layoutParams = LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT, dp(1)
                ).apply { marginStart = dp(66); marginEnd = dp(14) }
            })
        }
        card.addView(row)
    }

    /** One settings row: icon chip + title + value/subtitle + trailing. */
    private fun settingRow(icon: String, title: String, subtitle: String,
                           trailing: View?, onClick: (() -> Unit)?): LinearLayout {
        val chip = label(icon, 19f).apply {
            gravity = Gravity.CENTER
            background = rounded(cCardAlt, 14)
            // rowOf overwrites layoutParams, so size via minimums.
            minWidth = dp(42); minHeight = dp(42)
        }
        val texts = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            addView(label(title, 16f))
            if (subtitle.isNotEmpty()) {
                addView(label(subtitle, 13f, cMuted).apply {
                    setPadding(0, dp(2), 0, 0); setLineSpacing(0f, 1.15f)
                })
            }
        }
        val views = mutableListOf<View>(chip, texts)
        val weights = mutableListOf(0f, 1f)
        if (trailing != null) { views.add(trailing); weights.add(0f) }
        return rowOf(*views.toTypedArray(),
            weights = weights.toFloatArray()).apply {
            setPadding(dp(14), dp(12), dp(14), dp(12))
            layoutParams = LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT,
                ViewGroup.LayoutParams.WRAP_CONTENT)
            if (onClick != null) {
                isClickable = true
                val ta = obtainStyledAttributes(
                    intArrayOf(android.R.attr.selectableItemBackground))
                foreground = ta.getDrawable(0); ta.recycle()
                setOnClickListener { onClick() }
            }
        }
    }

    /** Row showing the current value; tapping it acts (picker / open). */
    private fun valueRow(icon: String, title: String, value: String,
                         onClick: () -> Unit): LinearLayout =
        settingRow(icon, title, value,
            label(if (lang == "en") "›" else "‹", 22f, cMuted), onClick)

    /** Row with a Switch; tapping anywhere on the row flips it too. */
    private fun switchRow(icon: String, title: String, subtitle: String,
                          checked: Boolean,
                          onChange: (Boolean) -> Unit): LinearLayout {
        val sw = Switch(this).apply {
            isChecked = checked
            showText = false
            thumbTintList = ColorStateList(
                arrayOf(intArrayOf(android.R.attr.state_checked), intArrayOf()),
                intArrayOf(Color.WHITE, cMuted))
            trackTintList = ColorStateList(
                arrayOf(intArrayOf(android.R.attr.state_checked), intArrayOf()),
                intArrayOf(cAccent, cStroke))
            setOnCheckedChangeListener { _, on -> onChange(on) }
        }
        return settingRow(icon, title, subtitle, sw) { sw.isChecked = !sw.isChecked }
    }

    /** Single-choice picker for a value row (language / theme). */
    private fun picker(title: String, options: List<String>, selected: Int,
                       onPick: (Int) -> Unit) {
        AlertDialog.Builder(this)
            .setTitle(title)
            .setSingleChoiceItems(options.toTypedArray(), selected) { dialog, which ->
                dialog.dismiss()
                onPick(which)
            }
            .setNegativeButton(s.cancel, null)
            .show()
    }

    private fun buildSettingsPage(): View {
        val (scroll, col) = pageScaffold(s.settingsTitle) { showPage(Page.HOME) }

        var card = sectionCard(col, s.language)
        addRow(card, valueRow("🌐", s.appLanguage,
            if (lang == "ar") "العربية" else "English") {
            picker(s.language, listOf("العربية", "English"),
                if (lang == "ar") 0 else 1) { i ->
                applySetting("lang", if (i == 0) "ar" else "en", lang)
            }
        })

        card = sectionCard(col, s.theme)
        val themeValue = when (themePref) {
            "light" -> s.themeLightName
            "system" -> s.themeSystem
            else -> s.themeDarkName
        }
        addRow(card, valueRow("🌙", s.theme, themeValue) {
            picker(s.theme,
                listOf(s.themeDarkName, s.themeLightName, s.themeSystem),
                when (themePref) { "light" -> 1; "system" -> 2; else -> 0 }) { i ->
                applySetting("theme", listOf("dark", "light", "system")[i], themePref)
            }
        })

        card = sectionCard(col, s.updates)
        addRow(card, switchRow("🔄", s.autoUpdateCheck, s.autoUpdateDesc,
            prefs.getBoolean("auto_update", true)) { on ->
            prefs.edit().putBoolean("auto_update", on).apply()
        })
        addRow(card, valueRow("⬇️", s.checkUpdatesTitle,
            s.currentVersion(UpdateCheck.VERSION)) {
            checkUpdates(manual = true)
        })

        card = sectionCard(col, s.backgroundSection)
        addRow(card, switchRow("🔔", s.transferNotif, s.transferNotifDesc,
            prefs.getBoolean("transfer_notif", true)) { on ->
            prefs.edit().putBoolean("transfer_notif", on).apply()
            // Apply right away: hide a running transfer's notification,
            // or bring it back if one is running.
            updateTransferNotification(force = true)
        })

        card = sectionCard(col, s.about)
        addRow(card, valueRow("ℹ️", s.aboutApp(UpdateCheck.VERSION), s.developer) {
            showPage(Page.ABOUT)
        })
        return scroll
    }

    private fun buildAboutPage(): View {
        val (scroll, col) = pageScaffold(s.about) { showPage(Page.SETTINGS) }

        val hero = card().apply {
            gravity = Gravity.CENTER_HORIZONTAL
            setPadding(dp(20), dp(24), dp(20), dp(20))
        }
        hero.addView(ImageView(this).apply {
            setImageResource(R.drawable.ic_launcher)
            scaleType = ImageView.ScaleType.CENTER_CROP
            background = rounded(cCardAlt, 18, cStroke)
            contentDescription = "Ym_Bridge"
            layoutParams = LinearLayout.LayoutParams(dp(76), dp(76))
        }.also { roundClip(it, 18) })
        hero.addView(label("Ym_Bridge", 23f, bold = true)
            .apply { setPadding(0, dp(14), 0, 0) })
        hero.addView(label(s.currentVersion(UpdateCheck.VERSION), 14f, cMuted)
            .apply { setPadding(0, dp(4), 0, 0) })
        hero.addView(label(s.aboutDesc, 14f, cMuted).apply {
            gravity = Gravity.CENTER
            setPadding(0, dp(12), 0, 0); setLineSpacing(0f, 1.25f)
        })
        col.addView(hero)

        val card = sectionCard(col, null)
        addRow(card, settingRow("👨‍💻", s.developerTitle, "Youssef Malak", null, null))
        addRow(card, settingRow("📄", s.licenseTitle, "MIT", null, null))
        addRow(card, valueRow("🐙", "GitHub",
            UpdateCheck.REPO_URL.removePrefix("https://github.com/")) {
            try {
                startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(UpdateCheck.REPO_URL)))
            } catch (_: Exception) {}
        })
        addRow(card, valueRow("👋", s.welcomeAgain, s.welcomeIntro) {
            showPage(Page.WELCOME)
        })
        addRow(card, valueRow("🔄", s.checkUpdatesTitle,
            s.currentVersion(UpdateCheck.VERSION)) {
            checkUpdates(manual = true)
        })
        return scroll
    }

    private fun dismissWelcome() {
        prefs.edit().putBoolean("welcome_seen", true).apply()
        showPage(Page.HOME)
    }

    /** First-run pairing guide: full-screen layer, shown once, and
     *  reopenable from About. Three steps, then straight to pairing. */
    private fun buildWelcomePage(): View {
        val (scroll, col) = pageScaffold(s.welcomeTitle) { dismissWelcome() }
        val hero = card().apply {
            gravity = Gravity.CENTER_HORIZONTAL
            setPadding(dp(20), dp(24), dp(20), dp(20))
        }
        hero.addView(ImageView(this).apply {
            setImageResource(R.drawable.ic_launcher)
            scaleType = ImageView.ScaleType.CENTER_CROP
            background = rounded(cCardAlt, 18, cStroke)
            contentDescription = "Ym_Bridge"
            layoutParams = LinearLayout.LayoutParams(dp(76), dp(76))
        }.also { roundClip(it, 18) })
        hero.addView(label(s.welcomeIntro, 15f, cMuted).apply {
            gravity = Gravity.CENTER
            setPadding(0, dp(14), 0, 0); setLineSpacing(0f, 1.3f)
        })
        col.addView(hero)
        val steps = sectionCard(col, null)
        for (step in listOf(s.welcomeStep1, s.welcomeStep2, s.welcomeStep3)) {
            addRow(steps, label(step, 16f).apply {
                setPadding(dp(16), dp(16), dp(16), dp(16))
                setLineSpacing(0f, 1.3f)
            })
        }
        col.addView(btn(s.welcomeStart, cAccent, 17f).apply {
            layoutParams = LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT
            ).apply { topMargin = dp(22) }
            setOnClickListener { dismissWelcome() }
        })
        return scroll
    }

    /**
     * Lightweight update check (see UpdateCheck). Automatic checks are
     * silent offline and only speak up when a newer version exists;
     * manual checks always report. Downloading verifies the SHA-256
     * from the manifest before the installer opens. Android cannot do
     * partial in-APK updates, so this installs a fresh ~1 MB APK over
     * the old one, keeping data and pairing.
     */
    private fun checkUpdates(manual: Boolean) {
        if (manual) toast(s.checkingUpdates)
        thread(name = "tb-update") {
            val info = try { UpdateCheck.fetch() } catch (e: Exception) {
                logUpdate("check", e)
                if (manual) runOnUiThread { showUpdateError(updateErrorText(e), retryInstall = false) }
                return@thread
            }
            if (info == null) {
                if (manual) runOnUiThread { toast(s.upToDate) }
                return@thread
            }
            runOnUiThread {
                if (isFinishing || isDestroyed) return@runOnUiThread
                val msg = s.updateAvailable(info.version) +
                    if (info.notes.isNotEmpty()) "\n\n" + info.notes else ""
                AlertDialog.Builder(this)
                    .setTitle(s.updates)
                    .setMessage(msg)
                    .setPositiveButton(s.downloadUpdate) { _, _ -> downloadUpdate(info) }
                    .setNegativeButton(s.cancel, null)
                    .show()
            }
        }
    }

    private fun downloadUpdate(info: UpdateCheck.Info) {
        toast(s.updateDownloading(info.version))
        thread(name = "tb-update-dl") {
            try {
                val tmp = File(cacheDir, "Ym_Bridge-${info.version}.apk")
                UpdateCheck.download(info, tmp)
                logUpdate("download-ok", null,
                    "version=${info.version} size=${tmp.length()}")
                runOnUiThread {
                    pendingUpdateFile = tmp
                    pendingUpdateVersion = info.version
                    requestInstall()
                }
            } catch (e: Exception) {
                logUpdate("download", e)
                runOnUiThread { showUpdateError(updateErrorText(e), retryInstall = false) }
            }
        }
    }

    /**
     * Install the downloaded APK, explaining every step. Order:
     * validate the package (ours, newer, same signing key) -> make sure
     * Android allows this app to install (explain + settings page +
     * resume on return) -> PackageInstaller session whose result comes
     * back through UpdateInstallReceiver. No silent failure anywhere.
     */
    private fun requestInstall() {
        val apk = pendingUpdateFile
        if (apk == null || !apk.exists()) {
            showUpdateError(s.updateErrCorrupt, retryInstall = false); return
        }
        validateUpdateApk(apk)?.let { problem ->
            logUpdate("validate", null, problem)
            showUpdateError(problem, retryInstall = false); return
        }
        if (Build.VERSION.SDK_INT >= 26 && !packageManager.canRequestPackageInstalls()) {
            logUpdate("permission", null, "canRequestPackageInstalls=false")
            AlertDialog.Builder(this)
                .setTitle(s.updateInstallPermissionTitle)
                .setMessage(s.updateInstallPermissionBody)
                .setPositiveButton(s.updateOpenSettings) { _, _ ->
                    try {
                        @Suppress("DEPRECATION")
                        startActivityForResult(
                            Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                                Uri.parse("package:$packageName")),
                            REQ_INSTALL_PERMISSION)
                    } catch (e: Exception) {
                        logUpdate("permission-settings", e)
                        showUpdateError(s.updateErrPermission, retryInstall = true)
                    }
                }
                .setNegativeButton(s.cancel, null)
                .show()
            return
        }
        installViaPackageInstaller(apk)
    }

    /** Returns a user-facing problem, or null when the APK is installable. */
    private fun validateUpdateApk(apk: File): String? {
        val flags = if (Build.VERSION.SDK_INT >= 28)
            PackageManager.GET_SIGNING_CERTIFICATES else 0
        @Suppress("DEPRECATION")
        val archive = packageManager.getPackageArchiveInfo(apk.absolutePath, flags)
            ?: return s.updateErrCorrupt
        if (archive.packageName != packageName) return s.updateErrCorrupt
        @Suppress("DEPRECATION")
        val newCode = if (Build.VERSION.SDK_INT >= 28) archive.longVersionCode
            else archive.versionCode.toLong()
        @Suppress("DEPRECATION")
        val curCode = try {
            val cur = packageManager.getPackageInfo(packageName, 0)
            if (Build.VERSION.SDK_INT >= 28) cur.longVersionCode
            else cur.versionCode.toLong()
        } catch (_: Exception) { 0L }
        if (newCode <= curCode) return s.updateErrCorrupt
        if (Build.VERSION.SDK_INT >= 28) {
            try {
                val cur = packageManager.getPackageInfo(packageName, flags)
                fun digests(info: android.content.pm.PackageInfo): Set<String> =
                    (info.signingInfo?.apkContentsSigners ?: emptyArray())
                        .map { java.security.MessageDigest.getInstance("SHA-256")
                            .digest(it.toByteArray())
                            .joinToString("") { b -> "%02x".format(b) } }
                        .toSet()
                val a = digests(archive); val b = digests(cur)
                if (a.isNotEmpty() && b.isNotEmpty() && a.intersect(b).isEmpty())
                    return s.updateErrSignature
            } catch (e: Exception) { logUpdate("signature-check", e) }
        }
        return null
    }

    private fun installViaPackageInstaller(apk: File) {
        if (installInFlight) return
        installInFlight = true
        toast(s.updateInstallReady)
        thread(name = "tb-update-install") {
            try {
                val installer = packageManager.packageInstaller
                val params = PackageInstaller.SessionParams(
                    PackageInstaller.SessionParams.MODE_FULL_INSTALL).apply {
                    setAppPackageName(packageName)
                    setSize(apk.length())
                }
                val sessionId = installer.createSession(params)
                installer.openSession(sessionId).use { session ->
                    apk.inputStream().use { input ->
                        session.openWrite("Ym_Bridge.apk", 0, apk.length()).use { out ->
                            input.copyTo(out); session.fsync(out)
                        }
                    }
                    val intent = Intent(this, UpdateInstallReceiver::class.java)
                        .setAction(UpdateInstallReceiver.ACTION)
                    val pending = PendingIntent.getBroadcast(
                        this, sessionId, intent,
                        PendingIntent.FLAG_UPDATE_CURRENT or
                            if (Build.VERSION.SDK_INT >= 31)
                                PendingIntent.FLAG_MUTABLE else 0)
                    session.commit(pending.intentSender)
                }
                logUpdate("install-committed", null,
                    "version=$pendingUpdateVersion")
            } catch (e: Exception) {
                installInFlight = false
                logUpdate("install", e)
                runOnUiThread {
                    showUpdateError(
                        if (e is java.io.IOException) s.updateErrStorage
                        else s.updateErrGeneric(e.javaClass.simpleName),
                        retryInstall = true)
                }
            }
        }
    }

    /** PackageInstaller result: confirm, success, or an explained failure. */
    private fun onInstallResult(status: Int, message: String, intent: Intent?) {
        logUpdate("install-result", null, "status=$status message=$message")
        when (status) {
            PackageInstaller.STATUS_PENDING_USER_ACTION -> {
                val confirm = intent?.let {
                    @Suppress("DEPRECATION")
                    it.getParcelableExtra<Intent>(Intent.EXTRA_INTENT)
                }
                if (confirm != null) {
                    try { startActivity(confirm) } catch (e: Exception) {
                        installInFlight = false
                        logUpdate("install-confirm", e)
                        showUpdateError(s.updateErrRejected, retryInstall = true)
                    }
                } else {
                    installInFlight = false
                    showUpdateError(s.updateErrRejected, retryInstall = true)
                }
            }
            PackageInstaller.STATUS_SUCCESS -> {
                installInFlight = false
                pendingUpdateFile = null
                toast(s.upToDate)
            }
            else -> {
                installInFlight = false
                val text = when (status) {
                    PackageInstaller.STATUS_FAILURE_ABORTED -> s.updateErrRejected
                    PackageInstaller.STATUS_FAILURE_BLOCKED -> s.updateErrPermission
                    PackageInstaller.STATUS_FAILURE_CONFLICT -> s.updateErrSignature
                    PackageInstaller.STATUS_FAILURE_INCOMPATIBLE -> s.updateErrCorrupt
                    PackageInstaller.STATUS_FAILURE_INVALID -> s.updateErrCorrupt
                    PackageInstaller.STATUS_FAILURE_STORAGE -> s.updateErrStorage
                    else -> s.updateErrGeneric(
                        if (message.isNotEmpty()) message else "status $status")
                }
                showUpdateError(text, retryInstall = true)
            }
        }
    }

    private fun updateErrorText(e: Exception): String = when (e) {
        is UpdateCheck.UpdateException -> when (e.kind) {
            UpdateCheck.Kind.NETWORK, UpdateCheck.Kind.HTTP -> s.updateErrNetwork
            UpdateCheck.Kind.CHECKSUM -> s.updateErrChecksum
            UpdateCheck.Kind.STORAGE -> s.updateErrStorage
            UpdateCheck.Kind.MANIFEST -> s.updateErrGeneric(e.message ?: "manifest")
        }
        else -> s.updateErrGeneric(e.javaClass.simpleName)
    }

    /** Error dialog: cause + next step + shareable diagnostic log. */
    private fun showUpdateError(text: String, retryInstall: Boolean) {
        if (isFinishing || isDestroyed) { toast(text); return }
        val b = AlertDialog.Builder(this)
            .setTitle(s.updateFailedTitle)
            .setMessage(text)
            .setNegativeButton(s.close, null)
            .setNeutralButton(s.updateShareLog) { _, _ -> shareUpdateLog() }
        if (retryInstall && pendingUpdateFile != null)
            b.setPositiveButton(s.updateRetryInstall) { _, _ -> requestInstall() }
        else
            b.setPositiveButton(s.updateOpenDownloadsPage) { _, _ ->
                try {
                    startActivity(Intent(Intent.ACTION_VIEW,
                        Uri.parse(UpdateCheck.REPO_URL + "/releases/latest")))
                } catch (_: Exception) { toast(UpdateCheck.REPO_URL) }
            }
        b.show()
    }

    /** Append-only diagnostic log in app-private storage; shareable. */
    private fun logUpdate(stage: String, e: Throwable?, detail: String = "") {
        try {
            val f = File(filesDir, "update-diagnostics.log")
            if (f.exists() && f.length() > 64 * 1024) f.writeText("")
            val ts = SimpleDateFormat("yyyy-MM-dd HH:mm:ss", Locale.US)
                .format(Date())
            f.appendText("$ts stage=$stage app=${UpdateCheck.VERSION} " +
                "android=${Build.VERSION.SDK_INT} " +
                (if (detail.isNotEmpty()) "$detail " else "") +
                (e?.let { "error=${it.javaClass.name}: ${it.message}" } ?: "") + "\n")
        } catch (_: Exception) {}
    }

    private fun shareUpdateLog() {
        val log = try {
            File(filesDir, "update-diagnostics.log").readText()
        } catch (_: Exception) { "" }
        val body = "Ym_Bridge ${UpdateCheck.VERSION} update diagnostics\n" +
            "Android SDK ${Build.VERSION.SDK_INT}, ${Build.MANUFACTURER} ${Build.MODEL}\n\n" +
            if (log.isNotEmpty()) log else "(empty log)"
        try {
            startActivity(Intent.createChooser(
                Intent(Intent.ACTION_SEND).apply {
                    type = "text/plain"
                    putExtra(Intent.EXTRA_SUBJECT, "Ym_Bridge update diagnostics")
                    putExtra(Intent.EXTRA_TEXT, body)
                }, s.updateShareLog))
        } catch (_: Exception) { toast(s.updateShareLog) }
    }


    /** Language/theme change: save, then recreate so direction, texts
     *  and palette all flip together. onSaveInstanceState keeps the
     *  user on the settings/about page they were on. */
    private fun applySetting(key: String, value: String, current: String) {
        if (current == value) return
        prefs.edit().putString(key, value).commit()
        recreate()
    }

    private fun setStatus(text: String, color: Int) {
        statusText.text = text; statusDot.setTextColor(color)
    }

    // ---- intents: pair link + share --------------------------------------
    private fun handleIntent(intent: Intent?) {
        if (intent == null) return
        when (intent.action) {
            Intent.ACTION_SEND, Intent.ACTION_SEND_MULTIPLE -> {
                handleShare(intent)
                setIntent(Intent()) // don't re-share on recreate
            }
            else -> {
                val uri = intent.data ?: return
                if (uri.scheme == "ymbridge" || uri.scheme == "textbridge") handlePairUri(uri)
            }
        }
    }

    private fun handleShare(intent: Intent) {
        val uris = mutableListOf<Uri>()
        if (intent.action == Intent.ACTION_SEND_MULTIPLE) {
            @Suppress("DEPRECATION")
            intent.getParcelableArrayListExtra<Uri>(Intent.EXTRA_STREAM)?.let { uris.addAll(it) }
        } else {
            @Suppress("DEPRECATION")
            intent.getParcelableExtra<Uri>(Intent.EXTRA_STREAM)?.let { uris.add(it) }
        }
        intent.clipData?.let { cd ->
            for (i in 0 until cd.itemCount) cd.getItemAt(i).uri?.let { uris.add(it) }
        }
        val text = intent.getStringExtra(Intent.EXTRA_TEXT)?.trim().orEmpty()
        val files = uris.distinct()
        if (files.isNotEmpty()) addUploads(files)
        if (text.isNotEmpty()) {
            if (connected) {
                ws?.sendRaw(JSONObject().put("type", "add")
                    .put("note", JSONObject().put("text", text).put("from", "phone")).toString())
                toast(s.textSent)
            } else {
                // Never lose shared text: park it in the composer.
                input.setText(text)
                toast(s.textParked)
            }
        }
        if (files.isNotEmpty() && !connected) {
            // Share is queued and persisted; land on Home (the pairing
            // screen) so pairing is the obvious next step, and the
            // upload kicks off by itself once connected.
            showPage(Page.HOME)
            toast(s.shareWaitingPair)
        }
    }

    /** QR / deep link: carries every candidate laptop address + the code. */
    private fun handlePairUri(uri: Uri) {
        val code = uri.getQueryParameter("code") ?: return
        val hosts = (uri.getQueryParameter("hosts")?.split(",") ?: emptyList()) +
            listOfNotNull(uri.getQueryParameter("host"))
        if (hosts.isEmpty()) return
        codeInput.setText(code)
        setStatus(s.scannedConnecting, cAmber)
        connect(hosts, code)
    }

    private fun startScan() {
        if (checkSelfPermission(Manifest.permission.CAMERA) != PackageManager.PERMISSION_GRANTED) {
            requestPermissions(arrayOf(Manifest.permission.CAMERA), REQ_CAMERA)
            return
        }
        @Suppress("DEPRECATION")
        startActivityForResult(Intent(this, ScanActivity::class.java), REQ_SCAN)
    }

    private fun pickFiles() {
        val intent = Intent(Intent.ACTION_OPEN_DOCUMENT).apply {
            addCategory(Intent.CATEGORY_OPENABLE)
            type = "*/*"
            putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true)
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or
                Intent.FLAG_GRANT_PERSISTABLE_URI_PERMISSION)
        }
        @Suppress("DEPRECATION")
        startActivityForResult(intent, REQ_PICK)
    }

    private fun pickFolder() {
        val intent = Intent(Intent.ACTION_OPEN_DOCUMENT_TREE).apply {
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or
                Intent.FLAG_GRANT_PERSISTABLE_URI_PERMISSION)
        }
        @Suppress("DEPRECATION")
        startActivityForResult(intent, REQ_FOLDER)
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>,
                                            grantResults: IntArray) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        val granted = grantResults.firstOrNull() == PackageManager.PERMISSION_GRANTED
        when (requestCode) {
            REQ_CAMERA -> if (granted) startScan() else toast(s.cameraPermission)
            REQ_NOTIF -> if (granted) updateTransferNotification(force = true)
            REQ_STORAGE -> {
                val note = pendingDownloadNote; pendingDownloadNote = null
                if (granted && note != null) startDownload(note)
                else if (!granted) toast(s.storagePermission)
            }
        }
    }

    @Deprecated("classic result API, no AndroidX on purpose")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        when (requestCode) {
            REQ_SCAN -> {
                val uriText = data?.getStringExtra("pair_uri")
                if (resultCode == RESULT_OK && uriText != null) handlePairUri(Uri.parse(uriText))
                else setStatus(s.scanIncomplete, cAmber)
            }
            REQ_FOLDER -> {
                val treeUri = data?.data
                if (resultCode == RESULT_OK && treeUri != null) {
                    try {
                        contentResolver.takePersistableUriPermission(
                            treeUri, Intent.FLAG_GRANT_READ_URI_PERMISSION)
                    } catch (_: Exception) {}
                    zipFolder(treeUri)
                }
            }
            REQ_INSTALL_PERMISSION -> {
                // Back from the "allow installs" settings page: continue
                // the install if allowed now, else explain + offer retry.
                if (Build.VERSION.SDK_INT < 26 ||
                    packageManager.canRequestPackageInstalls()) requestInstall()
                else {
                    logUpdate("permission", null, "still not allowed after settings")
                    showUpdateError(s.updateErrPermission, retryInstall = true)
                }
            }
            REQ_PICK -> {
                if (resultCode != RESULT_OK || data == null) return
                val uris = mutableListOf<Uri>()
                data.clipData?.let { cd ->
                    for (i in 0 until cd.itemCount) cd.getItemAt(i).uri?.let { uris.add(it) }
                }
                data.data?.let { uris.add(it) }
                val files = uris.distinct()
                if (files.isNotEmpty()) {
                    addUploads(files)
                    if (!connected) toast(s.filesWaiting)
                }
            }
        }
    }

    companion object {
        private const val REQ_SCAN = 41
        private const val REQ_CAMERA = 42
        private const val REQ_PICK = 43
        private const val REQ_STORAGE = 44
        private const val REQ_FOLDER = 45
        private const val REQ_NOTIF = 46
        private const val REQ_INSTALL_PERMISSION = 47
    }

    // ---- connection --------------------------------------------------------
    private fun discover() {
        thread(isDaemon = true) {
            try {
                val sock = DatagramSocket()
                sock.broadcast = true; sock.soTimeout = 3000
                val msg = "TEXTBRIDGE?".toByteArray()
                sock.send(DatagramPacket(msg, msg.size, InetAddress.getByName("255.255.255.255"), 8766))
                val buf = ByteArray(256)
                val pkt = DatagramPacket(buf, buf.size)
                sock.receive(pkt)
                val reply = String(pkt.data, 0, pkt.length)
                if (reply.startsWith("TEXTBRIDGE!")) {
                    // The reply packet's source address is by construction
                    // an interface this phone can reach — trust it over
                    // any address the laptop guessed about itself.
                    val host = pkt.address?.hostAddress
                        ?: reply.split(" ").getOrNull(1) ?: return@thread
                    val fallbacks = reply.split(" ").getOrNull(3)?.split(",") ?: emptyList()
                    runOnUiThread {
                        if (hostInput.text.isEmpty()) hostInput.setText(host)
                        val c = codeInput.text.toString().trim()
                        if (c.isNotEmpty() && !connected) {
                            connect(listOf(host) + fallbacks, c)
                        } else if (!connected) {
                            setStatus(s.foundLaptop(host), cAmber)
                        }
                    }
                }
                sock.close()
            } catch (_: Exception) {}
        }
    }

    /** Accepts raw entries like "192.168.1.5", "192.168.1.5:8765", "http://…". */
    private fun normalizeHosts(raw: List<String>): List<String> =
        raw.flatMap { it.split(",") }
            .map { it.trim().removePrefix("http://").removePrefix("https://")
                .substringBefore("/").substringBefore(":") }
            .filter { it.isNotEmpty() && it != "localhost" && it != "127.0.0.1" }
            .distinct()

    private fun connect(rawHosts: List<String>, code: String) {
        val hosts = normalizeHosts(rawHosts)
        if (hosts.isEmpty() || code.isEmpty()) {
            toast(s.needQrOrManual)
            return
        }
        prefs.edit().putString("host", hosts.joinToString(","))
            .putString("code", code).apply()
        currentCode = code; connected = false; authFailed = false
        currentHost = hosts.first()
        setStatus(s.connecting(hosts.size), cAmber)
        ws?.stop()
        ws = WsClient(hosts, 8765, code, onMsg = { msg ->
            val m = JSONObject(msg)
            when (m.optString("type")) {
                "auth" -> runOnUiThread {
                    if (m.optBoolean("ok")) {
                        connected = true; authFailed = false
                        setStatus(s.connectedTo(currentHost ?: ""), cGreen)
                        kickUploads()
                    } else {
                        connected = false; authFailed = true
                        setStatus(s.wrongCode, cRed)
                    }
                }
                "sync" -> {
                    val arr = m.optJSONArray("notes") ?: JSONArray()
                    notes = (0 until arr.length()).map { Note.fromJson(arr.getJSONObject(it)) }
                    saveCache()
                    runOnUiThread { renderNotes() }
                }
            }
        }, onState = { up ->
            if (!up) {
                connected = false
                runOnUiThread {
                    if (!authFailed) setStatus(s.connectionLost, cAmber)
                }
            }
        }, onHost = { host ->
            currentHost = host
            runOnUiThread {
                hostInput.setText(host)
                prefs.edit().putString("host", host).apply()
                if (connected) setStatus(s.connectedTo(host), cGreen)
            }
        })
        ws!!.connect()
    }

    private fun hostForTransfer(): String? =
        currentHost ?: normalizeHosts(listOf(prefs.getString("host", "") ?: "")).firstOrNull()

    private fun sendText() {
        val t = input.text.toString().trim()
        if (t.isEmpty()) return
        if (!connected) {
            // Keep the text (and its saved draft): clearing it would
            // look like it was sent.
            toast(s.notConnectedKept)
            return
        }
        ws?.sendRaw(JSONObject().put("type", "add")
            .put("note", JSONObject().put("text", t).put("from", "phone")).toString())
        input.setText("")
    }

    private fun confirmClear() {
        if (!connected) { toast(s.notConnected); return }
        AlertDialog.Builder(this)
            .setTitle(s.clearTitle)
            .setMessage(s.clearMessage)
            .setPositiveButton(s.delete) { _, _ ->
                ws?.sendRaw(JSONObject().put("type", "clear").toString())
            }
            .setNegativeButton(s.cancel, null)
            .show()
    }

    // ---- uploads -----------------------------------------------------------
    private fun addUploads(uris: List<Uri>) {
        // Persist read permission where the source allows it (picker
        // does; most share intents don't) so resume survives app death.
        for (uri in uris) {
            try {
                contentResolver.takePersistableUriPermission(
                    uri, Intent.FLAG_GRANT_READ_URI_PERMISSION)
            } catch (_: Exception) {}
        }
        metaExec.execute {
            val items = uris.mapNotNull { uri -> queryMeta(uri) }
            runOnUiThread {
                synchronized(uploads) { uploads.addAll(items) }
                saveTransfers(); renderTransfers(); kickUploads()
                if (items.isEmpty()) toast(s.unreadableFiles)
            }
        }
    }

    /** Name/size/mime for a content uri; streams a count only if size unknown. */
    private fun queryMeta(uri: Uri): UploadItem? {
        var name = ""; var size = -1L
        try {
            contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE),
                null, null, null)?.use { cur ->
                if (cur.moveToFirst()) {
                    name = cur.getString(0) ?: ""
                    if (!cur.isNull(1)) size = cur.getLong(1)
                }
            }
        } catch (_: Exception) {}
        if (name.isEmpty()) name = uri.lastPathSegment?.substringAfterLast('/') ?: s.genericFileName
        if (size < 0) {
            try {
                contentResolver.openFileDescriptor(uri, "r")?.use { size = it.statSize }
            } catch (_: Exception) {}
        }
        if (size < 0) { // last resort: count by streaming (never into memory)
            try {
                var total = 0L
                contentResolver.openInputStream(uri)?.use { inp ->
                    val buf = ByteArray(64 * 1024)
                    while (true) { val n = inp.read(buf); if (n < 0) break; total += n }
                } ?: return null
                size = total
            } catch (_: Exception) { return null }
        }
        var mime = try { contentResolver.getType(uri) } catch (_: Exception) { null } ?: ""
        if (mime.isEmpty()) {
            val ext = name.substringAfterLast('.', "").lowercase(Locale.US)
            mime = MimeTypeMap.getSingleton().getMimeTypeFromExtension(ext)
                ?: "application/octet-stream"
        }
        return UploadItem(UUID.randomUUID().toString(), uri.toString(), name, size, mime)
    }

    // ---- folder zipping ----------------------------------------------------
    private class ZipEntryInfo(val docId: String, val path: String,
                               val size: Long, val isDir: Boolean)

    /**
     * Zips a picked folder (streamed, nested files + Arabic names kept)
     * into the app cache, showing progress in the normal upload list as
     * "<folder>.zip"; once zipped it queues/resumes like any other file,
     * including after process death (the zip path is persisted).
     */
    private fun zipFolder(treeUri: Uri) {
        zipExec.execute {
            val rootDocId = try {
                DocumentsContract.getTreeDocumentId(treeUri)
            } catch (_: Exception) { null }
            if (rootDocId == null) {
                runOnUiThread { toast(s.folderUnreadable) }
                return@execute
            }
            var folderName = ""
            try {
                contentResolver.query(
                    DocumentsContract.buildDocumentUriUsingTree(treeUri, rootDocId),
                    arrayOf(DocumentsContract.Document.COLUMN_DISPLAY_NAME),
                    null, null, null)?.use { cur ->
                    if (cur.moveToFirst()) folderName = cur.getString(0) ?: ""
                }
            } catch (_: Exception) {}
            folderName = folderName.replace('/', '_').replace('\\', '_')
                .trim().ifEmpty { s.genericFolderName }
            val item = UploadItem(UUID.randomUUID().toString(), treeUri.toString(),
                "$folderName.zip", 0, "application/zip").apply {
                state = UpState.ZIPPING
                isFolderZip = true
                token = FileTransfer.CancelToken()
            }
            val zipFile = File(File(cacheDir, "zips").apply { mkdirs() },
                item.id + ".zip")
            item.localFile = zipFile.absolutePath
            runOnUiThread {
                synchronized(uploads) { uploads.add(item) }
                saveTransfers(); renderTransfers()
            }
            try {
                val entries = mutableListOf<ZipEntryInfo>()
                val usedPaths = mutableSetOf<String>()
                fun uniquePath(path: String, isDir: Boolean): String {
                    if (usedPaths.add(path)) return path
                    if (isDir) return path // merge duplicate dirs
                    var n = 2
                    while (true) {
                        val base = path.substringBeforeLast('.')
                        val ext = path.substringAfterLast('.', "")
                        val candidate =
                            if (ext.isEmpty() || base.isEmpty()) "$path ($n)"
                            else "$base ($n).$ext"
                        if (usedPaths.add(candidate)) return candidate
                        n++
                    }
                }
                fun collect(docId: String, prefix: String) {
                    val childrenUri = DocumentsContract
                        .buildChildDocumentsUriUsingTree(treeUri, docId)
                    val rows = mutableListOf<Array<String?>>()
                    contentResolver.query(childrenUri, arrayOf(
                        DocumentsContract.Document.COLUMN_DOCUMENT_ID,
                        DocumentsContract.Document.COLUMN_DISPLAY_NAME,
                        DocumentsContract.Document.COLUMN_MIME_TYPE,
                        DocumentsContract.Document.COLUMN_SIZE),
                        null, null, null)?.use { cur ->
                        while (cur.moveToNext()) {
                            rows.add(arrayOf(cur.getString(0), cur.getString(1),
                                cur.getString(2),
                                if (cur.isNull(3)) null else cur.getLong(3).toString()))
                        }
                    } ?: throw java.io.IOException("cannot list folder")
                    for (row in rows) {
                        val childId = row[0] ?: continue
                        val childName = (row[1] ?: s.genericFileName)
                            .replace('/', '_').replace('\\', '_')
                        val isDir = row[2] ==
                            DocumentsContract.Document.MIME_TYPE_DIR
                        val path = uniquePath("$prefix/$childName", isDir)
                        entries.add(ZipEntryInfo(childId, path,
                            row[3]?.toLongOrNull() ?: -1L, isDir))
                        if (item.token?.cancelled == true)
                            throw java.io.InterruptedIOException("cancelled")
                        if (isDir) collect(childId, path)
                    }
                }
                entries.add(ZipEntryInfo(rootDocId,
                    uniquePath(folderName, true), 0, true))
                collect(rootDocId, folderName)
                item.zipFiles = entries.count { !it.isDir }
                item.zipTotal = entries.filter { !it.isDir && it.size > 0 }
                    .sumOf { it.size }
                runOnUiThread { renderTransfers() }
                var lastUi = 0L
                ZipOutputStream(BufferedOutputStream(
                    FileOutputStream(zipFile), 64 * 1024)).use { zip ->
                    val buf = ByteArray(64 * 1024)
                    for (entry in entries) {
                        if (item.token?.cancelled == true)
                            throw java.io.InterruptedIOException("cancelled")
                        zip.putNextEntry(ZipEntry(
                            if (entry.isDir) entry.path + "/" else entry.path))
                        if (!entry.isDir) {
                            val docUri = DocumentsContract
                                .buildDocumentUriUsingTree(treeUri, entry.docId)
                            val inp = contentResolver.openInputStream(docUri)
                                ?: throw java.io.IOException("cannot open file")
                            inp.use {
                                while (true) {
                                    if (item.token?.cancelled == true)
                                        throw java.io.InterruptedIOException("cancelled")
                                    val n = it.read(buf)
                                    if (n < 0) break
                                    zip.write(buf, 0, n)
                                    item.zipDone += n
                        updateTransferNotification()
                                    val now = System.currentTimeMillis()
                                    if (now - lastUi >= 150) {
                                        lastUi = now
                                        runOnUiThread { updateZipProgress(item) }
                                    }
                                }
                            }
                        }
                        zip.closeEntry()
                    }
                }
                item.size = zipFile.length()
                item.state = UpState.WAITING
                item.token = null
                runOnUiThread {
                    saveTransfers(); renderTransfers(); kickUploads()
                    if (!connected) toast(s.filesWaiting)
                }
            } catch (e: Exception) {
                val cancelled = item.token?.cancelled == true
                try { zipFile.delete() } catch (_: Exception) {}
                item.token = null
                runOnUiThread {
                    if (cancelled) {
                        synchronized(uploads) { uploads.remove(item) }
                    } else {
                        item.state = UpState.FAILED
                        item.error = s.zipFailed
                        item.localFile = ""
                    }
                    saveTransfers(); renderTransfers()
                }
            }
        }
    }

    private fun updateZipProgress(item: UploadItem) {
        val (bar, info) = upViews[item.id] ?: return
        if (item.zipTotal > 0) {
            bar.isIndeterminate = false
            bar.progress = (item.zipDone * 1000 / item.zipTotal).toInt()
        } else {
            bar.isIndeterminate = true
        }
        val parts = mutableListOf(s.zipping)
        if (item.zipTotal > 0) {
            parts.add("${(item.zipDone * 100 / item.zipTotal).toInt()}%")
            parts.add("${formatSize(item.zipDone)} / ${formatSize(item.zipTotal)}")
        } else if (item.zipDone > 0) {
            parts.add(formatSize(item.zipDone))
        }
        parts.add("${item.zipFiles} ${s.filesWord}")
        info.text = parts.joinToString(" • ")
    }

    private fun kickUploads() {
        if (!connected) return
        val waiting = synchronized(uploads) {
            uploads.filter { it.state == UpState.WAITING && !it.enqueued }
                .also { list -> list.forEach { it.enqueued = true } }
        }
        for (item in waiting) uploadExec.execute { runUpload(item) }
    }

    private fun runUpload(item: UploadItem) {
        if (item.state != UpState.WAITING) { item.enqueued = false; return }
        val token = FileTransfer.CancelToken()
        item.token = token; item.state = UpState.RUNNING; item.error = ""
        runOnUiThread { renderTransfers() }
        val uri = Uri.parse(item.uri)
        val outcome = FileTransfer.upload(
            hostProvider = { hostForTransfer() },
            code = currentCode.ifEmpty { prefs.getString("code", "") ?: "" },
            id = item.id, name = item.name, size = item.size, mime = item.mime,
            openStream = {
                if (item.localFile.isNotEmpty()) {
                    try {
                        FileInputStream(File(item.localFile))
                    } catch (_: Exception) {
                        throw FileTransfer.FatalTransfer(s.zipGone)
                    }
                } else {
                    try {
                        contentResolver.openInputStream(uri)
                    } catch (_: Exception) { null }
                        ?: throw FileTransfer.FatalTransfer(s.fileGone)
                }
            },
            token = token, lang = lang
        ) { p ->
            item.sent = p.done; item.speed = p.speedBps
            updateTransferNotification()
            runOnUiThread { updateUpProgress(item) }
        }
        item.enqueued = false; item.token = null
        runOnUiThread {
            when (outcome.result) {
                FileTransfer.Result.OK -> {
                    synchronized(uploads) { uploads.remove(item) }
                    if (item.localFile.isNotEmpty()) {
                        try { File(item.localFile).delete() } catch (_: Exception) {}
                    }
                    try {
                        contentResolver.releasePersistableUriPermission(
                            uri, Intent.FLAG_GRANT_READ_URI_PERMISSION)
                    } catch (_: Exception) {}
                    toast(s.sentToLaptop(item.name))
                }
                FileTransfer.Result.CANCELLED -> item.state = UpState.PAUSED
                FileTransfer.Result.FAILED -> {
                    // Connection dropped under it: back to the queue,
                    // it resumes automatically on reconnect.
                    if (!connected) { item.state = UpState.WAITING; item.error = "" }
                    else { item.state = UpState.FAILED; item.error = outcome.error }
                }
            }
            saveTransfers(); renderTransfers()
        }
    }

    private fun updateUpProgress(item: UploadItem) {
        val (bar, info) = upViews[item.id] ?: return
        val pct = if (item.size > 0) (item.sent * 100 / item.size).toInt() else 100
        bar.progress = if (item.size > 0) (item.sent * 1000 / item.size).toInt() else 1000
        info.text = uploadInfoText(item, pct)
    }

    private fun uploadInfoText(item: UploadItem, pct: Int): String {
        val parts = mutableListOf("$pct%", "${formatSize(item.sent)} / ${formatSize(item.size)}")
        formatSpeed(item.speed, lang).takeIf { it.isNotEmpty() }?.let { parts.add(it) }
        formatEta(item.size - item.sent, item.speed, lang).takeIf { it.isNotEmpty() }?.let { parts.add(it) }
        return parts.joinToString(" • ")
    }

    private fun renderTransfers() {
        transfersBox.removeAllViews(); upViews.clear()
        val items = synchronized(uploads) { uploads.toList() }
        transfersHeader.visibility = if (items.isEmpty()) View.GONE else View.VISIBLE
        for (item in items) {
            val card = card()
            card.addView(label("${iconForMime(item.mime, item.name)} ${item.name}", 15f, bold = true)
                .apply { maxLines = 2; ellipsize = TextUtils.TruncateAt.END })
            val info = label("", 13f, cMuted).apply { setPadding(0, dp(4), 0, 0) }
            when (item.state) {
                UpState.ZIPPING -> {
                    val bar = progressBar(); card.addView(bar); card.addView(info)
                    upViews[item.id] = bar to info; updateZipProgress(item)
                    card.addView(rowOf(smallBtn(s.cancel, cDanger).apply {
                        setOnClickListener { item.token?.cancel() }
                    }).apply { setPadding(0, dp(10), 0, 0) })
                }
                UpState.RUNNING -> {
                    val bar = progressBar(); card.addView(bar); card.addView(info)
                    upViews[item.id] = bar to info; updateUpProgress(item)
                    card.addView(rowOf(smallBtn(s.cancel, cDanger).apply {
                        setOnClickListener { item.token?.cancel() }
                    }).apply { setPadding(0, dp(10), 0, 0) })
                }
                UpState.WAITING -> {
                    info.text = s.waitingUpload(formatSize(item.size))
                    card.addView(info)
                    card.addView(rowOf(smallBtn(s.cancel).apply {
                        setOnClickListener { removeUpload(item) }
                    }).apply { setPadding(0, dp(10), 0, 0) })
                }
                UpState.PAUSED, UpState.FAILED -> {
                    info.text = if (item.state == UpState.PAUSED)
                        s.pausedUpload(formatSize(item.size))
                    else s.failedPrefix(item.error)
                    if (item.state == UpState.FAILED) info.setTextColor(cRed)
                    card.addView(info)
                    val canResume = !item.isFolderZip ||
                        (item.localFile.isNotEmpty() && File(item.localFile).exists())
                    val buttons = mutableListOf<Button>()
                    if (canResume) buttons.add(smallBtn(s.resume, cAccent).apply {
                        setOnClickListener {
                            item.state = UpState.WAITING; item.error = ""
                            saveTransfers(); renderTransfers(); kickUploads()
                            if (!connected) toast(s.willSendWhenConnected)
                        }
                    })
                    buttons.add(smallBtn(s.delete).apply {
                        setOnClickListener { removeUpload(item) }
                    })
                    card.addView(rowOf(*buttons.toTypedArray())
                        .apply { setPadding(0, dp(10), 0, 0) })
                }
            }
            transfersBox.addView(card)
        }
        updateTransferNotification()
    }

    private fun removeUpload(item: UploadItem) {
        val wasZipping = item.state == UpState.ZIPPING
        item.state = UpState.PAUSED // queued runner must skip it
        item.token?.cancel()
        synchronized(uploads) { uploads.remove(item) }
        if (!wasZipping && item.localFile.isNotEmpty()) {
            try { File(item.localFile).delete() } catch (_: Exception) {}
        }
        try {
            contentResolver.releasePersistableUriPermission(
                Uri.parse(item.uri), Intent.FLAG_GRANT_READ_URI_PERMISSION)
        } catch (_: Exception) {}
        saveTransfers(); renderTransfers()
    }

    // ---- downloads ---------------------------------------------------------
    private fun downloadDir(): File {
        val base = getExternalFilesDir("downloads") ?: File(filesDir, "downloads")
        return base.apply { mkdirs() }
    }

    private fun partFile(transferId: String): File =
        File(downloadDir(), transferId.replace(Regex("[^A-Za-z0-9._-]"), "_") + ".part")

    private fun downloadItemFor(note: Note): DownloadItem =
        downloads.getOrPut(note.downloadId) {
            DownloadItem(note.downloadId, note.fileName, note.size, note.mime)
        }

    private fun startDownload(note: Note) {
        if (Build.VERSION.SDK_INT < 29 &&
            checkSelfPermission(Manifest.permission.WRITE_EXTERNAL_STORAGE) !=
                PackageManager.PERMISSION_GRANTED) {
            pendingDownloadNote = note
            requestPermissions(arrayOf(Manifest.permission.WRITE_EXTERNAL_STORAGE), REQ_STORAGE)
            return
        }
        val item = downloadItemFor(note)
        if (item.state == DlState.RUNNING || item.enqueued) return
        if (!connected) { toast(s.notConnected); return }
        item.state = DlState.RUNNING; item.error = ""; item.enqueued = true
        item.token = FileTransfer.CancelToken() // cancellable while queued
        saveTransfers(); renderNotes(); updateTransferNotification(force = true)
        downloadExec.execute { runDownload(item) }
    }

    private fun runDownload(item: DownloadItem) {
        val token = item.token ?: FileTransfer.CancelToken().also { item.token = it }
        val part = partFile(item.transferId)
        item.received = if (part.exists()) part.length() else 0
        // Already fully downloaded earlier but publishing failed: retry
        // the publish only, no network.
        var outcome = if (item.size > 0 && part.exists() && part.length() == item.size) {
            FileTransfer.Outcome(FileTransfer.Result.OK)
        } else {
            FileTransfer.download(
                hostProvider = { hostForTransfer() },
                code = currentCode.ifEmpty { prefs.getString("code", "") ?: "" },
                transferId = item.transferId, totalSize = item.size,
                partFile = part, token = token, lang = lang
            ) { p ->
                item.received = p.done; item.speed = p.speedBps
                updateTransferNotification()
                runOnUiThread { updateDlProgress(item) }
            }
        }
        if (outcome.result == FileTransfer.Result.OK) {
            try {
                val (uri, path) = publishToDownloads(item, part)
                item.savedUri = uri; item.savedPath = path
                part.delete()
            } catch (e: Exception) {
                outcome = FileTransfer.Outcome(FileTransfer.Result.FAILED,
                    s.publishFailed)
            }
        }
        item.enqueued = false; item.token = null
        item.received = if (part.exists()) part.length() else item.size
        runOnUiThread {
            when (outcome.result) {
                FileTransfer.Result.OK -> {
                    item.state = DlState.DONE
                    toast(s.downloaded(item.name, item.savedPath))
                }
                FileTransfer.Result.CANCELLED -> item.state = DlState.PAUSED
                FileTransfer.Result.FAILED -> {
                    item.state = DlState.FAILED; item.error = outcome.error
                }
            }
            saveTransfers(); renderNotes(); updateTransferNotification(force = true)
        }
    }

    /** Copies the finished .part into Downloads/Ym_Bridge (streaming). */
    private fun publishToDownloads(item: DownloadItem, part: File): Pair<String, String> {
        val mime = item.mime.ifEmpty { "application/octet-stream" }
        // Never let a laptop-supplied name escape the Ym_Bridge folder.
        val safeName = item.name.substringAfterLast('/').substringAfterLast('\\')
            .ifEmpty { s.genericFileName }
        if (Build.VERSION.SDK_INT >= 29) {
            val values = ContentValues().apply {
                put(MediaStore.Downloads.DISPLAY_NAME, safeName)
                put(MediaStore.Downloads.MIME_TYPE, mime)
                put(MediaStore.Downloads.RELATIVE_PATH,
                    Environment.DIRECTORY_DOWNLOADS + "/Ym_Bridge")
                put(MediaStore.Downloads.IS_PENDING, 1)
            }
            val uri = contentResolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
                ?: throw java.io.IOException("MediaStore insert failed")
            try {
                contentResolver.openOutputStream(uri)?.use { out ->
                    part.inputStream().use { it.copyTo(out, 64 * 1024) }
                } ?: throw java.io.IOException("cannot open MediaStore output")
                values.clear(); values.put(MediaStore.Downloads.IS_PENDING, 0)
                contentResolver.update(uri, values, null, null)
            } catch (e: Exception) {
                try { contentResolver.delete(uri, null, null) } catch (_: Exception) {}
                throw e
            }
            var display = safeName
            try {
                contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME),
                    null, null, null)?.use { if (it.moveToFirst()) display = it.getString(0) ?: display }
            } catch (_: Exception) {}
            return uri.toString() to "${s.downloadsFolder}/Ym_Bridge/$display"
        }
        // Android 8/9 fallback: public Downloads folder + media scan.
        @Suppress("DEPRECATION")
        val dir = File(Environment.getExternalStoragePublicDirectory(
            Environment.DIRECTORY_DOWNLOADS), "Ym_Bridge").apply { mkdirs() }
        var target = File(dir, safeName)
        var n = 1
        while (target.exists()) {
            val base = safeName.substringBeforeLast('.')
            val ext = safeName.substringAfterLast('.', "")
            target = File(dir, if (ext.isEmpty()) "$base ($n)" else "$base ($n).$ext"); n++
        }
        part.inputStream().use { inp ->
            target.outputStream().use { inp.copyTo(it, 64 * 1024) }
        }
        MediaScannerConnection.scanFile(this, arrayOf(target.absolutePath),
            arrayOf(mime)) { _, uri ->
            if (uri != null) {
                item.savedUri = uri.toString()
                runOnUiThread { saveTransfers(); renderNotes() }
            }
        }
        return "" to "${s.downloadsFolder}/Ym_Bridge/${target.name}"
    }

    private fun openDownloaded(item: DownloadItem) {
        if (item.savedUri.isEmpty()) {
            toast(s.fileIn(item.savedPath))
            return
        }
        try {
            val intent = Intent(Intent.ACTION_VIEW).apply {
                setDataAndType(Uri.parse(item.savedUri),
                    item.mime.ifEmpty { "*/*" })
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            }
            startActivity(intent)
        } catch (_: Exception) {
            toast(s.noAppToOpen(item.savedPath))
        }
    }

    private fun updateDlProgress(item: DownloadItem) {
        val (bar, info) = dlViews[item.transferId] ?: return
        val pct = if (item.size > 0) (item.received * 100 / item.size).toInt() else 0
        bar.progress = if (item.size > 0) (item.received * 1000 / item.size).toInt() else 0
        val parts = mutableListOf("$pct%",
            "${formatSize(item.received)} / ${formatSize(item.size)}")
        formatSpeed(item.speed, lang).takeIf { it.isNotEmpty() }?.let { parts.add(it) }
        formatEta(item.size - item.received, item.speed, lang)
            .takeIf { it.isNotEmpty() }?.let { parts.add(it) }
        info.text = parts.joinToString(" • ")
    }

    // ---- history rendering ---------------------------------------------------
    private fun renderNotes() {
        listBox.removeAllViews(); dlViews.clear(); thumbViews.clear()
        if (notes.isEmpty()) {
            listBox.addView(label(s.historyEmpty,
                14f, cMuted).apply { setPadding(0, dp(16), 0, 0) })
            return
        }
        val fmt = SimpleDateFormat("d/M/yyyy h:mm a",
            if (lang == "en") Locale.US else Locale("ar", "EG"))
        for (note in notes) {
            val card = card()
            val fromLabel = when (note.from) {
                "phone" -> s.fromPhone
                "laptop" -> s.fromLaptop
                else -> note.from
            }
            card.addView(label(
                (if (note.pinned) "📌 " else "") + fromLabel + " — " + fmt.format(Date(note.time)),
                12f, cMuted))
            if (note.isFile) renderFileCard(card, note) else {
                card.addView(label(note.text, 17f).apply {
                    setPadding(0, dp(8), 0, dp(8)); setTextIsSelectable(true)
                })
            }
            val row = LinearLayout(this).apply {
                orientation = LinearLayout.HORIZONTAL; setPadding(0, dp(10), 0, 0)
            }
            fun addBtn(b: Button) {
                b.layoutParams = LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT
                ).apply { marginEnd = dp(8) }
                row.addView(b)
            }
            addBtn(smallBtn(if (note.isFile) s.copyName else s.copy).apply {
                setOnClickListener {
                    val cm = getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                    cm.setPrimaryClip(ClipData.newPlainText("text",
                        if (note.isFile) note.fileName else note.text))
                    toast(s.copied)
                }
            })
            addBtn(smallBtn(if (note.pinned) s.unpin else s.pin).apply {
                setOnClickListener {
                    if (connected) ws?.sendRaw(JSONObject().put("type", "pin")
                        .put("id", note.id).toString())
                    else toast(s.notConnected)
                }
            })
            addBtn(smallBtn(s.delete).apply {
                setOnClickListener {
                    if (connected) ws?.sendRaw(JSONObject().put("type", "delete")
                        .put("id", note.id).toString())
                    else toast(s.notConnected)
                }
            })
            card.addView(row)
            listBox.addView(card)
        }
    }

    private fun renderFileCard(card: LinearLayout, note: Note) {
        card.addView(label("${iconForMime(note.mime, note.fileName)} ${note.fileName}",
            16f, bold = true).apply {
            maxLines = 2; ellipsize = TextUtils.TruncateAt.END
            setPadding(0, dp(6), 0, 0)
        })
        card.addView(label(formatSize(note.size), 13f, cMuted)
            .apply { setPadding(0, dp(2), 0, 0) })

        if (note.from != "laptop") {
            card.addView(label(s.sentOk, 13f, cGreen)
                .apply { setPadding(0, dp(8), 0, 0) })
            return
        }
        val item = downloadItemFor(note)
        // Thumbnail for downloaded images (sampled decode, cached).
        if (note.mime.startsWith("image/") && item.state == DlState.DONE &&
            item.savedUri.isNotEmpty()) {
            val img = ImageView(this).apply {
                scaleType = ImageView.ScaleType.CENTER_CROP
                background = rounded(cCardAlt, 14)
                layoutParams = LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT, dp(190)
                ).apply { topMargin = dp(10) }
            }.also { roundClip(it, 14) }
            thumbViews[note.id] = img
            thumbCache[note.id]?.let { img.setImageBitmap(it) }
                ?: loadThumb(note.id, Uri.parse(item.savedUri))
            card.addView(img)
        }
        when (item.state) {
            DlState.NONE, DlState.PAUSED, DlState.FAILED -> {
                val part = partFile(item.transferId)
                val have = if (part.exists()) part.length() else 0
                val infoText = when {
                    item.state == DlState.FAILED -> item.error
                    have > 0 -> s.partialDownload(formatSize(have), formatSize(note.size))
                    else -> ""
                }
                if (infoText.isNotEmpty()) {
                    card.addView(label(infoText, 13f,
                        if (item.state == DlState.FAILED) cRed else cMuted)
                        .apply { setPadding(0, dp(8), 0, 0) })
                }
                card.addView(rowOf(smallBtn(
                    when {
                        item.state == DlState.FAILED -> s.retry
                        have > 0 -> s.resumeDownload
                        else -> s.download
                    }, cAccent).apply { setOnClickListener { startDownload(note) } }
                ).apply { setPadding(0, dp(10), 0, 0) })
            }
            DlState.RUNNING -> {
                val bar = progressBar(); card.addView(bar)
                val info = label("", 13f, cMuted).apply { setPadding(0, dp(4), 0, 0) }
                card.addView(info)
                dlViews[item.transferId] = bar to info; updateDlProgress(item)
                card.addView(rowOf(smallBtn(s.cancel, cDanger).apply {
                    setOnClickListener { item.token?.cancel() }
                }).apply { setPadding(0, dp(10), 0, 0) })
            }
            DlState.DONE -> {
                card.addView(label("📂 ${item.savedPath}", 13f, cGreen)
                    .apply { setPadding(0, dp(8), 0, 0) })
                card.addView(rowOf(
                    smallBtn(s.openFile, cAccent).apply {
                        setOnClickListener { openDownloaded(item) }
                    },
                    smallBtn(s.downloadAgain).apply {
                        setOnClickListener {
                            item.state = DlState.NONE
                            item.savedUri = ""; item.savedPath = ""
                            thumbCache.remove(note.id)
                            saveTransfers(); renderNotes(); startDownload(note)
                        }
                    }
                ).apply { setPadding(0, dp(10), 0, 0) })
            }
        }
    }

    /** Sampled decode (max ~640px) on a background thread; never full-size. */
    private fun loadThumb(noteId: String, uri: Uri) {
        metaExec.execute {
            val bmp = try {
                val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
                contentResolver.openInputStream(uri)?.use {
                    BitmapFactory.decodeStream(it, null, bounds)
                }
                var sample = 1
                while (bounds.outWidth / sample > 640 || bounds.outHeight / sample > 640) {
                    sample *= 2
                }
                val opts = BitmapFactory.Options().apply { inSampleSize = sample }
                contentResolver.openInputStream(uri)?.use {
                    BitmapFactory.decodeStream(it, null, opts)
                }
            } catch (_: Exception) { null }
            if (bmp != null) runOnUiThread {
                thumbCache[noteId] = bmp
                thumbViews[noteId]?.setImageBitmap(bmp)
            }
        }
    }

    // ---- persistence ---------------------------------------------------------
    private fun saveCache() {
        val arr = JSONArray()
        notes.forEach { arr.put(it.toJson()) }
        prefs.edit().putString("notes", arr.toString()).apply()
    }

    private fun loadCache() {
        try {
            val arr = JSONArray(prefs.getString("notes", "[]"))
            notes = (0 until arr.length()).map { Note.fromJson(arr.getJSONObject(it)) }
        } catch (_: Exception) {}
    }

    private fun saveTransfers() {
        val upArr = JSONArray()
        synchronized(uploads) {
            uploads.forEach { item ->
                upArr.put(JSONObject()
                    .put("id", item.id).put("uri", item.uri).put("name", item.name)
                    .put("size", item.size).put("mime", item.mime)
                    .put("localFile", item.localFile)
                    .put("isFolderZip", item.isFolderZip)
                    .put("state", when (item.state) {
                        UpState.RUNNING, UpState.WAITING -> "WAITING"
                        UpState.ZIPPING -> "ZIPPING"
                        UpState.PAUSED -> "PAUSED"
                        UpState.FAILED -> "FAILED"
                    })
                    .put("error", item.error))
            }
        }
        val dlArr = JSONArray()
        downloads.values.forEach { item ->
            if (item.state == DlState.NONE && item.savedUri.isEmpty()) return@forEach
            dlArr.put(JSONObject()
                .put("transferId", item.transferId).put("name", item.name)
                .put("size", item.size).put("mime", item.mime)
                .put("state", when (item.state) {
                    DlState.RUNNING -> "PAUSED" // interrupted by process death
                    else -> item.state.name
                })
                .put("savedUri", item.savedUri).put("savedPath", item.savedPath)
                .put("error", item.error))
        }
        prefs.edit().putString("uploads", upArr.toString())
            .putString("downloads", dlArr.toString()).apply()
    }

    private fun loadTransfers() {
        try {
            val upArr = JSONArray(prefs.getString("uploads", "[]"))
            for (i in 0 until upArr.length()) {
                val o = upArr.getJSONObject(i)
                val item = UploadItem(o.optString("id"), o.optString("uri"),
                    o.optString("name"), o.optLong("size"), o.optString("mime"))
                item.state = try {
                    UpState.valueOf(o.optString("state", "WAITING"))
                } catch (_: Exception) { UpState.WAITING }
                if (item.state == UpState.RUNNING) item.state = UpState.PAUSED
                item.error = o.optString("error")
                item.localFile = o.optString("localFile")
                item.isFolderZip = o.optBoolean("isFolderZip")
                if (item.state == UpState.ZIPPING) {
                    // Died mid-zip: the partial zip cannot be trusted.
                    if (item.localFile.isNotEmpty()) {
                        try { File(item.localFile).delete() } catch (_: Exception) {}
                    }
                    item.localFile = ""
                    item.state = UpState.FAILED
                    item.error = s.zipInterrupted
                } else if (item.localFile.isNotEmpty() &&
                    !File(item.localFile).exists() &&
                    item.state != UpState.FAILED) {
                    item.state = UpState.FAILED
                    item.error = s.zipGone
                }
                synchronized(uploads) { uploads.add(item) }
            }
        } catch (_: Exception) {}
        try {
            val dlArr = JSONArray(prefs.getString("downloads", "[]"))
            for (i in 0 until dlArr.length()) {
                val o = dlArr.getJSONObject(i)
                val item = DownloadItem(o.optString("transferId"), o.optString("name"),
                    o.optLong("size"), o.optString("mime"))
                item.state = try {
                    DlState.valueOf(o.optString("state", "NONE"))
                } catch (_: Exception) { DlState.NONE }
                if (item.state == DlState.RUNNING) item.state = DlState.PAUSED
                item.savedUri = o.optString("savedUri")
                item.savedPath = o.optString("savedPath")
                item.error = o.optString("error")
                downloads[item.transferId] = item
            }
        } catch (_: Exception) {}
    }

    private fun toast(t: String) = Toast.makeText(this, t, Toast.LENGTH_LONG).show()
}
