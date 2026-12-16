#!/usr/bin/env python3
"""Turn generated 1024 px images into real pixel sprites at pixelfx's scale.

For each PNG in --in: cut away the plain background (flood fill from the
edges), crop to the item, shrink to --size (32 by default) by averaging
blocks, cut the colours to --colours, and add a one-pixel dark outline so
the shape reads at small size. Writes <name>.png at native size into --out,
and a contact sheet (each sprite at 4x, on dark and light) if --sheet.

    python3 pixelate.py --in raw/guns --out px/guns --sheet sheet.png
"""
import argparse
import os
from collections import deque

from PIL import Image, ImageDraw

WORK = 256  # the size the background is found at


def background_mask(img, tol=48):
    """True where a pixel is background: connected to the edge and near the
    edge's colour."""
    w, h = img.size
    px = img.load()
    edge = [px[x, 0] for x in range(w)] + [px[x, h - 1] for x in range(w)]
    bg = tuple(sorted(c[i] for c in edge)[len(edge) // 2] for i in range(3))
    near = lambda c: sum((c[i] - bg[i]) ** 2 for i in range(3)) <= tol * tol
    seen = [[False] * w for _ in range(h)]
    q = deque()
    for x in range(w):
        q.extend([(x, 0), (x, h - 1)])
    for y in range(h):
        q.extend([(0, y), (w - 1, y)])
    while q:
        x, y = q.popleft()
        if x < 0 or y < 0 or x >= w or y >= h or seen[y][x] or not near(px[x, y]):
            continue
        seen[y][x] = True
        q.extend([(x + 1, y), (x - 1, y), (x, y + 1), (x, y - 1)])

    # Background the figure encloses (between the legs) can't be reached
    # from the edge: clear patches of almost exactly the background colour
    # in the bottom 40% of the figure, big enough not to be a highlight.
    # Higher up, white is usually the figure's own (beards, shirts, hair).
    rows = [y for y in range(h) if not all(seen[y])]
    low = rows[0] + 0.6 * (rows[-1] - rows[0]) if rows else h
    close = lambda c: sum((c[i] - bg[i]) ** 2 for i in range(3)) <= 14 * 14
    done = [[False] * w for _ in range(h)]
    for sy in range(h):
        for sx in range(w):
            if seen[sy][sx] or done[sy][sx] or not close(px[sx, sy]):
                continue
            patch, q = [], deque([(sx, sy)])
            while q:
                x, y = q.popleft()
                if x < 0 or y < 0 or x >= w or y >= h or done[y][x] or seen[y][x] or not close(px[x, y]):
                    continue
                done[y][x] = True
                patch.append((x, y))
                q.extend([(x + 1, y), (x - 1, y), (x, y + 1), (x, y - 1)])
            if len(patch) >= 24 and sum(y for _, y in patch) / len(patch) >= low:
                for x, y in patch:
                    seen[y][x] = True
    return seen


def pixelate(path, size, colours, outline=True):
    src = Image.open(path)
    if src.mode == "RGBA" and src.getextrema()[3][0] < 128:
        # Already cut by hand: the alpha channel is the background.
        a = src.getchannel("A").resize((WORK, WORK), Image.BOX).load()
        img = src.convert("RGB").resize((WORK, WORK), Image.BOX)
        bgm = [[a[x, y] < 128 for x in range(WORK)] for y in range(WORK)]
    else:
        img = src.convert("RGB").resize((WORK, WORK), Image.BOX)
        bgm = background_mask(img)
    rgba = img.convert("RGBA")
    p = rgba.load()
    for y in range(WORK):
        for x in range(WORK):
            if bgm[y][x]:
                p[x, y] = (0, 0, 0, 0)
    box = rgba.getbbox()
    if not box:
        return None
    # Square crop around the item, with room for the outline.
    l, t, r, b = box
    side = max(r - l, b - t)
    pad = side * (1.0 / (size - 2)) + 1
    cx, cy = (l + r) / 2, (t + b) / 2
    half = side / 2 + pad
    sq = rgba.crop((int(cx - half), int(cy - half), int(cx + half), int(cy + half)))

    # Average blocks: colour weighted by coverage, then a hard alpha.
    small = sq.resize((size, size), Image.BOX)
    sp = small.load()
    out = Image.new("RGBA", (size, size))
    op = out.load()
    for y in range(size):
        for x in range(size):
            r_, g_, b_, a_ = sp[x, y]
            if a_ >= 110:
                # BOX premultiplies nothing, so un-mix the transparent black.
                k = 255 / a_
                op[x, y] = (min(255, int(r_ * k)), min(255, int(g_ * k)), min(255, int(b_ * k)), 255)

    # Fewer colours, the pixel-art look.
    rgb = out.convert("RGB")
    q = rgb.quantize(colors=colours, method=0).convert("RGB")
    qp = q.load()
    for y in range(size):
        for x in range(size):
            if op[x, y][3]:
                op[x, y] = qp[x, y] + (255,)

    if outline:
        opaque = [(x, y) for y in range(size) for x in range(size) if op[x, y][3]]
        dark = min((op[x, y] for x, y in opaque), key=lambda c: c[0] + c[1] + c[2])
        line = (max(0, dark[0] // 2), max(0, dark[1] // 2), max(0, dark[2] // 2), 255)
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


def sheet(sprites, path, scale=4):
    """Rows of sprites at scale, each name's seeds side by side, on dark then light."""
    names = sorted({n.rsplit("-", 1)[0] for n in sprites})
    seeds = sorted({n.rsplit("-", 1)[1] for n in sprites}, key=lambda s: int(s) if s.isdigit() else 0)
    size = next(iter(sprites.values())).size[0] * scale
    cell = size + 12
    label = 130
    w = label + cell * len(seeds) * 2 + 20
    h = cell * len(names) + 24
    im = Image.new("RGB", (w, h), (28, 27, 35))
    d = ImageDraw.Draw(im)
    light_x = label + cell * len(seeds) + 20
    d.rectangle([light_x - 6, 0, w, h], fill=(243, 241, 236))
    for j, s in enumerate(seeds):
        d.text((label + j * cell + 6, 6), f"seed {s}", fill=(160, 160, 170))
        d.text((light_x + j * cell + 6, 6), f"seed {s}", fill=(90, 90, 100))
    for i, n in enumerate(names):
        y = 24 + i * cell
        d.text((8, y + size // 2 - 6), n, fill=(230, 230, 235))
        for j, s in enumerate(seeds):
            sp = sprites.get(f"{n}-{s}")
            if not sp:
                continue
            big = sp.resize((size, size), Image.NEAREST)
            im.paste(big, (label + j * cell + 6, y), big)
            im.paste(big, (light_x + j * cell + 6, y), big)
    im.save(path)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--in", dest="src", required=True)
    ap.add_argument("--out", required=True)
    ap.add_argument("--size", type=int, default=32)
    ap.add_argument("--colours", type=int, default=16)
    ap.add_argument("--no-outline", action="store_true")
    ap.add_argument("--sheet")
    a = ap.parse_args()
    os.makedirs(a.out, exist_ok=True)
    sprites = {}
    for f in sorted(os.listdir(a.src)):
        if not f.endswith(".png"):
            continue
        sp = pixelate(os.path.join(a.src, f), a.size, a.colours, not a.no_outline)
        if sp is None:
            print("empty:", f)
            continue
        sp.save(os.path.join(a.out, f))
        sprites[f[:-4]] = sp
    if a.sheet and sprites:
        sheet(sprites, a.sheet)
    print(f"{len(sprites)} sprites")


if __name__ == "__main__":
    main()
