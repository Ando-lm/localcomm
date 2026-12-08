package dev.localcomm.ui

import android.content.Context
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.view.View

/**
 * Minimal pill shaped switch. The framework Switch renders poorly when the
 * track is tinted on a dark theme, so this draws exactly what we need.
 */
class PillSwitch(context: Context) : View(context) {

    var checked: Boolean = false
        set(value) {
            if (field == value) return
            field = value
            invalidate()
        }

    var onCheckedChange: ((Boolean) -> Unit)? = null

    private val paint = Paint(Paint.ANTI_ALIAS_FLAG)
    private val trackOn = Color.parseColor("#FF7A45")
    private val trackOff = Color.parseColor("#2A2F3A")
    private val thumbOn = Color.parseColor("#12141A")
    private val thumbOff = Color.parseColor("#8A91A3")

    init {
        isClickable = true
        isFocusable = true
        setOnClickListener {
            checked = !checked
            onCheckedChange?.invoke(checked)
        }
    }

    override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
        val density = resources.displayMetrics.density
        val width = (54 * density).toInt()
        val height = (30 * density).toInt()
        setMeasuredDimension(
            resolveSize(width, widthMeasureSpec),
            resolveSize(height, heightMeasureSpec),
        )
    }

    override fun onDraw(canvas: Canvas) {
        val w = width.toFloat()
        val h = height.toFloat()
        val radius = h / 2f

        paint.color = if (checked) trackOn else trackOff
        canvas.drawRoundRect(0f, 0f, w, h, radius, radius, paint)

        val margin = h * 0.16f
        val diameter = h - margin * 2
        val centerX = if (checked) w - margin - diameter / 2 else margin + diameter / 2
        paint.color = if (checked) thumbOn else thumbOff
        canvas.drawCircle(centerX, h / 2, diameter / 2, paint)
    }

    override fun setEnabled(enabled: Boolean) {
        super.setEnabled(enabled)
        alpha = if (enabled) 1f else 0.5f
    }
}
