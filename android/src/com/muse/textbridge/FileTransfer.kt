package com.muse.textbridge

import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.URL
import java.net.URLEncoder
import java.security.MessageDigest

/**
 * File transfer protocol against the laptop server (same host:8765 as the
 * WebSocket, header X-TB-Code = pairing code). Pure JVM — no Android
 * imports — so the exact code that ships in the APK is exercised by the
 * JVM simulation test against a mock laptop.
 *
 * Upload (phone -> laptop), resumable:
 *   GET  /upload/status?id=ID                  -> {"received":N}
 *   POST /upload?id&name&size&mime&offset       raw body streamed from offset
 *   POST /upload/complete?id&name&size&mime&sha256
 * The SHA-256 covers the whole file; when resuming, the already-sent
 * prefix is read and hashed but not re-sent, in the same single pass.
 *
 * Download (laptop -> phone), resumable:
 *   GET /download?id=transferId with Range: bytes=N- appending to a .part
 *   file. A 200 answer to a Range request means the server ignored the
 *   range, so the .part is truncated and restarted from zero.
 *
 * Nothing here ever loads a whole file into memory (64 KB chunks), and
 * every entry point blocks — callers must run it on a background thread.
 * Transient IO failures retry with backoff, re-checking the resume point
 * each attempt; auth/client errors fail fast. Cancellation disconnects
 * the live connection so a blocked read/write unblocks immediately.
 */
object FileTransfer {
    /** Protocol port; a var only so the JVM simulation can avoid clashes. */
    var port = 8765

    /** Injectable for the JVM simulation; production uses real sockets. */
    internal var connectionFactory: (URL) -> HttpURLConnection =
        { it.openConnection() as HttpURLConnection }
    private const val CHUNK = 64 * 1024

    class CancelToken {
        @Volatile var cancelled = false
            private set
        @Volatile private var conn: HttpURLConnection? = null
        fun attach(c: HttpURLConnection) { conn = c; if (cancelled) c.disconnect() }
        fun detach(c: HttpURLConnection) { if (conn === c) conn = null }
        fun cancel() { cancelled = true; try { conn?.disconnect() } catch (_: Exception) {} }
    }

    data class Progress(val done: Long, val total: Long, val speedBps: Double)

    enum class Result { OK, CANCELLED, FAILED }

    /** [error] is a short user-facing reason when result == FAILED. */
    data class Outcome(val result: Result, val error: String = "")

    /** HTTP error that retrying will not fix (wrong code, bad request…). */
    private class FatalHttp(val code: Int) : IOException("HTTP $code")

    /** Failure retrying will not fix (source file gone/changed…). */
    class FatalTransfer(message: String) : IOException(message)

    private fun enc(s: String): String = URLEncoder.encode(s, "UTF-8")

    private fun open(host: String, path: String, code: String, token: CancelToken,
                     method: String = "GET"): HttpURLConnection {
        val c = connectionFactory(URL("http://$host:$port$path"))
        c.requestMethod = method
        c.connectTimeout = 5000
        c.readTimeout = 60000
        c.setRequestProperty("X-TB-Code", code)
        c.setRequestProperty("Connection", "close")
        token.attach(c)
        return c
    }

    private fun checkFatal(c: HttpURLConnection) {
        val rc = c.responseCode
        if (rc == 401 || rc == 403) throw FatalHttp(rc)
    }

    /** Throttled progress + smoothed speed, shared by up/down. */
    private class Reporter(val total: Long, val cb: (Progress) -> Unit) {
        private var lastTime = System.currentTimeMillis()
        private var lastDone = -1L
        private var ema = 0.0
        private var lastEmit = 0L
        fun report(done: Long, force: Boolean = false) {
            val now = System.currentTimeMillis()
            if (lastDone >= 0 && now > lastTime) {
                val inst = (done - lastDone) * 1000.0 / (now - lastTime)
                if (inst >= 0) ema = if (ema == 0.0) inst else ema * 0.7 + inst * 0.3
            }
            lastTime = now; lastDone = done
            if (force || now - lastEmit >= 150) {
                lastEmit = now
                cb(Progress(done, total, ema))
            }
        }
    }

    /**
     * Uploads one file. [hostProvider] is consulted per attempt so a
     * reconnect on a different laptop address is picked up mid-retry.
     * [openStream] must return a fresh stream over the whole file each
     * call (content-resolver stream on Android, file stream in tests).
     */
    fun upload(hostProvider: () -> String?, code: String, id: String, name: String,
               size: Long, mime: String, openStream: () -> InputStream,
               token: CancelToken, maxAttempts: Int = 8, lang: String = "ar",
               onProgress: (Progress) -> Unit): Outcome {
        var lastError = tr(lang, "حصلت مشكلة في الاتصال", "Connection problem")
        for (attempt in 1..maxAttempts) {
            if (token.cancelled) return Outcome(Result.CANCELLED)
            try {
                val host = hostProvider() ?: throw IOException("no host")
                val offset = uploadStatus(host, code, id, token)
                val sha = streamUpload(host, code, id, name, size, mime, offset,
                    openStream, token, lang, onProgress)
                if (token.cancelled) return Outcome(Result.CANCELLED)
                completeUpload(host, code, id, name, size, mime, sha, token)
                onProgress(Progress(size, size, 0.0))
                return Outcome(Result.OK)
            } catch (e: FatalTransfer) {
                return Outcome(Result.FAILED,
                    e.message ?: tr(lang, "حصلت مشكلة", "Something went wrong"))
            } catch (e: FatalHttp) {
                return Outcome(Result.FAILED,
                    if (e.code == 401 || e.code == 403)
                        tr(lang, "كود الربط غلط ❌", "Wrong pairing code ❌")
                    else tr(lang, "اللاب رفض الملف (HTTP ${e.code})",
                        "The laptop rejected the file (HTTP ${e.code})"))
            } catch (e: Exception) {
                if (token.cancelled) return Outcome(Result.CANCELLED)
                lastError = friendly(e, lang)
                if (attempt < maxAttempts && !sleepBackoff(attempt, token)) {
                    return Outcome(Result.CANCELLED)
                }
            }
        }
        return Outcome(Result.FAILED, lastError)
    }

    private fun uploadStatus(host: String, code: String, id: String, token: CancelToken): Long {
        val c = open(host, "/upload/status?id=${enc(id)}", code, token)
        try {
            checkFatal(c)
            if (c.responseCode == 404) return 0 // unknown id: nothing received yet
            if (c.responseCode != 200) throw IOException("status HTTP ${c.responseCode}")
            val body = c.inputStream.bufferedReader().use { it.readText() }
            val m = Regex("\"received\"\\s*:\\s*(\\d+)").find(body)
            return m?.groupValues?.get(1)?.toLongOrNull() ?: 0L
        } finally { token.detach(c); c.disconnect() }
    }

    /**
     * Streams the file once: hashes every byte, sends only bytes at or
     * after [offset]. Returns the hex SHA-256 of the whole file.
     */
    private fun streamUpload(host: String, code: String, id: String, name: String,
                             size: Long, mime: String, offsetIn: Long,
                             openStream: () -> InputStream, token: CancelToken,
                             lang: String, onProgress: (Progress) -> Unit): String {
        val offset = offsetIn.coerceIn(0, size)
        val digest = MessageDigest.getInstance("SHA-256")
        val reporter = Reporter(size, onProgress)
        reporter.report(offset, force = true)

        var conn: HttpURLConnection? = null
        // Empty file still POSTs (zero body at offset 0) so the laptop
        // creates the entry before /upload/complete verifies it.
        val out = if (offset < size || size == 0L) {
            val path = "/upload?id=${enc(id)}&name=${enc(name)}&size=$size" +
                "&mime=${enc(mime)}&offset=$offset"
            val c = open(host, path, code, token, "POST")
            c.doOutput = true
            c.setRequestProperty("Content-Type", "application/octet-stream")
            c.setFixedLengthStreamingMode(size - offset)
            conn = c
            c.outputStream
        } else null // laptop already has every byte; just hash + complete

        try {
            openStream().use { inp ->
                val buf = ByteArray(CHUNK)
                var pos = 0L
                while (true) {
                    if (token.cancelled) throw IOException("cancelled")
                    val n = inp.read(buf)
                    if (n < 0) break
                    digest.update(buf, 0, n)
                    if (out != null && pos + n > offset) {
                        val from = maxOf(0L, offset - pos).toInt()
                        out.write(buf, from, n - from)
                    }
                    pos += n
                    reporter.report(maxOf(pos, offset))
                }
                if (pos != size) throw FatalTransfer(tr(lang,
                        "الملف اتغير أثناء الإرسال — اختاره تاني",
                        "The file changed while sending — pick it again"))
            }
            if (conn != null) {
                out?.flush(); out?.close()
                checkFatal(conn)
                val rc = conn.responseCode
                if (rc !in 200..299) throw IOException("upload HTTP $rc")
                drainQuietly(conn)
            }
        } finally {
            try { out?.close() } catch (_: Exception) {}
            conn?.let { token.detach(it); it.disconnect() }
        }
        return digest.digest().joinToString("") { "%02x".format(it) }
    }

    private fun completeUpload(host: String, code: String, id: String, name: String,
                               size: Long, mime: String, sha256: String, token: CancelToken) {
        val path = "/upload/complete?id=${enc(id)}&name=${enc(name)}&size=$size" +
            "&mime=${enc(mime)}&sha256=$sha256"
        val c = open(host, path, code, token, "POST")
        try {
            c.doOutput = true
            c.setFixedLengthStreamingMode(0)
            c.outputStream.close()
            checkFatal(c)
            val rc = c.responseCode
            // Non-2xx here (e.g. hash mismatch / incomplete) is retryable:
            // the next attempt re-reads /upload/status and resumes.
            if (rc !in 200..299) throw IOException("complete HTTP $rc")
            drainQuietly(c)
        } finally { token.detach(c); c.disconnect() }
    }

    /**
     * Downloads into [partFile], resuming from its current length.
     * On OK the .part holds exactly [totalSize] bytes (when known > 0);
     * publishing it to Downloads is the caller's job.
     */
    fun download(hostProvider: () -> String?, code: String, transferId: String,
                 totalSize: Long, partFile: File, token: CancelToken,
                 maxAttempts: Int = 8, lang: String = "ar",
                 onProgress: (Progress) -> Unit): Outcome {
        var lastError = tr(lang, "حصلت مشكلة في الاتصال", "Connection problem")
        for (attempt in 1..maxAttempts) {
            if (token.cancelled) return Outcome(Result.CANCELLED)
            try {
                val host = hostProvider() ?: throw IOException("no host")
                downloadOnce(host, code, transferId, totalSize, partFile, token, onProgress)
                val have = if (partFile.exists()) partFile.length() else 0
                if (totalSize > 0 && have != totalSize) {
                    throw IOException("incomplete: $have != $totalSize")
                }
                onProgress(Progress(have, totalSize, 0.0))
                return Outcome(Result.OK)
            } catch (e: FatalTransfer) {
                return Outcome(Result.FAILED,
                    e.message ?: tr(lang, "حصلت مشكلة", "Something went wrong"))
            } catch (e: FatalHttp) {
                return Outcome(Result.FAILED,
                    if (e.code == 401 || e.code == 403)
                        tr(lang, "كود الربط غلط ❌", "Wrong pairing code ❌")
                    else if (e.code == 404)
                        tr(lang, "الملف مش موجود على اللاب ❌", "File not found on the laptop ❌")
                    else tr(lang, "اللاب رفض التنزيل (HTTP ${e.code})",
                        "The laptop rejected the download (HTTP ${e.code})"))
            } catch (e: Exception) {
                if (token.cancelled) return Outcome(Result.CANCELLED)
                lastError = friendly(e, lang)
                if (attempt < maxAttempts && !sleepBackoff(attempt, token)) {
                    return Outcome(Result.CANCELLED)
                }
            }
        }
        return Outcome(Result.FAILED, lastError)
    }

    private fun downloadOnce(host: String, code: String, transferId: String,
                             totalSize: Long, partFile: File, token: CancelToken,
                             onProgress: (Progress) -> Unit) {
        partFile.parentFile?.mkdirs()
        var have = if (partFile.exists()) partFile.length() else 0L
        if (totalSize > 0 && have > totalSize) { // corrupt/oversized part
            partFile.delete(); have = 0
        }
        if (totalSize > 0 && have == totalSize) return // already complete
        val c = open(host, "/download?id=${enc(transferId)}", code, token)
        try {
            if (have > 0) c.setRequestProperty("Range", "bytes=$have-")
            checkFatal(c)
            when (c.responseCode) {
                200 -> have = 0 // server ignored Range: restart from zero
                206 -> { /* appending, as asked */ }
                416 -> {
                    // Range beyond end: if we already hold the whole file
                    // the size check in download() will pass.
                    if (totalSize > 0 && have == totalSize) return
                    partFile.delete()
                    throw IOException("range not satisfiable, restarting")
                }
                404 -> throw FatalHttp(404)
                else -> throw IOException("download HTTP ${c.responseCode}")
            }
            val reporter = Reporter(totalSize, onProgress)
            reporter.report(have, force = true)
            c.inputStream.use { inp ->
                FileOutputStream(partFile, have > 0).use { out ->
                    val buf = ByteArray(CHUNK)
                    var done = have
                    while (true) {
                        if (token.cancelled) throw IOException("cancelled")
                        val n = inp.read(buf)
                        if (n < 0) break
                        out.write(buf, 0, n)
                        done += n
                        reporter.report(done)
                    }
                    out.flush()
                }
            }
        } finally { token.detach(c); c.disconnect() }
    }

    private fun drainQuietly(c: HttpURLConnection) {
        try {
            c.inputStream.use { inp ->
                val buf = ByteArray(8192); var total = 0
                while (total < 65536) { val n = inp.read(buf); if (n < 0) break; total += n }
            }
        } catch (_: Exception) {}
    }

    /** Backoff 2s,4s,8s… capped 15s. False if cancelled while waiting. */
    private fun sleepBackoff(attempt: Int, token: CancelToken): Boolean {
        var ms = minOf(2000L shl (attempt - 1), 15000L)
        while (ms > 0) {
            if (token.cancelled) return false
            val step = minOf(ms, 200L)
            Thread.sleep(step); ms -= step
        }
        return !token.cancelled
    }

    /** Tiny bilingual helper so this file stays dependency-free. */
    private fun tr(lang: String, ar: String, en: String): String =
        if (lang == "en") en else ar

    private fun friendly(e: Exception, lang: String): String = when {
        e.message?.contains("no host") == true ->
            tr(lang, "مش متصل باللاب", "Not connected to the laptop")
        e is java.net.ConnectException -> tr(lang,
            "مش قادر أوصل للاب — اتأكد إنه شغال وعلى نفس الشبكة",
            "Can't reach the laptop — check it's running on the same network")
        e is java.net.SocketTimeoutException -> tr(lang,
            "الاتصال باللاب بطيء أو انقطع", "The laptop connection is slow or dropped")
        e.message?.contains("file changed") == true -> tr(lang,
            "الملف اتغير أثناء الإرسال", "The file changed while sending")
        else -> tr(lang, "انقطع الاتصال أثناء النقل", "Connection dropped during transfer")
    }
}
