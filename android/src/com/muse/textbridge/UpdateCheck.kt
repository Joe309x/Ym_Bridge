package com.muse.textbridge

import org.json.JSONObject
import java.io.File
import java.net.HttpURLConnection
import java.net.URL
import java.security.MessageDigest

/**
 * Lightweight update check against the public GitHub repo.
 *
 * Honest limit: Android does not allow partial updates inside an APK, so
 * an update is a whole new APK — but ours is only ~1 MB. The manifest
 * (update.json in the repo root) carries the version, release notes,
 * the APK url and its SHA-256; the checksum is verified before the
 * installer is opened. Any failure (no internet, bad manifest) is
 * silent for the automatic check.
 */
object UpdateCheck {
    const val VERSION = "2.4.0"
    const val REPO_URL = "https://github.com/Joe309x/Ym_Bridge"
    private const val MANIFEST_URL =
        "https://raw.githubusercontent.com/Joe309x/Ym_Bridge/main/update.json"

    class Info(val version: String, val notes: String,
               val apkUrl: String, val sha256: String)

    /** Returns update info when a newer version exists, else null. Throws on network/parse errors. */
    fun fetch(): Info? {
        val conn = (URL(MANIFEST_URL).openConnection() as HttpURLConnection).apply {
            connectTimeout = 8000; readTimeout = 8000
            setRequestProperty("User-Agent", "Ym_Bridge/$VERSION")
        }
        val text = conn.inputStream.bufferedReader(Charsets.UTF_8).use { it.readText() }
        val o = JSONObject(text)
        val version = o.optString("version").trim()
        if (version.isEmpty() || !isNewer(version, VERSION)) return null
        val apkUrl = o.optString("android_apk_url").trim()
        if (!apkUrl.startsWith("https://")) return null
        return Info(version, o.optString("notes").trim(), apkUrl,
            o.optString("android_apk_sha256").trim().lowercase())
    }

    /** Downloads the APK to [dest], verifying SHA-256 when the manifest provides one. */
    fun download(info: Info, dest: File) {
        val conn = (URL(info.apkUrl).openConnection() as HttpURLConnection).apply {
            connectTimeout = 15000; readTimeout = 60000
            setRequestProperty("User-Agent", "Ym_Bridge/$VERSION")
            instanceFollowRedirects = true
        }
        val digest = MessageDigest.getInstance("SHA-256")
        conn.inputStream.use { input ->
            dest.outputStream().use { out ->
                val buf = ByteArray(64 * 1024)
                while (true) {
                    val n = input.read(buf); if (n < 0) break
                    out.write(buf, 0, n); digest.update(buf, 0, n)
                }
            }
        }
        if (info.sha256.isNotEmpty()) {
            val actual = digest.digest().joinToString("") { "%02x".format(it) }
            if (actual != info.sha256) {
                dest.delete()
                throw IllegalStateException("checksum mismatch")
            }
        }
    }

    fun isNewer(candidate: String, current: String): Boolean {
        fun parts(v: String) = v.trim().trimStart('v').split('.')
            .map { it.takeWhile { c -> c.isDigit() }.toIntOrNull() ?: 0 }
        val a = parts(candidate); val b = parts(current)
        for (i in 0 until maxOf(a.size, b.size)) {
            val x = a.getOrElse(i) { 0 }; val y = b.getOrElse(i) { 0 }
            if (x != y) return x > y
        }
        return false
    }
}
