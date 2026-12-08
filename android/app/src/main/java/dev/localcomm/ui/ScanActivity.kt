package dev.localcomm.ui

import android.Manifest
import android.app.Activity
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Color
import android.graphics.ImageFormat
import android.graphics.Matrix
import android.hardware.camera2.CameraCaptureSession
import android.hardware.camera2.CameraCharacteristics
import android.hardware.camera2.CameraDevice
import android.hardware.camera2.CameraManager
import android.media.ImageReader
import android.os.Bundle
import android.os.Handler
import android.os.HandlerThread
import android.util.Size
import android.view.Gravity
import android.view.Surface
import android.view.TextureView
import android.widget.Button
import android.widget.FrameLayout
import android.widget.TextView
import android.widget.Toast
import com.google.zxing.BarcodeFormat
import com.google.zxing.BinaryBitmap
import com.google.zxing.DecodeHintType
import com.google.zxing.NotFoundException
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.common.HybridBinarizer
import com.google.zxing.qrcode.QRCodeReader
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.math.max

/** Camera preview that decodes the pairing QR code shown by the panel. */
class ScanActivity : Activity() {

    private lateinit var textureView: TextureView
    private lateinit var hint: TextView

    private var camera: CameraDevice? = null
    private var session: CameraCaptureSession? = null
    private var reader: ImageReader? = null
    private var thread: HandlerThread? = null
    private var handler: Handler? = null
    private var previewSize = Size(1280, 720)
    private var sensorOrientation = 90

    private val finished = AtomicBoolean(false)
    private val qrReader = QRCodeReader()
    private val hints = mapOf(
        DecodeHintType.POSSIBLE_FORMATS to listOf(BarcodeFormat.QR_CODE),
        DecodeHintType.TRY_HARDER to true,
    )

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (checkSelfPermission(Manifest.permission.CAMERA) != PackageManager.PERMISSION_GRANTED) {
            requestPermissions(arrayOf(Manifest.permission.CAMERA), REQ_CAMERA)
        } else {
            showScanner()
        }
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>, grantResults: IntArray) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        if (grantResults.firstOrNull() == PackageManager.PERMISSION_GRANTED) {
            showScanner()
        } else {
            Toast.makeText(this, "Serve il permesso fotocamera per leggere il QR.", Toast.LENGTH_LONG).show()
            finish()
        }
    }

    private fun showScanner() {
        val root = FrameLayout(this).apply { setBackgroundColor(Color.BLACK) }
        textureView = TextureView(this)
        root.addView(textureView, FrameLayout.LayoutParams(MATCH, MATCH))

        hint = TextView(this).apply {
            text = "Inquadra il QR mostrato nel pannello del PC"
            setTextColor(Color.WHITE)
            textSize = 15f
            setShadowLayer(6f, 0f, 1f, Color.BLACK)
            gravity = Gravity.CENTER
        }
        root.addView(
            hint,
            FrameLayout.LayoutParams(WRAP, WRAP, Gravity.TOP or Gravity.CENTER_HORIZONTAL).apply {
                topMargin = Ui.dp(this@ScanActivity, 48)
            },
        )

        val cancel = Button(this).apply {
            text = "Annulla"
            setOnClickListener { finish() }
        }
        root.addView(
            cancel,
            FrameLayout.LayoutParams(WRAP, WRAP, Gravity.BOTTOM or Gravity.CENTER_HORIZONTAL).apply {
                bottomMargin = Ui.dp(this@ScanActivity, 40)
            },
        )

        setContentView(root)
        textureView.surfaceTextureListener = object : TextureView.SurfaceTextureListener {
            override fun onSurfaceTextureAvailable(surface: android.graphics.SurfaceTexture, width: Int, height: Int) = openCamera()
            override fun onSurfaceTextureSizeChanged(surface: android.graphics.SurfaceTexture, width: Int, height: Int) = configureTransform()
            override fun onSurfaceTextureDestroyed(surface: android.graphics.SurfaceTexture) = true
            override fun onSurfaceTextureUpdated(surface: android.graphics.SurfaceTexture) = Unit
        }
    }

    private fun openCamera() {
        if (camera != null) return
        val manager = getSystemService(CAMERA_SERVICE) as CameraManager
        try {
            val id = manager.cameraIdList.firstOrNull { cameraId ->
                manager.getCameraCharacteristics(cameraId)
                    .get(CameraCharacteristics.LENS_FACING) == CameraCharacteristics.LENS_FACING_BACK
            } ?: manager.cameraIdList.firstOrNull() ?: run {
                hint.text = "Nessuna fotocamera disponibile"
                return
            }
            thread = HandlerThread("localcomm-scan").also { it.start() }
            handler = Handler(thread!!.looper)
            manager.openCamera(id, object : CameraDevice.StateCallback() {
                override fun onOpened(device: CameraDevice) {
                    camera = device
                    startSession(device, manager.getCameraCharacteristics(device.id))
                }

                override fun onDisconnected(device: CameraDevice) {
                    device.close()
                    camera = null
                }

                override fun onError(device: CameraDevice, error: Int) {
                    device.close()
                    camera = null
                    runOnUiThread { hint.text = "Fotocamera non disponibile ($error)" }
                }
            }, handler)
        } catch (t: Throwable) {
            hint.text = "Fotocamera non disponibile: ${t.message}"
        }
    }

    private fun startSession(device: CameraDevice, characteristics: CameraCharacteristics) {
        val map = characteristics.get(CameraCharacteristics.SCALER_STREAM_CONFIGURATION_MAP) ?: return
        previewSize = chooseSize(map.getOutputSizes(android.graphics.SurfaceTexture::class.java), 1280, 720)
        val analyzeSize = chooseSize(map.getOutputSizes(ImageFormat.YUV_420_888), 1280, 720)
        sensorOrientation = characteristics.get(CameraCharacteristics.SENSOR_ORIENTATION) ?: 90

        textureView.surfaceTexture?.setDefaultBufferSize(previewSize.width, previewSize.height)
        val surface: Surface = Surface(textureView.surfaceTexture)
        configureTransform()

        reader = ImageReader.newInstance(analyzeSize.width, analyzeSize.height, ImageFormat.YUV_420_888, 3).apply {
            setOnImageAvailableListener({ r -> onFrame(r.acquireLatestImage()) }, handler)
        }

        val surfaces = listOf(surface, reader!!.surface)
        device.createCaptureSession(surfaces, object : CameraCaptureSession.StateCallback() {
            override fun onConfigured(created: CameraCaptureSession) {
                session = created
                val request = device.createCaptureRequest(CameraDevice.TEMPLATE_PREVIEW).apply {
                    addTarget(surface)
                    addTarget(reader!!.surface)
                    set(android.hardware.camera2.CaptureRequest.CONTROL_AF_MODE, android.hardware.camera2.CaptureRequest.CONTROL_AF_MODE_CONTINUOUS_PICTURE)
                    set(android.hardware.camera2.CaptureRequest.CONTROL_AE_MODE, android.hardware.camera2.CaptureRequest.CONTROL_AE_MODE_ON)
                }
                try {
                    created.setRepeatingRequest(request.build(), null, handler)
                } catch (t: Throwable) {
                    hint.text = "Anteprima non disponibile: ${t.message}"
                }
            }

            override fun onConfigureFailed(created: CameraCaptureSession) {
                hint.text = "Impossibile avviare la fotocamera"
            }
        }, handler)
    }

    private fun onFrame(image: android.media.Image?) {
        if (image == null || finished.get()) return
        try {
            val plane = image.planes[0]
            val width = image.width
            val height = image.height
            val rowStride = plane.rowStride
            val pixelStride = plane.pixelStride
            val data = ByteArray(width * height)
            val buffer = plane.buffer
            if (pixelStride == 1 && rowStride == width) {
                buffer.get(data)
            } else {
                for (row in 0 until height) {
                    buffer.position(row * rowStride)
                    buffer.get(data, row * width, width)
                }
            }
            val source = PlanarYUVLuminanceSource(data, width, height, 0, 0, width, height, false)
            val bitmap = BinaryBitmap(HybridBinarizer(source))
            val text = try {
                qrReader.decode(bitmap, hints).text
            } catch (_: NotFoundException) {
                null
            } catch (_: Throwable) {
                null
            }
            if (text != null && finished.compareAndSet(false, true)) {
                runOnUiThread {
                    setResult(RESULT_OK, Intent().putExtra(EXTRA_QR, text))
                    finish()
                }
            }
        } finally {
            image.close()
        }
    }

    /**
     * Rotates and crops the camera buffer so the preview is upright in the
     * current orientation (portrait and landscape), instead of being rotated
     * or stretched.
     */
    private fun configureTransform() {
        val viewW = textureView.width.toFloat()
        val viewH = textureView.height.toFloat()
        if (viewW <= 0f || viewH <= 0f || !textureView.isAvailable) return

        val display = windowManager.defaultDisplay
        val displayDegrees = when (display.rotation) {
            Surface.ROTATION_90 -> 90
            Surface.ROTATION_180 -> 180
            Surface.ROTATION_270 -> 270
            else -> 0
        }
        val relative = (sensorOrientation - displayDegrees + 360) % 360
        val bufW = previewSize.width.toFloat()
        val bufH = previewSize.height.toFloat()
        val rotatedW = if (relative % 180 == 90) bufH else bufW
        val rotatedH = if (relative % 180 == 90) bufW else bufH
        val scale = max(viewW / rotatedW, viewH / rotatedH)

        val matrix = Matrix()
        matrix.postTranslate(-bufW / 2f, -bufH / 2f)
        matrix.postRotate(relative.toFloat())
        matrix.postScale(scale, scale)
        matrix.postTranslate(viewW / 2f, viewH / 2f)
        textureView.setTransform(matrix)
    }

    private fun chooseSize(sizes: Array<Size>?, targetW: Int, targetH: Int): Size {
        if (sizes == null || sizes.isEmpty()) return Size(targetW, targetH)
        val target = targetW * targetH
        val below = sizes.filter { it.width * it.height <= target }.maxByOrNull { it.width * it.height }
        return below ?: sizes.minByOrNull { it.width * it.height } ?: Size(targetW, targetH)
    }

    override fun onPause() {
        closeCamera()
        super.onPause()
    }

    override fun onDestroy() {
        closeCamera()
        super.onDestroy()
    }

    private fun closeCamera() {
        session?.close()
        session = null
        camera?.close()
        camera = null
        reader?.close()
        reader = null
        thread?.quitSafely()
        thread = null
        handler = null
    }

    companion object {
        const val EXTRA_QR = "qr"
        private const val REQ_CAMERA = 41
        private const val MATCH = FrameLayout.LayoutParams.MATCH_PARENT
        private const val WRAP = FrameLayout.LayoutParams.WRAP_CONTENT
    }
}
