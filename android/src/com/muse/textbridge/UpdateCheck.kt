package com.muse.textbridge

import org.json.JSONObject
import java.io.File
import java.io.IOException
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
 * installer is opened.
 *
 * Every failure is a typed [UpdateException] so the UI can explain the
 * real cause (network vs checksum vs storage) instead of one misleading
 * "check your internet" message. Automatic checks stay silent offline;
 * manual checks and the download/install steps always report.
 */
object UpdateCheck {
    const val VERSION = "2.4.1"
    const val REPO_URL = "https://github.com/Joe309x/Ym_Bridge"
    private const val MANIFEST_URL =
        "https://raw.githubusercontent.com/Joe309x/Ym_Bridge/main/update.json"

    enum class Kind { NETWORK, HTTP, CHECKSUM, STORAGE, MANIFEST }

    class UpdateException(val kind: Kind, message: String, cause: Throwable? = null) :
        Exception(message, cause)

    class Info(val version: String, val notes: String,
               val apkUrl: String, val sha256: String)

    /** Returns update info when a newer version exists, else null. Throws [UpdateException]. */
    fun fetch(): Info? {
        val text = try {
            val conn = (URL(MANIFEST_URL).openConnection() as HttpURLConnection).apply {
                connectTimeout = 8000; readTimeout = 8000
                setRequestProperty("User-Agent", "Ym_Bridge/$VERSION")
            }
            if (conn.responseCode !in 200..299)
                throw UpdateException(Kind.HTTP, "manifest HTTP ${conn.responseCode}")
            conn.inputStream.bufferedReader(Charsets.UTF_8).use { it.readText() }
        } catch (e: UpdateException) { throw e
        } catch (e: IOException) {
            throw UpdateException(Kind.NETWORK, "manifest fetch: ${e.message}", e)
        }
        val o = try { JSONObject(text) } catch (e: Exception) {
            throw UpdateException(Kind.MANIFEST, "manifest parse: ${e.message}", e)
        }
        val version = o.optString("version").trim()
        if (version.isEmpty() || !isNewer(version, VERSION)) return null
        val apkUrl = o.optString("android_apk_url").trim()
        if (!apkUrl.startsWith("https://"))
            throw UpdateException(Kind.MANIFEST, "manifest has no https android_apk_url")
        return Info(version, o.optString("notes").trim(), apkUrl,
            o.optString("android_apk_sha256").trim().lowercase())
    }

    /** Downloads the APK to [dest], verifying SHA-256 when the manifest provides one. */
    fun download(info: Info, dest: File) {
        val conn = try {
            (URL(info.apkUrl).openConnection() as HttpURLConnection).apply {
                connectTimeout = 15000; readTimeout = 60000
                setRequestProperty("User-Agent", "Ym_Bridge/$VERSION")
                instanceFollowRedirects = true
            }
        } catch (e: IOException) {
            throw UpdateException(Kind.NETWORK, "apk connect: ${e.message}", e)
        }
        try {
            if (conn.responseCode !in 200..299)
                throw UpdateException(Kind.HTTP, "apk HTTP ${conn.responseCode}")
            val total = conn.contentLengthLong
            // APK lands in cache, then PackageInstaller stages its own
            // copy: require room for both before starting.
            if (total > 0 && dest.parentFile != null &&
                dest.parentFile!!.usableSpace in 1 until total * 2)
                throw UpdateException(Kind.STORAGE,
                    "free=${dest.parentFile!!.usableSpace} need~${total * 2}")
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
            if (total > 0 && dest.length() != total)
                throw UpdateException(Kind.NETWORK,
                    "apk truncated: got ${dest.length()} of $total")
            if (info.sha256.isNotEmpty()) {
                val actual = digest.digest().joinToString("") { "%02x".format(it) }
                if (actual != info.sha256) {
                    dest.delete()
                    throw UpdateException(Kind.CHECKSUM, "sha256 mismatch")
                }
            }
        } catch (e: UpdateException) { throw e
        } catch (e: IOException) {
            // A write failure with almost no space left is storage, not net.
            val free = dest.parentFile?.usableSpace ?: -1
            if (free in 0 until 2L * 1024 * 1024)
                throw UpdateException(Kind.STORAGE, "write: ${e.message} free=$free", e)
            throw UpdateException(Kind.NETWORK, "apk download: ${e.message}", e)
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
