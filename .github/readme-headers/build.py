#!/usr/bin/env python3
"""Generate README header candidates from the real dot-matrix logo in static/brand/.

Usage: python3 .github/readme-headers/build.py
Writes header-01..10.svg and index.html (a gallery) next to this script.
"""
import base64
import re
from pathlib import Path

HERE = Path(__file__).resolve().parent
BRAND = HERE.parent.parent / "static" / "brand"

BG = "#0d0e10"
FG = "#e4e6e9"
MONO = "ui-monospace, SFMono-Regular, 'SF Mono', Menlo, Consolas, 'Liberation Mono', monospace"
SANS = "-apple-system, BlinkMacSystemFont, 'Segoe UI', Helvetica, Arial, sans-serif"
W, H = 1280, 320


def load_grid(name):
    s = (BRAND / name).read_text()
    on, off = [], []
    for cls, x, y in re.findall(r'class="(on|off)" cx="([\d.]+)" cy="([\d.]+)"', s):
        (on if cls == "on" else off).append((int(float(x)), int(float(y))))
    vb = [float(v) for v in re.search(r'viewBox="([^"]+)"', s).group(1).split()]
    return {"on": on, "off": off, "w": int(vb[2]), "h": int(vb[3])}


LOGO = load_grid("logo.svg")        # 51 x 9 : mark + wordmark
MARK = load_grid("logo-mark.svg")   # 8 x 8
WORD = load_grid("wordmark.svg")    # 40 x 8

# 5x7 dot font for taglines, matching the logo's dot language.
FONT = {
    "A": ".###.|#...#|#...#|#####|#...#|#...#|#...#",
    "B": "####.|#...#|#...#|####.|#...#|#...#|####.",
    "C": ".###.|#...#|#....|#....|#....|#...#|.###.",
    "D": "####.|#...#|#...#|#...#|#...#|#...#|####.",
    "E": "#####|#....|#....|####.|#....|#....|#####",
    "F": "#####|#....|#....|####.|#....|#....|#....",
    "G": ".###.|#...#|#....|#.###|#...#|#...#|.####",
    "H": "#...#|#...#|#...#|#####|#...#|#...#|#...#",
    "I": ".###.|..#..|..#..|..#..|..#..|..#..|.###.",
    "J": "..###|...#.|...#.|...#.|...#.|#..#.|.##..",
    "K": "#...#|#..#.|#.#..|##...|#.#..|#..#.|#...#",
    "L": "#....|#....|#....|#....|#....|#....|#####",
    "M": "#...#|##.##|#.#.#|#.#.#|#...#|#...#|#...#",
    "N": "#...#|#...#|##..#|#.#.#|#..##|#...#|#...#",
    "O": ".###.|#...#|#...#|#...#|#...#|#...#|.###.",
    "P": "####.|#...#|#...#|####.|#....|#....|#....",
    "Q": ".###.|#...#|#...#|#...#|#.#.#|#..#.|.##.#",
    "R": "####.|#...#|#...#|####.|#.#..|#..#.|#...#",
    "S": ".####|#....|#....|.###.|....#|....#|####.",
    "T": "#####|..#..|..#..|..#..|..#..|..#..|..#..",
    "U": "#...#|#...#|#...#|#...#|#...#|#...#|.###.",
    "V": "#...#|#...#|#...#|#...#|#...#|.#.#.|..#..",
    "W": "#...#|#...#|#...#|#.#.#|#.#.#|#.#.#|.#.#.",
    "X": "#...#|#...#|.#.#.|..#..|.#.#.|#...#|#...#",
    "Y": "#...#|#...#|.#.#.|..#..|..#..|..#..|..#..",
    "Z": "#####|....#|...#.|..#..|.#...|#....|#####",
    "0": ".###.|#...#|#..##|#.#.#|##..#|#...#|.###.",
    "1": "..#..|.##..|..#..|..#..|..#..|..#..|.###.",
    "2": ".###.|#...#|....#|...#.|..#..|.#...|#####",
    "3": "####.|....#|....#|.###.|....#|....#|####.",
    "4": "...#.|..##.|.#.#.|#..#.|#####|...#.|...#.",
    "5": "#####|#....|####.|....#|....#|#...#|.###.",
    "6": ".###.|#....|#....|####.|#...#|#...#|.###.",
    "7": "#####|....#|...#.|..#..|.#...|.#...|.#...",
    "8": ".###.|#...#|#...#|.###.|#...#|#...#|.###.",
    "9": ".###.|#...#|#...#|.####|....#|....#|.###.",
    ".": ".|.|.|.|.|.|#",
    "·": ".|.|.|#|.|.|.",
    "-": "...|...|...|###|...|...|...",
    " ": "..|..|..|..|..|..|..",
}


def text_cells(text):
    cells, x = [], 0
    for ch in text.upper():
        rows = FONT[ch].split("|")
        for y, row in enumerate(rows):
            for dx, c in enumerate(row):
                if c == "#":
                    cells.append((x + dx, y))
        x += len(rows[0]) + 1
    return cells, x - 1


def dots(cells, x0, y0, pitch, r, attrs=""):
    out = []
    for cx, cy in cells:
        out.append(f'<circle cx="{x0 + (cx + .5) * pitch:.1f}" cy="{y0 + (cy + .5) * pitch:.1f}" r="{r:.2f}"{attrs}/>')
    return "".join(out)


def dot_pattern(pid, pitch, r, fill, opacity, ox=0, oy=0):
    return (f'<pattern id="{pid}" width="{pitch}" height="{pitch}" patternUnits="userSpaceOnUse" '
            f'x="{ox}" y="{oy}"><circle cx="{pitch/2}" cy="{pitch/2}" r="{r}" fill="{fill}" opacity="{opacity}"/></pattern>')


def svg(body, w=W, h=H, style="", defs="", label="wasm.fyi — WebAssembly runtime benchmarks"):
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {w} {h}" width="{w}" height="{h}" '
            f'role="img" aria-label="{label}"><title>{label}</title>'
            f'<style>{style}@media (prefers-reduced-motion: reduce){{*{{animation:none!important}}}}</style>'
            f'<defs>{defs}</defs>{body}</svg>')


def frame(rx=16):
    return f'<rect width="{W}" height="{H}" rx="{rx}" fill="{BG}"/>'


def logo(ox, oy, p, r, on_fill=FG, off_fill=FG, off_op=.16, on_attrs=""):
    return (f'<g fill="{off_fill}" opacity="{off_op}">{dots(LOGO["off"], ox, oy, p, r)}</g>'
            f'<g fill="{on_fill}"{on_attrs}>{dots(LOGO["on"], ox, oy, p, r)}</g>')


def centered(p, w=W, h=H):
    # logo is 51x9 cells; the mark is 8 rows tall, row 9 is only the y descender
    return (w - LOGO["w"] * p) / 2, (h - 8 * p) / 2


GLOW = ('<filter id="glow" x="-50%" y="-50%" width="200%" height="200%"><feGaussianBlur stdDeviation="4" result="b"/>'
        '<feMerge><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge></filter>')


# ---------------------------------------------------------------- 01 LED panel
def h01(light=False):
    p, r = 16, 5.6
    ox = ((W // p - LOGO["w"]) // 2) * p
    oy = ((H // p - 8) // 2) * p
    ink, panel = ("#16171a", "#f6f8fa") if light else (FG, BG)
    defs = (dot_pattern("g", p, r, ink, .08 if light else .07)
            + '<radialGradient id="fade" cx="50%" cy="50%" r="65%"><stop offset="0" stop-color="#fff"/>'
              '<stop offset=".75" stop-color="#fff" stop-opacity=".25"/><stop offset="1" stop-color="#fff" stop-opacity="0"/></radialGradient>'
            + f'<mask id="m"><rect width="{W}" height="{H}" fill="url(#fade)"/></mask>' + ("" if light else GLOW))
    body = (f'<rect width="{W}" height="{H}" rx="16" fill="{panel}"/>'
            + (f'<rect x=".5" y=".5" width="{W - 1}" height="{H - 1}" rx="15.5" fill="none" stroke="#d1d9e0"/>' if light else "")
            + f'<rect width="{W}" height="{H}" rx="16" fill="url(#g)" mask="url(#m)"/>'
            + logo(ox, oy, p, r, on_fill=ink, off_fill=ink, off_op=.13 if light else .16,
                   on_attrs="" if light else ' filter="url(#glow)"'))
    return svg(body, defs=defs)


# ------------------------------------------------------- 02 leaderboard bars
def h02():
    p, r = 11, 3.9
    ox, oy = 64, (H - 8 * p) / 2
    rows = [34, 31, 28, 24, 21, 17, 13, 9]  # abstract bar lengths, not real data
    bp, maxc = 13.5, 34
    bx = W - 64 - maxc * bp
    by = (H - (len(rows) - 1) * 24 - bp) / 2
    bars = []
    for i, n in enumerate(rows):
        y = by + i * 24
        bars.append(f'<g fill="{FG}" opacity=".08">{dots([(c, 0) for c in range(maxc)], bx, y, bp, 4.2)}</g>'
                    f'<g class="bar" style="animation-delay:{i * .08:.2f}s" fill="{FG}" opacity="{1 - i * .085:.2f}">{dots([(c, 0) for c in range(n)], bx, y, bp, 4.2)}</g>')
    style = ('.bar{transform-box:fill-box;transform-origin:left center;animation:grow 1.1s cubic-bezier(.2,.7,.2,1) backwards}'
             '@keyframes grow{from{transform:scaleX(0)}to{transform:scaleX(1)}}')
    body = (frame() + logo(ox, oy, p, r)
            + f'<line x1="{bx - 40}" y1="56" x2="{bx - 40}" y2="{H - 56}" stroke="{FG}" stroke-opacity=".1"/>'
            + "".join(bars))
    return svg(body, style=style)


# ---------------------------------------------------------------- 03 terminal
def h03():
    p, r = 13, 4.6
    wx, wy, ww, wh = 32, 24, W - 64, H - 48
    bar = 48
    ox, oy = centered(p)
    oy = wy + bar + (wh - bar - 8 * p) / 2
    style = '.cur{animation:blink 1.1s steps(1) infinite}@keyframes blink{50%{opacity:0}}'
    lights = "".join(f'<circle cx="{wx + 28 + i * 22}" cy="{wy + 24}" r="6" fill="{FG}" opacity="{o}"/>' for i, o in enumerate((.5, .3, .18)))
    body = (f'<rect width="{W}" height="{H}" rx="16" fill="#08090a"/>'
            + f'<rect x="{wx}" y="{wy}" width="{ww}" height="{wh}" rx="12" fill="{BG}" stroke="{FG}" stroke-opacity=".12"/>'
            + f'<line x1="{wx}" y1="{wy + bar}" x2="{wx + ww}" y2="{wy + bar}" stroke="{FG}" stroke-opacity=".1"/>'
            + lights + logo(ox, oy, p, r)
            + f'<rect class="cur" x="{ox + LOGO["w"] * p + 10}" y="{oy + 5 * p}" width="{p * .75}" height="{3 * p}" fill="{FG}" opacity=".8"/>')
    return svg(body, style=style)


# ------------------------------------------------- 04 minimal, adapts to theme
def h04():
    p, r = 18, 6.4
    w, h = 1280, 220
    ox, oy = centered(p, w, h)
    style = (f'.on{{fill:#16171a}}.off{{fill:#16171a;opacity:.12}}'
             f'@media (prefers-color-scheme: dark){{.on{{fill:{FG}}}.off{{fill:{FG};opacity:.14}}}}')
    body = (f'<g class="off">{dots(LOGO["off"], ox, oy, p, r)}</g>'
            + f'<g class="on">{dots(LOGO["on"], ox, oy, p, r)}</g>')
    return svg(body, w=w, h=h, style=style)


# --------------------------------------------------------- 05 phosphor CRT
def h05():
    p, r = 16, 5.6
    G = "#8dffb8"
    ox, oy = centered(p)
    defs = ('<pattern id="scan" width="4" height="4" patternUnits="userSpaceOnUse"><rect width="4" height="2" fill="#000" opacity=".35"/></pattern>'
            '<radialGradient id="vig" cx="50%" cy="50%" r="75%"><stop offset=".55" stop-color="#000" stop-opacity="0"/><stop offset="1" stop-color="#000" stop-opacity=".75"/></radialGradient>'
            '<radialGradient id="tube" cx="50%" cy="50%" r="70%"><stop offset="0" stop-color="#0d2018"/><stop offset="1" stop-color="#040806"/></radialGradient>'
            '<filter id="bloom" x="-50%" y="-50%" width="200%" height="200%"><feGaussianBlur stdDeviation="5" result="b"/>'
            '<feMerge><feMergeNode in="b"/><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge></filter>')
    style = '.flick{animation:fl 6s infinite}@keyframes fl{0%,96%,100%{opacity:1}97%{opacity:.82}98%{opacity:1}99%{opacity:.9}}'
    body = (f'<rect width="{W}" height="{H}" rx="16" fill="url(#tube)"/>'
            + f'<g class="flick">{logo(ox, oy, p, r, on_fill=G, off_fill=G, off_op=.12, on_attrs=" filter=\"url(#bloom)\"")}</g>'
            + f'<rect width="{W}" height="{H}" rx="16" fill="url(#scan)"/>'
            + f'<rect width="{W}" height="{H}" rx="16" fill="url(#vig)"/>')
    return svg(body, defs=defs, style=style)


# ---------------------------------------------------------- 06 wasm violet
def h06():
    p, r = 16, 5.6
    ox, oy = centered(p)
    defs = ('<linearGradient id="bg" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#0d0e10"/><stop offset=".6" stop-color="#15123a"/><stop offset="1" stop-color="#2a1f7a"/></linearGradient>'
            f'<linearGradient id="ink" gradientUnits="userSpaceOnUse" x1="{ox}" y1="0" x2="{ox + LOGO["w"] * p}" y2="0"><stop offset="0" stop-color="#ffffff"/><stop offset=".55" stop-color="#c9c1ff"/><stop offset="1" stop-color="#8b7bff"/></linearGradient>'
            + dot_pattern("g", 20, 1.6, "#a99bff", .18))
    body = (f'<rect width="{W}" height="{H}" rx="16" fill="url(#bg)"/>'
            + f'<rect width="{W}" height="{H}" rx="16" fill="url(#g)"/>'
            + f'<circle cx="{W - 120}" cy="{H + 40}" r="260" fill="#654ff0" opacity=".25"/>'
            + logo(ox, oy, p, r, on_fill="url(#ink)", off_fill="#a99bff", off_op=.22))
    return svg(body, defs=defs)


# ------------------------------------------------------------ 07 app tile
def h07():
    tile = 224
    mp = 24
    wp, wr = 16, 5.6
    gap = 56
    total = tile + gap + WORD["w"] * wp
    tx, ty = (W - total) / 2, (H - tile) / 2
    mo = (tile - 8 * mp) / 2
    rx = tx + tile + gap
    body = (frame()
            + f'<rect x="{tx}" y="{ty}" width="{tile}" height="{tile}" rx="20" fill="#16181b" stroke="{FG}" stroke-opacity=".14"/>'
            + f'<g fill="{FG}" opacity=".14">{dots(MARK["off"], tx + mo, ty + mo, mp, 8.4)}</g>'
            + f'<g fill="{FG}">{dots(MARK["on"], tx + mo, ty + mo, mp, 8.4)}</g>'
            + f'<g fill="{FG}">{dots(WORD["on"], rx, (H - 8 * wp) / 2, wp, wr)}</g>')
    return svg(body)


# ------------------------------------------------------------------ 08 wave
def h08():
    p, r = 16, 5.6
    cols, rows = W // p, H // p
    ox = ((cols - LOGO["w"]) // 2) * p
    oy = ((rows - 8) // 2) * p
    defs = dot_pattern("g", p, r, FG, 1)
    style = '.c{opacity:.05;animation:wave 3.2s ease-in-out infinite}@keyframes wave{0%,100%{opacity:.04}50%{opacity:.22}}'
    columns = "".join(f'<rect class="c" style="animation-delay:{-i * .06:.2f}s" x="{i * p}" y="0" width="{p}" height="{H}" fill="url(#g)"/>' for i in range(cols))
    plate = f'<rect x="{ox - p}" y="{oy - p}" width="{(LOGO["w"] + 2) * p}" height="{(LOGO["h"] + 2) * p}" fill="{BG}"/>'
    body = (frame()
            + f'<g clip-path="inset(0 round 16px)">{columns}</g>'
            + plate + logo(ox, oy, p, r))
    return svg(body, defs=defs, style=style)


# ----------------------------------------------------------- 09 magic bytes
def h09():
    p, r = 16, 5.6
    ox, oy = centered(p)
    magic = "00 61 73 6d 01 00 00 00 "
    seq = "01 07 01 60 02 7f 7f 01 7f 03 02 01 00 07 07 01 03 61 64 64 00 00 0a 09 01 07 00 20 00 20 01 6a 0b "
    rows = []
    for i in range(14):
        s = (magic + seq) if i == 0 else (seq[(i * 9) % len(seq):] + seq) * 2
        s = s[:118]
        if i == 0:
            rows.append(f'<text x="24" y="{30 + i * 22}" font-family="{MONO}" font-size="15" fill="{FG}">'
                        f'<tspan opacity=".45">{magic}</tspan><tspan opacity=".07">{s[len(magic):]}</tspan></text>')
        else:
            rows.append(f'<text x="24" y="{30 + i * 22}" font-family="{MONO}" font-size="15" fill="{FG}" opacity=".07">{s}</text>')
    body = (frame()
            + f'<g clip-path="inset(0 round 16px)" aria-hidden="true">{"".join(rows)}</g>'
            + f'<rect x="{ox - 28}" y="{oy - 28}" width="{LOGO["w"] * p + 56}" height="{9 * p + 56}" rx="10" fill="{BG}" fill-opacity=".92"/>'
            + logo(ox, oy, p, r))
    return svg(body)


# ------------------------------------------------------------ 10 blueprint
def h10():
    p, r = 16, 5.6
    ink = "#16171a"
    paper = "#f4f5f7"
    ox, oy = centered(p)
    defs = (f'<pattern id="minor" width="{p}" height="{p}" patternUnits="userSpaceOnUse" x="{ox}" y="{oy}"><path d="M{p} 0H0V{p}" fill="none" stroke="{ink}" stroke-opacity=".05"/></pattern>'
            f'<pattern id="major" width="{p * 4}" height="{p * 4}" patternUnits="userSpaceOnUse" x="{ox}" y="{oy}"><path d="M{p * 4} 0H0V{p * 4}" fill="none" stroke="{ink}" stroke-opacity=".07"/></pattern>')
    body = (f'<rect width="{W}" height="{H}" rx="16" fill="{paper}"/>'
            + f'<rect width="{W}" height="{H}" rx="16" fill="url(#minor)"/>'
            + f'<rect width="{W}" height="{H}" rx="16" fill="url(#major)"/>'
            + f'<rect x=".5" y=".5" width="{W - 1}" height="{H - 1}" rx="16" fill="none" stroke="{ink}" stroke-opacity=".12"/>'
            + logo(ox, oy, p, r, on_fill=ink, off_fill=ink, off_op=.12))
    return svg(body, defs=defs)


HEADERS = [
    ("LED panel", "Logo lit inside a full dot-matrix field that fades at the edges.", h01),
    ("Leaderboard", "Logo left, abstract dot bars grow in on the right.", h02),
    ("Terminal", "Window chrome around the logo with a blinking cursor.", h03),
    ("Minimal adaptive", "Transparent background; follows light/dark via prefers-color-scheme.", h04),
    ("Phosphor CRT", "Green phosphor bloom, scanlines, vignette and a rare flicker.", h05),
    ("Wasm violet", "WebAssembly purple with a gradient ink logo.", h06),
    ("App tile", "Mark as an app-icon tile beside the wordmark.", h07),
    ("Wave", "The background dot field ripples left to right behind a steady logo.", h08),
    ("Magic bytes", "A real wasm binary as hex texture behind the logo.", h09),
    ("Blueprint", "Light graph paper aligned to the logo's dot grid.", h10),
]


def main():
    cards = []
    for i, (name, desc, fn) in enumerate(HEADERS, 1):
        fname = f"header-{i:02d}.svg"
        src = fn()
        (HERE / fname).write_text(src)
        uri = "data:image/svg+xml;base64," + base64.b64encode(src.encode()).decode()
        if fn is h01:
            light = h01(light=True)
            (HERE / "header-01-dark.svg").write_text(src)
            (HERE / "header-01-light.svg").write_text(light)
            luri = "data:image/svg+xml;base64," + base64.b64encode(light.encode()).decode()
            uri = uri + '"><img style="margin-top:16px" src="' + luri
        cards.append(f'<section><div class="meta"><span class="n">{i:02d}</span><h2>{name}</h2><p>{desc}</p>'
                     f'<code>&lt;img src=".github/readme-headers/{fname}" alt="wasm.fyi" width="100%"&gt;</code></div>'
                     f'<div class="shot"><img src="{uri}" alt="{name}"></div></section>')
    (HERE / "index.html").write_text(f"""<!doctype html><html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>README Headers</title>
<style>
:root{{--bg:#ffffff;--fg:#1f2328;--mut:#59636e;--line:#d1d9e0;--code:#f6f8fa}}
@media (prefers-color-scheme:dark){{:root:not([data-theme=light]){{--bg:#0d1117;--fg:#f0f6fc;--mut:#9198a1;--line:#3d444d;--code:#151b23}}}}
:root[data-theme=dark]{{--bg:#0d1117;--fg:#f0f6fc;--mut:#9198a1;--line:#3d444d;--code:#151b23}}
*{{box-sizing:border-box}}body{{margin:0;background:var(--bg);color:var(--fg);font:15px/1.5 {SANS}}}
main{{max-width:1012px;margin:0 auto;padding:40px 16px 80px}}
header{{display:flex;justify-content:space-between;align-items:end;gap:16px;border-bottom:1px solid var(--line);padding-bottom:16px;margin-bottom:32px}}
h1{{margin:0;font-size:24px}}header p{{margin:4px 0 0;color:var(--mut)}}
button{{font:inherit;color:var(--fg);background:var(--code);border:1px solid var(--line);border-radius:6px;padding:5px 12px;cursor:pointer}}
section{{margin:0 0 44px}}.meta{{display:grid;grid-template-columns:auto 1fr;column-gap:12px;align-items:baseline;margin-bottom:12px}}
.n{{font:600 13px {MONO};color:var(--mut)}}h2{{margin:0;font-size:17px}}.meta p,.meta code{{grid-column:2;margin:2px 0 0;color:var(--mut)}}
.meta code{{font:12px {MONO};background:var(--code);border:1px solid var(--line);border-radius:6px;padding:4px 8px;justify-self:start;max-width:100%;overflow-x:auto;white-space:nowrap}}
.shot{{border:1px solid var(--line);border-radius:6px;padding:16px;background:var(--bg)}}.shot img{{display:block;width:100%;height:auto}}
</style></head><body><main>
<header><div><h1>wasm.fyi README headers</h1><p>Ten candidates built from the dot-matrix logo in <code>static/brand/</code>, framed like a GitHub README.</p></div>
<button id="t">Toggle theme</button></header>
{''.join(cards)}
</main><script>
document.getElementById('t').onclick=()=>{{const r=document.documentElement;const d=r.dataset.theme?r.dataset.theme==='dark':matchMedia('(prefers-color-scheme:dark)').matches;r.dataset.theme=d?'light':'dark'}};
</script></body></html>""")
    print("wrote", len(HEADERS), "headers")


if __name__ == "__main__":
    main()
