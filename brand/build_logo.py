"""Builds the Tthoron AI logo files from the splash design (Stacked lockup).

Run:  python -I brand/build_logo.py   (needs fontTools)

Writes brand/logo/*.svg (the masters) and the Kotlin geometry the Android app draws from
(android/core/designsystem/.../brand/BrandGeometry.kt). The wordmark is outlined from
Space Grotesk Bold, so neither the app nor the web needs the font.
"""
from pathlib import Path

from fontTools.pens.svgPathPen import SVGPathPen
from fontTools.pens.transformPen import TransformPen
from fontTools.ttLib import TTFont
import io

import uharfbuzz as hb
from fontTools.varLib.instancer import instantiateVariableFont

ROOT = Path(__file__).resolve().parent
REPO = ROOT.parent

ACCENT = "#FFB020"
INK = "#F4F2EC"
NIGHT = "#0D1117"
DISC = "#1A1F2B"

# Four-point spark, 120 grid (design: viewBox 0 0 120 120, spans 22..98).
SPARK = "M60 22 C63 48 72 57 98 60 C72 63 63 72 60 98 C57 72 48 63 22 60 C48 57 57 48 60 22 Z"

font = instantiateVariableFont(TTFont(ROOT / "fonts" / "SpaceGrotesk-Variable.ttf"), {"wght": 700})
glyphs = font.getGlyphSet()
cmap = font.getBestCmap()
hhea = font["hhea"]
EM = font["head"].unitsPerEm  # 1000
_buf = io.BytesIO()
font.save(_buf)
HB_FONT = hb.Font(hb.Face(_buf.getvalue()))


def r(v):
    return f"{v:.2f}".rstrip("0").rstrip(".")


def text_path(text, x, baseline, scale, tracking):
    """Outlines text the way the browser lays it out (HarfBuzz kerning, CSS letter-spacing
    after every glyph, no ligatures); y down, baseline at `baseline`. Returns (path, x after)."""
    buf = hb.Buffer()
    buf.add_str(text)
    buf.guess_segment_properties()
    hb.shape(HB_FONT, buf, {"liga": False, "clig": False})
    names = font.getGlyphOrder()
    out = []
    for info, pos in zip(buf.glyph_infos, buf.glyph_positions):
        pen = SVGPathPen(glyphs, ntos=r)
        gx = x + pos.x_offset * scale
        glyphs[names[info.codepoint]].draw(TransformPen(pen, (scale, 0, 0, -scale, gx, baseline - pos.y_offset * scale)))
        out.append(pen.getCommands())
        x += (pos.x_advance + tracking * EM) * scale
    return " ".join(out), x


# --- Wordmark, in h1 em units * 1000 (font-size 46px in the design), baseline at y = 0. ---
TRACK = -0.05
tth, x = text_path("tth", 0, 0, 1, TRACK)
x += 0.02 * EM
spark_size = 0.56 * EM
spark_x, spark_bottom = x, 0.01 * EM  # vertical-align: -0.01em
spark = (spark_x, spark_bottom - spark_size, spark_size)
x += spark_size + 0.02 * EM
ron, x = text_path("ron", x, 0, 1, TRACK)

B = 0.6  # badge font-size 0.6em
x += 0.18 * EM * B  # margin-left is in the badge's em
badge_x = x
pad_l, pad_t, pad_b = 0.28 * EM * B, 0.08 * EM * B, 0.14 * EM * B
badge_base = -0.22 * EM * B  # vertical-align: 0.22em (of the badge's font size)
asc, desc = hhea.ascent, -hhea.descent  # content area with line-height 1
half = (EM - (asc + desc)) / 2
line_top = badge_base - (half + asc) * B
ai, ai_end = text_path("ai", badge_x + pad_l, badge_base, B, -0.02)
badge_w = (ai_end - badge_x) + pad_l
badge_y = line_top - pad_t
badge_h = EM * B + pad_t + pad_b
badge_r = 0.24 * EM * B
total_w = badge_x + badge_w

top = min(spark[1], badge_y, -asc * 0.75)
# Tight box: measure the outlines.
from fontTools.pens.boundsPen import BoundsPen  # noqa: E402

bp = BoundsPen(glyphs)
for ch in "tthron":
    glyphs[cmap[ord(ch)]].draw(bp)
ink_top = -bp.bounds[3]
ink_bottom = -bp.bounds[1]
y0 = min(ink_top, spark[1], badge_y)
y1 = max(ink_bottom, spark[1] + spark[2], badge_y + badge_h)
W, H = total_w, y1 - y0


def spark_in(box_x, box_y, size):
    s = size / 76
    return f'<path fill="{ACCENT}" transform="translate({r(box_x)} {r(box_y)}) scale({s:.6f}) translate(-22 -22)" d="{SPARK}"/>'


def wordmark_svg(ink):
    return (
        f'<g transform="translate(0 {r(-y0)})">'
        f'<path fill="{ink}" d="{tth} {ron}"/>'
        f"{spark_in(*spark)}"
        f'<rect fill="{ACCENT}" x="{r(badge_x)}" y="{r(badge_y)}" width="{r(badge_w)}" height="{r(badge_h)}" rx="{r(badge_r)}"/>'
        f'<path fill="{NIGHT}" d="{ai}"/></g>'
    )


def mark_svg():
    return (
        f'<circle cx="60" cy="60" r="54" fill="{DISC}"/>'
        f'<path fill="{ACCENT}" transform="translate(60 60) scale(1.15) translate(-60 -60)" d="{SPARK}"/>'
    )


def svg(w, h, body, bg=None):
    rect = f'<rect width="100%" height="100%" fill="{bg}"/>' if bg else ""
    return f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {r(w)} {r(h)}" width="{r(w)}" height="{r(h)}">{rect}{body}</svg>\n'


out = ROOT / "logo"
out.mkdir(exist_ok=True)
(out / "mark.svg").write_text(svg(120, 120, mark_svg()), encoding="utf-8")
(out / "wordmark-light.svg").write_text(svg(W, H, wordmark_svg(INK)), encoding="utf-8")
(out / "wordmark-dark.svg").write_text(svg(W, H, wordmark_svg(NIGHT)), encoding="utf-8")
# Stacked lockup: 150px mark, 40px gap, 46px wordmark (design units, px).
k = 46 / EM
lw = max(150, W * k)
lockup = (
    f'<g transform="translate({r((lw - 150) / 2)} 0) scale(1.25)">{mark_svg()}</g>'
    f'<g transform="translate({r((lw - W * k) / 2)} 190) scale({k:.6f})">{wordmark_svg(INK)}</g>'
)
(out / "lockup-stacked.svg").write_text(svg(lw, 190 + H * k, lockup, NIGHT), encoding="utf-8")

# --- Kotlin geometry for Compose (wordmark units: px at font-size 1000, origin top-left). ---
kt = REPO / "android/core/designsystem/src/main/kotlin/ai/tthoron/core/designsystem/brand/BrandGeometry.kt"
kt.parent.mkdir(parents=True, exist_ok=True)
sx, sy, ss = spark[0], spark[1] - y0, spark[2]


kt.write_text(
    f"""// Generated by brand/build_logo.py from the splash design. Do not edit by hand.
package ai.tthoron.core.designsystem.brand

internal object BrandGeometry {{
    /** Four-point spark on a 120 grid; it spans 22..98 on both axes. */
    const val SPARK = "{SPARK}"

    /** Wordmark box, in font units (font size 1000). Draw at height * fontPx / 1000. */
    const val WORD_W = {r(W)}f
    const val WORD_H = {r(H)}f
    /** Baseline offset: add to the y of LETTERS and BADGE_TEXT (they are on a baseline at 0). */
    const val TEXT_DY = {r(-y0)}f
    const val LETTERS = "{tth + " " + ron}"
    const val SPARK_X = {r(sx)}f
    const val SPARK_Y = {r(sy)}f
    const val SPARK_SIZE = {r(ss)}f
    const val BADGE_X = {r(badge_x)}f
    const val BADGE_Y = {r(badge_y - y0)}f
    const val BADGE_W = {r(badge_w)}f
    const val BADGE_H = {r(badge_h)}f
    const val BADGE_R = {r(badge_r)}f
    const val BADGE_TEXT = "{ai}"
}}
""",
    encoding="utf-8",
)
print(f"wordmark {r(W)} x {r(H)} units; {r(W * k)} x {r(H * k)} px at 46px")
