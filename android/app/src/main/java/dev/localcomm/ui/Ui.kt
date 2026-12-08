package dev.localcomm.ui

import android.content.Context
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.view.View
import android.widget.Button
import android.widget.TextView

/** Small styling helpers for the programmatic UI. */
object Ui {
    val BG = Color.parseColor("#0E0F13")
    val CARD = Color.parseColor("#171A21")
    val CARD_ALT = Color.parseColor("#1F232C")
    val TEXT = Color.parseColor("#F2F4F8")
    val MUTED = Color.parseColor("#8A91A3")
    val ACCENT = Color.parseColor("#FF7A45")
    val GREEN = Color.parseColor("#43D17A")
    val RED = Color.parseColor("#FF5C5C")

    fun dp(context: Context, value: Int): Int =
        (value * context.resources.displayMetrics.density).toInt()

    fun rounded(
        context: Context,
        color: Int,
        radiusDp: Int = 20,
        strokeDp: Int = 0,
        strokeColor: Int = 0,
    ): GradientDrawable = GradientDrawable().apply {
        shape = GradientDrawable.RECTANGLE
        setColor(color)
        cornerRadius = dp(context, radiusDp).toFloat()
        if (strokeDp > 0) setStroke(dp(context, strokeDp), strokeColor)
    }

    fun circle(context: Context, color: Int, sizeDp: Int = 10): GradientDrawable =
        GradientDrawable().apply {
            shape = GradientDrawable.OVAL
            setColor(color)
            setSize(dp(context, sizeDp), dp(context, sizeDp))
        }

    fun label(
        context: Context,
        text: String,
        sizeSp: Float,
        color: Int = TEXT,
        bold: Boolean = false,
    ): TextView = TextView(context).apply {
        this.text = text
        textSize = sizeSp
        setTextColor(color)
        if (bold) typeface = Typeface.create(Typeface.DEFAULT, Typeface.BOLD)
        includeFontPadding = false
    }

    fun button(context: Context, text: String, primary: Boolean = false): Button =
        Button(context).apply {
            this.text = text
            isAllCaps = false
            textSize = 15f
            stateListAnimator = null
            minHeight = dp(context, 48)
            setPadding(dp(context, 18), dp(context, 12), dp(context, 18), dp(context, 12))
            if (primary) {
                background = rounded(context, ACCENT, 16)
                setTextColor(Color.parseColor("#12141A"))
            } else {
                background = rounded(context, CARD_ALT, 16, 1, Color.parseColor("#2A2F3A"))
                setTextColor(TEXT)
            }
        }

    fun card(context: Context): android.widget.LinearLayout =
        android.widget.LinearLayout(context).apply {
            orientation = android.widget.LinearLayout.VERTICAL
            background = rounded(context, CARD, 22)
            setPadding(dp(context, 20), dp(context, 18), dp(context, 20), dp(context, 18))
        }

    fun spacing(context: Context, heightDp: Int): View =
        View(context).apply { layoutParams = android.widget.LinearLayout.LayoutParams(1, dp(context, heightDp)) }
}
