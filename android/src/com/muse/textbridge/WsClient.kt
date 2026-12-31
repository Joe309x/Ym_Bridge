package com.muse.textbridge

import org.json.JSONObject
import java.io.*
import java.net.*
import java.util.*
import java.util.concurrent.Executors
import kotlin.concurrent.thread

/**
 * Minimal RFC6455 WebSocket client (text frames) over a plain socket.
 * Takes every candidate laptop address from the QR code and tries them
 * in order until one answers and accepts the pairing code — so a wrong
 * first guess (virtual adapter, gateway *.1) no longer blocks pairing.
 * After a drop it reconnects starting from the address that worked.
 */
class WsClient(private val hosts: List<String>, private val port: Int, private val code: String,
               private val onMsg: (String) -> Unit, private val onState: (Boolean) -> Unit,
               private val onHost: (String) -> Unit = {},
               // Injectable for tests; production always uses real sockets.
               private val socketFactory: () -> Socket = { Socket() }) {
    @Volatile var open = false
    @Volatile private var stopped = false
    @Volatile private var socket: Socket? = null
    @Volatile private var out: OutputStream? = null
    private val sendLock = Any()
    // All user-triggered sends run here, never on the caller's thread.
    // The send/pin/delete/clear buttons call sendRaw from the Android UI
    // thread, and writing to a socket there throws
    // NetworkOnMainThreadException (targetSdk >= 11). That exception used
    // to be swallowed, so phone -> laptop silently never left the phone
    // while receiving (background read thread) worked fine.
    private val sendExecutor = Executors.newSingleThreadExecutor { r ->
        Thread(r, "textbridge-send").apply { isDaemon = true }
    }

    fun stop() {
        stopped = true
        sendExecutor.shutdownNow()
        try { socket?.close() } catch (_: Exception) {}
    }

    fun connect() {
        thread(isDaemon = true) {
            var order = hosts
            while (!stopped) {
                var connectedHost: String? = null
                for (host in order) {
                    if (stopped) break
                    try {
                        if (tryHost(host)) { connectedHost = host; break }
                    } catch (_: Exception) {
                        open = false
                    }
                    try { socket?.close() } catch (_: Exception) {}
                }
                if (connectedHost == null) {
                    onState(false)
                    Thread.sleep(1500) // none answered; retry all
                } else {
                    // Next reconnect starts from the address that worked.
                    order = listOf(connectedHost) + hosts.filter { it != connectedHost }
                    Thread.sleep(1500)
                }
            }
        }
    }

    /** Connects, handshakes and waits for the auth verdict. True if paired. */
    private fun tryHost(host: String): Boolean {
        val s = socketFactory()
        socket = s
        s.connect(InetSocketAddress(host, port), 2500)
        val inp = BufferedInputStream(s.getInputStream())
        out = s.getOutputStream()
        val key = Base64.getEncoder().encodeToString(ByteArray(16).also { Random().nextBytes(it) })
        val req = "GET /ws HTTP/1.1\r\nHost: $host:$port\r\nUpgrade: websocket\r\n" +
            "Connection: Upgrade\r\nSec-WebSocket-Key: $key\r\nSec-WebSocket-Version: 13\r\n\r\n"
        out!!.write(req.toByteArray()); out!!.flush()
        val head = StringBuilder()
        s.soTimeout = 3000
        while (!head.endsWith("\r\n\r\n")) {
            val b = inp.read(); if (b < 0) throw IOException("closed")
            head.append(b.toChar())
            if (head.length > 8192) throw IOException("bad handshake")
        }
        if (!head.contains("101")) throw IOException("handshake: $head")
        // Direct write: tryHost already runs on the background connect
        // thread, and the auth verdict is read right after, so the hello
        // must go out synchronously, not via the send queue.
        sendFrame(1, JSONObject().put("type", "hello").put("code", code)
            .toString().toByteArray(Charsets.UTF_8))
        // First frame must be the auth verdict; a wrong code or a
        // non-TextBridge service on this address means: try the next host.
        val first = readFrame(inp) ?: return false
        val m = JSONObject(first)
        if (m.optString("type") != "auth" || !m.optBoolean("ok")) {
            onMsg(first) // let the UI show "wrong code" if that is the case
            return false
        }
        s.soTimeout = 0
        open = true; onState(true); onHost(host)
        onMsg(first)
        readLoop(inp)
        open = false; onState(false)
        return true
    }

    /** Reads one frame; returns its text payload, or null on close. */
    private fun readFrame(inp: InputStream): String? {
        while (true) {
            val b0 = inp.read(); if (b0 < 0) return null
            val b1 = inp.read(); if (b1 < 0) return null
            val opcode = b0 and 0x0F
            var len = (b1 and 0x7F).toLong()
            if (len == 126L) len = ((inp.read() shl 8) or inp.read()).toLong()
            else if (len == 127L) { len = 0; repeat(8) { len = (len shl 8) or inp.read().toLong() } }
            val masked = (b1 and 0x80) != 0
            val mask = if (masked) ByteArray(4) { inp.read().toByte() } else null
            val payload = ByteArray(len.toInt())
            var read = 0
            while (read < payload.size) {
                val n = inp.read(payload, read, payload.size - read)
                if (n < 0) return null
                read += n
            }
            if (mask != null) for (i in payload.indices) payload[i] = (payload[i].toInt() xor mask[i % 4].toInt()).toByte()
            when (opcode) {
                1 -> return String(payload, Charsets.UTF_8)
                8 -> return null
                9 -> sendFrame(0xA, payload) // pong, keep reading
            }
        }
    }

    private fun readLoop(inp: InputStream) {
        while (!stopped) {
            val msg = readFrame(inp) ?: return
            onMsg(msg)
        }
    }

    /**
     * Queue a text message for sending on the background send thread.
     * Safe to call from the Android UI thread; order is preserved.
     */
    fun sendRaw(text: String) {
        if (stopped) return
        try {
            sendExecutor.execute {
                if (!stopped) sendFrame(1, text.toByteArray(Charsets.UTF_8))
            }
        } catch (_: Exception) { /* executor shut down by stop() */ }
    }

    private fun sendFrame(opcode: Int, payload: ByteArray) {
        synchronized(sendLock) {
            val o = out ?: return
            val mask = ByteArray(4).also { Random().nextBytes(it) }
            val head = ByteArrayOutputStream()
            head.write(0x80 or opcode)
            when {
                payload.size < 126 -> head.write(0x80 or payload.size)
                payload.size < 65536 -> { head.write(0x80 or 126); head.write(payload.size shr 8); head.write(payload.size) }
                else -> { head.write(0x80 or 127); for (i in 7 downTo 0) head.write((payload.size.toLong() shr (i * 8)).toInt()) }
            }
            head.write(mask)
            val masked = ByteArray(payload.size) { (payload[it].toInt() xor mask[it % 4].toInt()).toByte() }
            try {
                o.write(head.toByteArray()); o.write(masked); o.flush()
            } catch (_: Exception) {
                // Dead connection: close so the read loop ends and the
                // reconnect loop kicks in, instead of silently dropping.
                open = false
                try { socket?.close() } catch (_: Exception) {}
            }
        }
    }
}

