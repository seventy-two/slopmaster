#!/usr/bin/env python3
"""Make a sheet for bossfixer.py: sprites blown up to fill square cells on
flat magenta, in bossfixer's layout (cell 320, gap 24, 3 columns).

    python3 fixersheet.py out.png a.png b.png ... [--cell 320 --gap 24 --cols 3]

Each sprite is scaled up by a whole number, nearest neighbour, to fill its
cell (a 32 px sprite x10, a 64 px one x5), so the pixels stay hard.
"""
import argparse

from PIL import Image


def sheet(paths, cell=320, gap=24, cols=3, bg=(255, 0, 255)):
    rows = (len(paths) + cols - 1) // cols
    out = Image.new("RGB", (cols * cell + (cols + 1) * gap, rows * cell + (rows + 1) * gap), bg)
    for i, path in enumerate(paths):
        sp = Image.open(path).convert("RGBA")
        k = cell // max(sp.size)
        big = sp.resize((sp.width * k, sp.height * k), Image.NEAREST)
        x = gap + (i % cols) * (cell + gap) + (cell - big.width) // 2
        y = gap + (i // cols) * (cell + gap) + (cell - big.height) // 2
        out.paste(big, (x, y), big)
    return out


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("out")
    ap.add_argument("sprites", nargs="+")
    ap.add_argument("--cell", type=int, default=320)
    ap.add_argument("--gap", type=int, default=24)
    ap.add_argument("--cols", type=int, default=3)
    a = ap.parse_args()
    sheet(a.sprites, a.cell, a.gap, a.cols).save(a.out)


if __name__ == "__main__":
    main()
