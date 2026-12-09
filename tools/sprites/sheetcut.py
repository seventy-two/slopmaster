#!/usr/bin/env python3
"""Cut a grid of drawings on flat magenta, or any flat background with
--key flood (e.g. art redrawn in Gemini), into game sprites.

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


def key_flood(rgba, tol):
    """Clear the background a drawing sits on (any flat colour) by filling
    in from the cell's edges, stopping where the colour moves more than tol
    from the edge's own colour."""
    from collections import deque
    px = rgba.load()
    w, h = rgba.size
    edge = sorted([px[x, 0][:3] for x in range(w)] + [px[x, h - 1][:3] for x in range(w)])
    bg = edge[len(edge) // 2]
    near = lambda c: max(abs(c[i] - bg[i]) for i in range(3)) <= tol
    seen = bytearray(w * h)
    q = deque([(x, 0) for x in range(w)] + [(x, h - 1) for x in range(w)]
              + [(0, y) for y in range(h)] + [(w - 1, y) for y in range(h)])
    while q:
        x, y = q.popleft()
        if not (0 <= x < w and 0 <= y < h) or seen[y * w + x] or not near(px[x, y]):
            continue
        seen[y * w + x] = 1
        px[x, y] = (0, 0, 0, 0)
        q.extend(((x + 1, y), (x - 1, y), (x, y + 1), (x, y - 1)))


def drawing_side(cell, key="magenta", tol=9):
    """The longer side of a cell's drawing once its background is keyed out."""
    rgba = cell.convert("RGBA")
    if key == "flood":
        key_flood(rgba, tol)
    else:
        px = rgba.load()
        for y in range(rgba.size[1]):
            for x in range(rgba.size[0]):
                if magenta(*px[x, y][:3]):
                    px[x, y] = (0, 0, 0, 0)
    box = rgba.getbbox()
    return max(box[2] - box[0], box[3] - box[1]) if box else 0


def cell_sprite(cell, size, colours, outline=True, key="magenta", tol=9, fit=None):
    """fit: scale as if the drawing's longer side were this long (to keep
    several drawings in proportion); its own size by default."""
    rgba = cell.convert("RGBA")
    px = rgba.load()
    w, h = rgba.size
    if key == "flood":
        key_flood(rgba, tol)
    else:
        for y in range(h):
            for x in range(w):
                r, g, b, _ = px[x, y]
                if magenta(r, g, b):
                    px[x, y] = (0, 0, 0, 0)
    box = rgba.getbbox()
    if not box:
        return None
    l, t, r, b = box
    side = max(r - l, b - t) if fit is None else fit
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
    ap.add_argument("--key", choices=["magenta", "flood"], default="magenta",
                    help="magenta: key out #FF00FF; flood: fill in any flat background from the cell edges")
    ap.add_argument("--tol", type=int, default=9, help="flood: how far from the background colour still counts")
    ap.add_argument("--same-scale", action="store_true",
                    help="shrink every drawing by the same amount (the biggest fills the sprite), keeping their sizes in proportion")
    a = ap.parse_args()
    cols, rows = (int(n) for n in a.grid.lower().split("x"))
    names = a.names.split(",")
    img = Image.open(a.sheet).convert("RGB")
    W, H = img.size
    os.makedirs(a.out, exist_ok=True)
    cells = []
    for i, name in enumerate(names):
        c, r = i % cols, i // cols
        cells.append(img.crop((c * W // cols, r * H // rows, (c + 1) * W // cols, (r + 1) * H // rows)))
    fit = max(drawing_side(c, a.key, a.tol) for c in cells) if a.same_scale else None
    sprites = []
    for name, cell in zip(names, cells):
        sp = cell_sprite(cell, a.size, a.colours, key=a.key, tol=a.tol, fit=fit)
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
