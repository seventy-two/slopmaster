"""Sprite fixer: a localhost page for cleaning sprites (bosses, power-ups) by hand in Gemini.

    python3 bossfixer.py [folder] [port]

Serves http://localhost:6201/ (localhost only) from a folder (default: the
one this script is in) holding:

    sheets/<name>.png    sprites blown up to fill cells (layout.json: cell,
                         gap, cols) on flat magenta: a boss's five forms
                         (normal, mega, mecha, nuclear, void) at 64 px, or
                         any list of files at any size ({"files", "size"},
                         with its own Gemini "prompt" if it isn't a clean-up;
                         fixersheet.py makes these)
    final/<file>.png     the current sprites, for "before"

Each boss gets Copy picture, Copy prompt, and Paste result (or drop, or
choose a file) for Gemini's cleaned sheet, plus Undo. The page cuts the
result back into five 64 x 64 sprites itself (fits it to the grid, keys out
the magenta, samples each 5 x 5 block) and shows them before and after on
the game's dark background. It saves Gemini's raw sheet to fixed/ and the
cut sprites to cut/, which go to the site from the PC. Standard library
only; the boss names and pictures stay in the folder, not this repository.
"""

import json
import sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import unquote

HERE = Path(sys.argv[1]).resolve() if len(sys.argv) > 1 else Path(__file__).resolve().parent
PORT = int(sys.argv[2]) if len(sys.argv) > 2 else 6201
SHEETS, FINAL, FIXED, CUT = HERE / "sheets", HERE / "final", HERE / "fixed", HERE / "cut"
LAYOUT = json.loads((HERE / "layout.json").read_text())


def _entries():
    """Each sheet's sprites, in grid order, and their size. A sheet is either
    a boss id (its five forms at 64 px) or {"files": [...], "size": n}."""
    out = {}
    for name, v in LAYOUT["sheets"].items():
        if isinstance(v, str):
            files = [f"{v}{'' if f == 'normal' else '-' + f}.png" for f in LAYOUT["forms"]]
            out[name] = {"id": v, "files": files, "size": 64}
        else:
            out[name] = {"id": name[:-4], "files": v["files"], "size": v.get("size", 64), "prompt": v.get("prompt", "")}
    return out


ENTRIES = _entries()

PROMPT = ("Clean up this pixel art sprite sheet. Remove stray white, light grey and pale pixels around each "
          "sprite's edges and under it. Keep every sprite in exactly the same position, size, shape and "
          "colours, keep the hard pixel look, and keep the background flat magenta (#FF00FF). "
          "Don't add or redraw anything.")


def bosses():
    return [{"sheet": name, **e, "fixed": (FIXED / name).exists()} for name, e in sorted(ENTRIES.items())]


def safe(base, rel):
    """A file under base, or None if rel tries to leave it."""
    p = (base / unquote(rel)).resolve()
    return p if base.resolve() in p.parents and p.is_file() else None


class Handler(BaseHTTPRequestHandler):
    def reply(self, code, body, ctype="application/json"):
        if isinstance(body, (dict, list)):
            body = json.dumps(body).encode()
        elif isinstance(body, str):
            body = body.encode()
        self.send_response(code)
        self.send_header("Content-Type", ctype)
        self.send_header("Cache-Control", "no-store")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, fmt, *args):
        pass

    def do_GET(self):
        path = self.path.split("?")[0]
        if path == "/":
            return self.reply(200, PAGE.replace("__PROMPT__", json.dumps(PROMPT))
                              .replace("__LAYOUT__", json.dumps(LAYOUT)), "text/html; charset=utf-8")
        if path == "/api/bosses":
            return self.reply(200, bosses())
        for prefix, base in (("/sheets/", SHEETS), ("/final/", FINAL), ("/fixed/", FIXED), ("/cut/", CUT)):
            if path.startswith(prefix):
                p = safe(base, path[len(prefix):])
                if p:
                    return self.reply(200, p.read_bytes(), "image/png")
        self.reply(404, {"error": "not found"})

    def do_POST(self):
        path = self.path.split("?")[0]
        n = int(self.headers.get("Content-Length", 0))
        body = self.rfile.read(n) if n else b""
        # /api/fixed/<sheet>: Gemini's whole sheet; /api/cut/<file>: one sprite.
        for prefix, base in (("/api/fixed/", FIXED), ("/api/cut/", CUT)):
            if path.startswith(prefix):
                name = Path(unquote(path[len(prefix):])).name
                if not name.endswith(".png") or not body.startswith(b"\x89PNG"):
                    return self.reply(400, {"error": "a PNG, please"})
                base.mkdir(exist_ok=True)
                (base / name).write_bytes(body)
                return self.reply(200, {"ok": True})
        if path.startswith("/api/undo/"):
            sheet = Path(unquote(path[len("/api/undo/"):])).name
            e = ENTRIES.get(sheet)
            if not e:
                return self.reply(404, {"error": "no such sheet"})
            (FIXED / sheet).unlink(missing_ok=True)
            for f in e["files"]:
                (CUT / f).unlink(missing_ok=True)
            return self.reply(200, {"ok": True})
        self.reply(404, {"error": "not found"})


PAGE = r"""<!doctype html>
<html lang="en-GB"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Sprite fixer</title>
<style>
:root { color-scheme: dark; --bg: #0b0d10; --card: #1a1e24; --line: #353c47; --ink: #e4e8ee; --muted: #8d97a5; --accent: #ff9a1f; }
body { margin: 0; background: var(--bg); color: var(--ink); font: 15px/1.45 system-ui, sans-serif; }
header { padding: 14px 16px; border-bottom: 1px solid var(--line); display: flex; gap: 16px; align-items: baseline; flex-wrap: wrap; }
h1 { margin: 0; font-size: 20px; color: var(--accent); }
.help { color: var(--muted); max-width: 900px; margin: 0; }
main { padding: 16px; display: grid; gap: 14px; grid-template-columns: repeat(auto-fill, minmax(560px, 1fr)); }
.boss { background: var(--card); border: 1px solid var(--line); padding: 12px; }
.boss.done { border-color: #3fae2a; }
.boss h2 { margin: 0 0 8px; font-size: 16px; display: flex; justify-content: space-between; }
.boss .state { color: var(--muted); font-weight: 400; font-size: 13px; }
.boss.done .state { color: #7cff5a; }
.sheet { width: 100%; image-rendering: pixelated; display: block; border: 1px solid var(--line); }
.acts { display: flex; gap: 8px; flex-wrap: wrap; margin: 8px 0; }
button { font: inherit; color: var(--ink); background: #262b33; border: 1px solid var(--line); padding: 4px 12px; cursor: pointer; }
button.primary { border-color: var(--accent); color: var(--accent); }
button:hover { border-color: var(--accent); }
.row { display: flex; gap: 6px; align-items: center; margin-top: 6px; flex-wrap: wrap; }
.row span { width: 52px; color: var(--muted); font-size: 12px; }
.row img, .row canvas { width: 96px; height: 96px; image-rendering: pixelated; background: var(--bg); border: 1px solid var(--line); }
.drop { outline: 2px dashed var(--accent); }
#toast { position: fixed; bottom: 16px; left: 50%; transform: translateX(-50%); background: #10141a; border: 1px solid var(--accent); padding: 8px 14px; display: none; }
</style></head><body>
<header><h1>Sprite fixer</h1>
<p class="help"><b>Copy picture</b> and <b>Copy prompt</b> into Gemini, then copy its result and press <b>Paste result</b>
(or drop it on the card, or choose the file). The page cuts it back into the five 64 px sprites and shows them before and
after on the game's dark background. <b>Undo</b> forgets a result. Results stay on this laptop until they're sent to the site from the PC.</p></header>
<main id="list"></main>
<div id="toast"></div>
<script>
const PROMPT = __PROMPT__;
const L = __LAYOUT__;

const say = (t) => { const e = document.getElementById('toast'); e.textContent = t; e.style.display = 'block'; clearTimeout(say.t); say.t = setTimeout(() => { e.style.display = 'none'; }, 3000); };

async function loadImage(src) {
  const img = new Image(); img.src = src; await img.decode(); return img;
}

// Cut a cleaned sheet back into its sprites: fit it to the sheet's size,
// then for each cell take the middle pixel of every block (5 x 5 for a
// 64 px sprite), magenta becoming transparent.
async function cut(blob, b) {
  const img = await createImageBitmap(blob);
  const n = b.files.length, rows = Math.ceil(n / L.cols), N = b.size, k = L.cell / N;
  const W = L.cols * L.cell + (L.cols + 1) * L.gap, H = rows * L.cell + (rows + 1) * L.gap;
  const c = new OffscreenCanvas(W, H), x = c.getContext('2d', { willReadFrequently: true });
  x.imageSmoothingEnabled = false;
  x.drawImage(img, 0, 0, W, H);
  const out = [];
  for (let i = 0; i < n; i++) {
    const cx = L.gap + (i % L.cols) * (L.cell + L.gap), cy = L.gap + Math.floor(i / L.cols) * (L.cell + L.gap);
    const src = x.getImageData(cx, cy, L.cell, L.cell).data;
    const s = new OffscreenCanvas(N, N), sx = s.getContext('2d'), d = sx.createImageData(N, N);
    for (let y = 0; y < N; y++) for (let xx = 0; xx < N; xx++) {
      const px = Math.floor(xx * k + k / 2), py = Math.floor(y * k + k / 2), o = (py * L.cell + px) * 4, t = (y * N + xx) * 4;
      const r = src[o], g = src[o + 1], b = src[o + 2];
      const magenta = r > 170 && b > 170 && g < 110 && Math.abs(r - b) < 90;
      d.data[t] = r; d.data[t + 1] = g; d.data[t + 2] = b; d.data[t + 3] = magenta ? 0 : 255;
    }
    sx.putImageData(d, 0, 0);
    out.push(await s.convertToBlob({ type: 'image/png' }));
  }
  return out;
}

async function save(b, blob) {
  await fetch('/api/fixed/' + b.sheet, { method: 'POST', body: blob });
  const sprites = await cut(blob, b);
  for (let i = 0; i < b.files.length; i++) await fetch('/api/cut/' + b.files[i], { method: 'POST', body: sprites[i] });
  b.fixed = true;
  say(`Saved ${b.id}.`);
  render();
}

function card(b) {
  const div = document.createElement('section');
  div.className = 'boss' + (b.fixed ? ' done' : '');
  const v = Date.now();
  div.innerHTML = `<h2>${b.sheet.replace('.png', '')}<span class="state">${b.fixed ? 'cleaned' : 'not yet'}</span></h2>
    <img class="sheet" src="/${b.fixed ? 'fixed' : 'sheets'}/${b.sheet}?v=${v}" alt="">
    <div class="acts">
      <button data-a="copy">Copy picture</button><button data-a="prompt">Copy prompt</button>
      <button class="primary" data-a="paste">Paste result</button>
      <label><button data-a="choose">Choose file</button><input type="file" accept="image/*" hidden></label>
      ${b.fixed ? '<button data-a="undo">Undo</button>' : ''}
    </div>
    <div class="row"><span>before</span>${b.files.map((f) => `<img src="/final/${f}" alt="" title="${f}">`).join('')}</div>
    ${b.fixed ? `<div class="row"><span>after</span>${b.files.map((f) => `<img src="/cut/${f}?v=${v}" alt="" title="${f}">`).join('')}</div>` : ''}`;
  const q = (a) => div.querySelector(`[data-a=${a}]`);
  q('copy').onclick = async () => {
    const png = await (await fetch('/sheets/' + b.sheet)).blob();
    await navigator.clipboard.write([new ClipboardItem({ 'image/png': png })]);
    say('Picture copied.');
  };
  q('prompt').onclick = async () => { await navigator.clipboard.writeText(b.prompt || PROMPT); say('Prompt copied.'); };
  q('paste').onclick = async () => {
    try {
      for (const item of await navigator.clipboard.read()) {
        const type = item.types.find((t) => t.startsWith('image/'));
        if (type) return save(b, await item.getType(type));
      }
      say('No picture on the clipboard.');
    } catch (e) { say('Could not read the clipboard: ' + e.message); }
  };
  const input = div.querySelector('input[type=file]');
  q('choose').onclick = (e) => { e.preventDefault(); input.click(); };
  input.onchange = () => input.files[0] && save(b, input.files[0]);
  if (q('undo')) q('undo').onclick = async () => { await fetch('/api/undo/' + b.sheet, { method: 'POST' }); b.fixed = false; render(); };
  div.addEventListener('dragover', (e) => { e.preventDefault(); div.classList.add('drop'); });
  div.addEventListener('dragleave', () => div.classList.remove('drop'));
  div.addEventListener('drop', (e) => {
    e.preventDefault(); div.classList.remove('drop');
    const f = [...e.dataTransfer.files].find((x) => x.type.startsWith('image/'));
    if (f) save(b, f);
  });
  return div;
}

let BOSSES = [];
function render() { const l = document.getElementById('list'); l.replaceChildren(...BOSSES.map(card)); }
fetch('/api/bosses').then((r) => r.json()).then((b) => { BOSSES = b; render(); });
</script></body></html>
"""

if __name__ == "__main__":
    print(f"Boss fixer on http://localhost:{PORT}/ ({HERE})")
    ThreadingHTTPServer(("127.0.0.1", PORT), Handler).serve_forever()
