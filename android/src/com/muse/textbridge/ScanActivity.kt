package com.muse.textbridge

import android.app.Activity
import android.content.Context
import android.content.Intent
import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import android.hardware.Camera
import android.os.Bundle
import android.view.Gravity
import android.view.SurfaceHolder
import android.view.SurfaceView
import android.widget.Button
import android.widget.FrameLayout
import android.widget.TextView
import com.google.zxing.BarcodeFormat
import com.google.zxing.BinaryBitmap
import com.google.zxing.DecodeHintType
import com.google.zxing.MultiFormatReader
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.common.HybridBinarizer
import java.util.EnumMap

/**
 * In-app QR scanner: opens the back camera, decodes frames with ZXing
 * (Apache-2.0, core jar fetched by build.sh) and returns the scanned
 * ymbridge://pair URI (legacy textbridge://pair also accepted) to
 * MainActivity, which connects automatically.
 * Uses the classic Camera API on purpose: no CameraX/ML Kit dependency
 * weight, works offline on every Android version the app supports.
 * QR codes decode at any rotation, so frames are fed to ZXing as-is.
 */
@Suppress("DEPRECATION")
class ScanActivity : Activity(), SurfaceHolder.Callback, Camera.PreviewCallback {
    private var camera: Camera? = null
    private lateinit var surface: SurfaceView
    private var done = false
    private val reader = MultiFormatReader().apply {
        setHints(EnumMap<DecodeHintType, Any>(DecodeHintType::class.java).apply {
            put(DecodeHintType.POSSIBLE_FORMATS, listOf(BarcodeFormat.QR_CODE))
            put(DecodeHintType.TRY_HARDER, true)
        })
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val s = stringsFor(
            getSharedPreferences("tb", Context.MODE_PRIVATE).getString("lang", "ar") ?: "ar")
        val root = FrameLayout(this).apply { setBackgroundColor(Color.BLACK) }
        surface = SurfaceView(this)
        surface.holder.addCallback(this)
        root.addView(surface, FrameLayout.LayoutParams(
            FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT))
        root.addView(TextView(this).apply {
            text = s.scanHint
            textSize = 18f; setTextColor(Color.WHITE); gravity = Gravity.CENTER
            background = GradientDrawable().apply {
                shape = GradientDrawable.RECTANGLE
                cornerRadius = 36f
                setColor(Color.argb(140, 0, 0, 0))
            }
            setPadding(36, 24, 36, 24)
        }, FrameLayout.LayoutParams(
            FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.WRAP_CONTENT,
            Gravity.TOP))
        root.addView(Button(this).apply {
            text = s.cancel; setTextColor(Color.WHITE)
            background = GradientDrawable().apply {
                shape = GradientDrawable.RECTANGLE
                cornerRadius = 999f
                setColor(Color.parseColor("#2A3040"))
            }
            setPadding(64, 28, 64, 28)
            setOnClickListener { finish() }
        }, FrameLayout.LayoutParams(
            FrameLayout.LayoutParams.WRAP_CONTENT, FrameLayout.LayoutParams.WRAP_CONTENT,
            Gravity.BOTTOM or Gravity.CENTER_HORIZONTAL).apply { bottomMargin = 48 })
        setContentView(root)
    }

    override fun surfaceCreated(holder: SurfaceHolder) {
        try {
            val cam = Camera.open()
            camera = cam
            cam.setDisplayOrientation(90) // portrait preview; QR decodes rotated anyway
            val params = cam.parameters
            val sizes = params.supportedPreviewSizes
            val best = sizes.filter { it.width in 640..1920 }
                .minByOrNull { kotlin.math.abs(it.width - 1280) } ?: sizes.first()
            params.setPreviewSize(best.width, best.height)
            val focusModes = params.supportedFocusModes
            if (focusModes.contains(Camera.Parameters.FOCUS_MODE_CONTINUOUS_PICTURE)) {
                params.focusMode = Camera.Parameters.FOCUS_MODE_CONTINUOUS_PICTURE
            } else if (focusModes.contains(Camera.Parameters.FOCUS_MODE_AUTO)) {
                params.focusMode = Camera.Parameters.FOCUS_MODE_AUTO
            }
            cam.parameters = params
            cam.setPreviewDisplay(holder)
            cam.setPreviewCallback(this)
            cam.startPreview()
        } catch (e: Exception) {
            setResult(RESULT_CANCELED, Intent().putExtra("error", e.message))
            finish()
        }
    }

    override fun onPreviewFrame(data: ByteArray, cam: Camera) {
        if (done) return
        val size = cam.parameters.previewSize
        try {
            // NV21: first width*height bytes are luminance — exactly what ZXing wants.
            val source = PlanarYUVLuminanceSource(
                data, size.width, size.height, 0, 0, size.width, size.height, false)
            val result = reader.decodeWithState(BinaryBitmap(HybridBinarizer(source)))
            val text = result.text ?: return
            if (text.startsWith("ymbridge://") || text.startsWith("textbridge://")) {
                done = true
                setResult(RESULT_OK, Intent().putExtra("pair_uri", text))
                finish()
            }
        } catch (_: Exception) {
            // No QR in this frame — keep scanning.
        } finally {
            reader.reset()
        }
    }

    override fun surfaceChanged(holder: SurfaceHolder, format: Int, w: Int, h: Int) {}

    override fun surfaceDestroyed(holder: SurfaceHolder) { releaseCamera() }

    override fun onPause() {
        super.onPause()
        releaseCamera()
    }

    private fun releaseCamera() {
        try {
            camera?.setPreviewCallback(null)
            camera?.stopPreview()
            camera?.release()
        } catch (_: Exception) {}
        camera = null
    }
}
