#!/usr/bin/env python3
"""Render the GoSpot brand assets.

    python3 docs/brand/render.py OUT_DIR

writes into OUT_DIR:

    icon.svg, icon.png           the square app icon (512 x 512)
    logo.svg, logo-dark.svg      icon + wordmark for light / dark backgrounds
    social-<repo>.png            1280 x 640 GitHub social preview per repository

Text is converted to outlines (Noto Sans Bold/Regular through cairo), so the
SVGs need no fonts. Needs python3-cairo, the Noto Sans font and rsvg-convert
(librsvg2-bin). The files committed in docs/brand/ and in each repository's
.github/social-preview.png were made with this script.
"""
import math
import os
import subprocess
import sys

import cairo

FAMILY = "Noto Sans"

NAVY_DEEP = "#071a30"
BLUE = "#0f4c81"
TEAL = "#12a39a"
AMBER = "#ffb020"
INK_LIGHT = "#0b2a4a"  # wordmark on light backgrounds
INK_DARK = "#eef5fb"  # wordmark on dark backgrounds

SOCIAL = {
    "gospot-radio": dict(
        lines=[
            "Digital-voice hotspot dashboard and radio stack",
            "for the Raspberry Pi. Pi-Star compatible, no PHP.",
        ],
        chips=["Go + Svelte", "armhf", "Bookworm · Trixie", "OS image"],
    ),
    "gospot-repo": dict(
        lines=[
            "Signed apt repository for the gospot and",
            "gospot-radio packages, served from GitHub Pages.",
        ],
        chips=["apt", "signed", "snapshots", "Bookworm · Trixie"],
    ),
    "gospot-hostfiles": dict(
        lines=[
            "Host files and ID databases for GoSpot hotspots,",
            "rebuilt from primary sources every 6 hours.",
        ],
        chips=["DMR", "D-Star", "YSF", "P25", "NXDN", "M17"],
    ),
}


def fmt(v):
    s = f"{v:.2f}".rstrip("0").rstrip(".")
    return "0" if s in ("-0", "") else s


def text_outline(text, size, x, y, bold=True):
    """Return (SVG path data, advance width) of text with its baseline at y."""
    ctx = cairo.Context(cairo.RecordingSurface(cairo.CONTENT_ALPHA, None))
    ctx.select_font_face(
        FAMILY,
        cairo.FONT_SLANT_NORMAL,
        cairo.FONT_WEIGHT_BOLD if bold else cairo.FONT_WEIGHT_NORMAL,
    )
    ctx.set_font_size(size)
    ctx.move_to(x, y)
    ctx.text_path(text)
    width = ctx.text_extents(text).x_advance
    d = []
    for kind, pts in ctx.copy_path():
        if kind == cairo.PATH_MOVE_TO:
            d.append(f"M{fmt(pts[0])} {fmt(pts[1])}")
        elif kind == cairo.PATH_LINE_TO:
            d.append(f"L{fmt(pts[0])} {fmt(pts[1])}")
        elif kind == cairo.PATH_CURVE_TO:
            d.append("C" + " ".join(fmt(p) for p in pts))
        elif kind == cairo.PATH_CLOSE_PATH:
            d.append("Z")
    return "".join(d), width


def arc(cx, cy, r, a0, a1):
    """SVG arc from angle a0 to a1 in degrees, clockwise on screen."""
    x0 = cx + r * math.cos(math.radians(a0))
    y0 = cy + r * math.sin(math.radians(a0))
    x1 = cx + r * math.cos(math.radians(a1))
    y1 = cy + r * math.sin(math.radians(a1))
    return f"M{fmt(x0)} {fmt(y0)}A{fmt(r)} {fmt(r)} 0 0 1 {fmt(x1)} {fmt(y1)}"


def icon_body(gid):
    """The icon on a 512 x 512 canvas: a hotspot with an antenna and waves."""
    defs = (
        f'<linearGradient id="{gid}-bg" x1="0" y1="0" x2="1" y2="1">'
        f'<stop offset="0" stop-color="{BLUE}"/>'
        f'<stop offset="1" stop-color="{TEAL}"/>'
        "</linearGradient>"
    )
    cx, cy = 256, 186
    waves = "".join(
        f'<path d="{arc(cx, cy, r, -48, 48)}{arc(cx, cy, r, 132, 228)}" opacity="{op}"/>'
        for r, op in ((80, "1"), (136, "0.72"))
    )
    body = (
        f'<rect width="512" height="512" rx="112" fill="url(#{gid}-bg)"/>'
        '<g fill="none" stroke="#ffffff" stroke-width="26" stroke-linecap="round">'
        f"{waves}</g>"
        '<rect x="243" y="186" width="26" height="170" rx="13" fill="#ffffff"/>'
        '<rect x="160" y="338" width="192" height="98" rx="26" fill="#ffffff"/>'
        f'<circle cx="204" cy="387" r="13" fill="{AMBER}"/>'
        f'<rect x="236" y="378" width="76" height="18" rx="9" fill="{BLUE}" opacity="0.35"/>'
        f'<circle cx="{cx}" cy="{cy}" r="30" fill="{AMBER}"/>'
        f'<circle cx="{cx}" cy="{cy}" r="30" fill="none" stroke="#ffffff" stroke-width="8"/>'
    )
    return defs, body


def svg(w, h, defs, body, title):
    return (
        f'<svg xmlns="http://www.w3.org/2000/svg" width="{fmt(w)}" height="{fmt(h)}" '
        f'viewBox="0 0 {fmt(w)} {fmt(h)}" role="img" aria-label="{title}">'
        f"<title>{title}</title><defs>{defs}</defs>{body}</svg>\n"
    )


def icon():
    defs, body = icon_body("gs")
    return svg(512, 512, defs, body, "GoSpot")


def logo(ink):
    defs, body = icon_body("gs")
    gap = 70
    word, width = text_outline("GoSpot", 300, 512 + gap, 364)
    body += f'<path d="{word}" fill="{ink}"/>'
    return svg(math.ceil(512 + gap + width + 20), 512, defs, body, "GoSpot")


def social(name, lines, chips):
    W, H = 1280, 640
    idefs, ibody = icon_body("si")
    defs = (
        '<linearGradient id="bg" x1="0" y1="0" x2="1" y2="1">'
        f'<stop offset="0" stop-color="{NAVY_DEEP}"/><stop offset="1" stop-color="{BLUE}"/>'
        "</linearGradient>" + idefs
    )
    body = f'<rect width="{W}" height="{H}" fill="url(#bg)"/>'
    body += "".join(
        f'<circle cx="{W}" cy="{H}" r="{r}" fill="none" stroke="#ffffff" '
        f'stroke-opacity="{op}" stroke-width="2"/>'
        for r, op in ((260, 0.10), (380, 0.08), (500, 0.06), (620, 0.045), (740, 0.03))
    )
    isz = 288
    ix, iy = 96, (H - isz) // 2 - 10
    body += f'<g transform="translate({ix} {iy}) scale({fmt(isz / 512)})">{ibody}</g>'
    body += (
        f'<rect x="{ix}" y="{iy}" width="{isz}" height="{isz}" rx="{fmt(112 * isz / 512)}" '
        'fill="none" stroke="#ffffff" stroke-opacity="0.18" stroke-width="2"/>'
    )
    tx = ix + isz + 72
    maxw = W - tx - 64

    def fit(text, size, bold):
        _, w = text_outline(text, size, 0, 0, bold)
        return size if w <= maxw else size * maxw / w

    title, _ = text_outline(name, fit(name, 84, True), tx, 258)
    body += f'<path d="{title}" fill="#ffffff"/>'
    y = 322
    size = min(fit(ln, 32, False) for ln in lines)
    for ln in lines:
        p, _ = text_outline(ln, size, tx, y, bold=False)
        body += f'<path d="{p}" fill="#d5e6f3"/>'
        y += 46
    x, cy = tx, y + 22
    for chip in chips:
        p, w = text_outline(chip, 22, x + 18, cy + 31)
        body += (
            f'<rect x="{fmt(x)}" y="{cy}" width="{fmt(w + 36)}" height="46" rx="23" '
            f'fill="#ffffff" fill-opacity="0.10" stroke="{TEAL}" stroke-opacity="0.85" '
            f'stroke-width="2"/><path d="{p}" fill="#ffffff"/>'
        )
        x += w + 50
    foot, _ = text_outline(
        f"GoSpot family  ·  github.com/shaposhnikoff/{name}", 24, 96, H - 52, bold=False
    )
    body += f'<path d="{foot}" fill="#9fbfd6" fill-opacity="0.9"/>'
    body += f'<rect x="96" y="{H - 40}" width="96" height="5" rx="2.5" fill="{TEAL}"/>'
    return svg(W, H, defs, body, f"{name} social preview")


def write(path, data):
    with open(path, "w", encoding="utf-8") as fh:
        fh.write(data)
    print(path)


def png(src, dst):
    subprocess.run(["rsvg-convert", src, "-o", dst], check=True)
    print(dst)


def main():
    if len(sys.argv) != 2:
        sys.exit(f"usage: {sys.argv[0]} OUT_DIR")
    out = sys.argv[1]
    os.makedirs(out, exist_ok=True)
    write(f"{out}/icon.svg", icon())
    png(f"{out}/icon.svg", f"{out}/icon.png")
    write(f"{out}/logo.svg", logo(INK_LIGHT))
    write(f"{out}/logo-dark.svg", logo(INK_DARK))
    for name, spec in SOCIAL.items():
        src = f"{out}/social-{name}.svg"
        write(src, social(name, **spec))
        png(src, f"{out}/social-{name}.png")
        os.remove(src)


if __name__ == "__main__":
    main()
