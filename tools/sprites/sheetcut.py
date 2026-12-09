#!/usr/bin/env python3
"""Cut a grid of drawings on flat magenta (e.g. art redrawn in Gemini) into
game sprites.

    python3 sheetcut.py sheet.webp --grid 3x3 --size 32 --names a,b,c,... --out dir [--sheet preview.png]

Splits the picture into equal cells (row by row), keys out the magenta and
its pink fringe, crops each drawing to its own bounds, then shrinks it the
way pixelate.py does: average blocks, hard alpha, a limited palette, and a
one-pixel dark outline. Writes <name>.png at --size.
"""
import argparse
import os

from PIL import Image, ImageDraw


def magenta(r, g, b):
    """Background: magenta, or the pink a soft edge blends into it."""
    return r > 140 and b > 140 and g < 140 and abs(r - b) < 110 and min(r, b) - g > 60


def cell_sprite(cell, size, colours, outline=True):
    rgba = cell.convert("RGBA")
    px = rgba.load()
    w, h = rgba.size
    for y in range(h):
        for x in range(w):
            r, g, b, _ = px[x, y]
            if magenta(r, g, b):
                px[x, y] = (0, 0, 0, 0)
    box = rgba.getbbox()
    if not box:
        return None
    l, t, r, b = box
    side = max(r - l, b - t)
    pad = side / (size - 2) + 1
    cx, cy, half = (l + r) / 2, (t + b) / 2, side / 2 + pad
    sq = rgba.crop((int(cx - half), int(cy - half), int(cx + half), int(cy + half)))

    small = sq.resize((size, size), Image.BOX)
    sp = small.load()
    out = Image.new("RGBA", (size, size))
    op = out.load()
    for y in range(size):
        for x in range(size):
            r_, g_, b_, a_ = sp[x, y]
            if a_ >= 110:
                k = 255 / a_
                op[x, y] = (min(255, int(r_ * k)), min(255, int(g_ * k)), min(255, int(b_ * k)), 255)

    q = out.convert("RGB").quantize(colors=colours, method=0).convert("RGB").load()
    for y in range(size):
        for x in range(size):
            if op[x, y][3]:
                op[x, y] = q[x, y] + (255,)

    if outline:
        opaque = [op[x, y] for y in range(size) for x in range(size) if op[x, y][3]]
        dark = min(opaque, key=lambda c: c[0] + c[1] + c[2])
        line = (dark[0] // 2, dark[1] // 2, dark[2] // 2, 255)
        edge = []
        for y in range(size):
            for x in range(size):
                if op[x, y][3]:
                    continue
                for dx, dy in ((1, 0), (-1, 0), (0, 1), (0, -1)):
                    nx, ny = x + dx, y + dy
                    if 0 <= nx < size and 0 <= ny < size and op[nx, ny][3]:
                        edge.append((x, y))
                        break
        for x, y in edge:
            op[x, y] = line
    return out


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("sheet")
    ap.add_argument("--grid", default="3x3", help="columns x rows")
    ap.add_argument("--size", type=int, default=32)
    ap.add_argument("--colours", type=int, default=16)
    ap.add_argument("--names", required=True, help="comma-separated, row by row")
    ap.add_argument("--out", required=True)
    ap.add_argument("--sheet-out", dest="preview", help="a preview sheet on dark and light, at 4x")
    a = ap.parse_args()
    cols, rows = (int(n) for n in a.grid.lower().split("x"))
    names = a.names.split(",")
    img = Image.open(a.sheet).convert("RGB")
    W, H = img.size
    os.makedirs(a.out, exist_ok=True)
    sprites = []
    for i, name in enumerate(names):
        c, r = i % cols, i // cols
        cell = img.crop((c * W // cols, r * H // rows, (c + 1) * W // cols, (r + 1) * H // rows))
        sp = cell_sprite(cell, a.size, a.colours)
        if sp is None:
            print("empty:", name)
            continue
        sp.save(os.path.join(a.out, name + ".png"))
        sprites.append((name, sp))
    if a.preview and sprites:
        s = a.size * 4
        pv = Image.new("RGB", (len(sprites) * (s + 12) + 12, 2 * (s + 12) + 12), (201, 206, 214))
        ImageDraw.Draw(pv).rectangle([0, 0, pv.width, s + 18], fill=(11, 13, 16))
        for i, (_, sp) in enumerate(sprites):
            big = sp.resize((s, s), Image.NEAREST)
            pv.paste(big, (12 + i * (s + 12), 12), big)
            pv.paste(big, (12 + i * (s + 12), s + 30), big)
        pv.save(a.preview)
    print(len(sprites), "sprites")


if __name__ == "__main__":
    main()
