package com.muse.textbridge

import org.json.JSONObject
import java.util.Locale

/**
 * One history entry. kind="text" carries [text]; kind="file" carries
 * [fileName]/[size]/[mime] and, for files the laptop sent, [transferId]
 * used by GET /download. Old servers/notes omit the file fields, so
 * every one of them defaults safely.
 */
data class Note(
    val id: String,
    val text: String,
    val from: String,
    val pinned: Boolean,
    val time: Long,
    val kind: String = "text",
    val fileName: String = "",
    val size: Long = 0,
    val mime: String = "",
    val transferId: String = ""
) {
    val isFile: Boolean get() = kind == "file"
    /** Id to ask the laptop for when downloading this file. */
    val downloadId: String get() = transferId.ifEmpty { id }

    fun toJson(): JSONObject = JSONObject()
        .put("id", id).put("text", text).put("from", from)
        .put("pinned", pinned).put("time", time)
        .put("kind", kind).put("fileName", fileName)
        .put("size", size).put("mime", mime).put("transferId", transferId)

    companion object {
        fun fromJson(n: JSONObject): Note = Note(
            id = n.optString("id"),
            text = n.optString("text"),
            from = n.optString("from"),
            pinned = n.optBoolean("pinned"),
            time = n.optLong("time"),
            kind = n.optString("kind").ifEmpty { "text" },
            fileName = n.optString("fileName"),
            size = n.optLong("size"),
            mime = n.optString("mime"),
            transferId = n.optString("transferId")
        )
    }
}

/** "1.4 MB" style, western digits so sizes stay readable in RTL text. */
fun formatSize(bytes: Long): String {
    if (bytes < 0) return "؟"
    if (bytes < 1024) return "$bytes B"
    val units = arrayOf("KB", "MB", "GB", "TB")
    var v = bytes.toDouble() / 1024
    var i = 0
    while (v >= 1024 && i < units.lastIndex) { v /= 1024; i++ }
    return String.format(Locale.US, if (v >= 100) "%.0f %s" else "%.1f %s", v, units[i])
}

fun formatSpeed(bytesPerSec: Double, lang: String = "ar"): String =
    if (bytesPerSec <= 0) "" else formatSize(bytesPerSec.toLong()) +
        if (lang == "en") "/s" else "/ث"

/** Rough remaining time, "" when it cannot be estimated. */
fun formatEta(remainingBytes: Long, bytesPerSec: Double, lang: String = "ar"): String {
    if (bytesPerSec <= 0 || remainingBytes <= 0) return ""
    val sec = (remainingBytes / bytesPerSec).toLong()
    if (lang == "en") return when {
        sec < 5 -> "a few seconds left"
        sec < 60 -> "~$sec s left"
        sec < 3600 -> "~${sec / 60} min left"
        else -> "~${sec / 3600} h left"
    }
    return when {
        sec < 5 -> "باقي ثواني"
        sec < 60 -> "باقي ~$sec ثانية"
        sec < 3600 -> "باقي ~${sec / 60} دقيقة"
        else -> "باقي ~${sec / 3600} ساعة"
    }
}

/** Emoji icon per file type for history/transfer cards. */
fun iconForMime(mime: String, name: String = ""): String {
    val ext = name.substringAfterLast('.', "").lowercase(Locale.US)
    return when {
        mime.startsWith("image/") -> "🖼️"
        mime.startsWith("video/") -> "🎬"
        mime.startsWith("audio/") -> "🎵"
        mime == "application/pdf" || ext == "pdf" -> "📕"
        ext in setOf("zip", "rar", "7z", "tar", "gz", "xz") ||
            mime.contains("zip") || mime.contains("compressed") -> "📦"
        ext == "apk" -> "📱"
        ext in setOf("doc", "docx", "odt", "rtf") -> "📝"
        ext in setOf("xls", "xlsx", "csv", "ods") -> "📊"
        ext in setOf("ppt", "pptx", "odp") -> "📽️"
        mime.startsWith("text/") || ext in setOf("txt", "md", "log") -> "📄"
        else -> "📎"
    }
}
