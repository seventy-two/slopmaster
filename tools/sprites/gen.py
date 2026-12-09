#!/usr/bin/env python3
"""Generate item art with ComfyUI: SDXL base + the Pixel Art XL LoRA.

Builds an API graph per prompt and queues it on a running ComfyUI
(--url, default http://127.0.0.1:8188), then downloads each image into
--out as <name>-<seed>.png. The raw 1024 px images are only the start:
pixelate.py turns them into real pixel sprites at pixelfx's scale.

    python3 gen.py guns --out raw/guns --seeds 1,3,4

Models (in ComfyUI's models folders):
  checkpoints/sd_xl_base_1.0.safetensors  (stabilityai, CreativeML Open RAIL++-M)
  loras/pixel-art-xl.safetensors          (nerijs/pixel-art-xl)
"""
import argparse
import json
import os
import subprocess
import sys
import time
import urllib.parse
import urllib.request

# The look: chunky early-2000s arena-shooter gear, our own designs (not any
# game's actual items). Guns all face right so the set lines up.
GUN_STYLE = ("pixel art, single game weapon icon, {subject}, early 2000s sci-fi arena shooter style, "
             "chunky heavy industrial design, gunmetal grey metal with exposed pipes vents and bolts, "
             "side view, horizontal, facing right, centered, dark outline, limited palette, flat plain white background")
ITEM_STYLE = ("pixel art, single game pickup item icon, {subject}, early 2000s sci-fi arena shooter style, "
              "chunky industrial design, centered, front three-quarter view, dark outline, limited palette, "
              "flat plain white background")
NEGATIVE = ("3d render, realistic, photo, blurry, noise, text, letters, watermark, signature, "
            "frame, border, hands, person, multiple items, pattern, tiled, shadow on ground, gradient background, "
            "diagonal, tilted")

# Power-ups as glowing pickup orbs, each with one bold symbol (labels on a
# canister didn't read at 32px).
ORB_STYLE = ("pixel art, single game power-up pickup icon, {subject}, round glowing orb, floating, "
             "bold simple symbol, centered, dark outline, limited palette, flat plain white background")

# What each set draws: (style, {name: subject}). Gun names match game.Guns
# (lower case, hyphens); item names match game.Things IDs.
SETS = {
    "guns": (GUN_STYLE, {
        "shotgun": "a heavy pump shotgun with a brass receiver and a wooden grip",
        "minigun": "a minigun with a cluster of six long rotating barrels and an ammo drum, orange warning stripes",
        "flak-cannon": "a stubby flak cannon with a very wide square muzzle and a red glowing ammo chamber",
        "rocket-launcher": "a bulky three-tube rocket launcher held at the hip, olive green casing, yellow warning lights",
        "sniper-rifle": "a long slim sniper rifle with a large scope and a bipod, olive and black",
        "lightning-gun": "a long rifle with blue electric coils along the barrel",
        "plasma-rifle": "a compact energy rifle with a glowing green glass power cell",
        "grenade-launcher": "a grenade launcher with a big revolving cylinder and a short fat barrel, brass accents",
        "assault-rifle": "an assault rifle with a grenade launcher under the barrel, olive green panels",
        "railgun": "a long railgun with two parallel rails and a glowing magenta core",
    }),
    # Second tries for the guns that came out wrong.
    "guns-retry": (GUN_STYLE, {
        "rocket-launcher": "a long olive green rocket launcher tube carried on the shoulder, a red-tipped rocket "
                           "poking out of the front end, pistol grip and trigger underneath, yellow stripes",
        "minigun": "a heavy gatling gun, a long bundle of six thin barrels in front, a carry handle on top, "
                   "a box of ammo belt underneath, orange stripes",
    }),
    "powerups": (ORB_STYLE, {
        "damage": "a glowing purple orb with a bold white sword inside",
        "damage5": "a large glowing crimson orb with two bold crossed white swords inside",
        "poison": "a glowing green orb with a bold white skull inside",
        "poison5": "a large glowing dark green orb with a bold white skull inside, dripping green ooze",
        "vorpal": "a glowing pale silver orb with a bold black scythe blade inside",
        "lucky": "a glowing orange orb with a bold bright green four-leaf clover inside",
        "superlucky": "a large glowing gold orb with a bold bright green four-leaf clover and white stars inside",
        "energy": "a glowing white and pale blue orb with a bold yellow lightning bolt inside",
        "trophy": "a glowing gold orb with a bold white trophy cup inside",
    }),
    # A second go at the Repair Kit (the first ones read badly at 32px).
    "repair-retry": (ITEM_STYLE, {
        "toolbox": "a red metal toolbox with a steel wrench lying on its lid",
        "wrench": "a single chunky steel adjustable wrench with a blue rubber grip, diagonal",
    }),
    "items": (ITEM_STYLE, {
        # Power-ups: glowing canisters in each power-up's colour.
        "damage": "a glowing purple power-up canister with a sword symbol",
        "damage5": "a large glowing crimson power-up canister with five sword symbols, more ornate",
        "poison": "a glowing green power-up canister with a skull symbol and dripping green liquid",
        "poison5": "a large dark green power-up canister with a big skull, bubbling toxic liquid, more ornate",
        "vorpal": "a pale silver power-up canister with a crescent scythe blade symbol",
        "lucky": "a glowing orange power-up canister with a four-leaf clover symbol",
        "superlucky": "a large glowing gold and orange power-up canister with a four-leaf clover and stars",
        "energy": "a glowing silver white power-up canister with a lightning bolt symbol",
        "trophy": "a small golden trophy cup power-up with a glowing star",
        # Kits.
        "repair": "a repair kit, a blue metal wrench crossed with a screwdriver",
        "upgrade": "an upgrade kit, a glowing purple wrench with a gear",
        "gold": "a gold upgrade kit, a shining golden wrench with sparkles",
        # Keys.
        "redkey": "an ornate red metal key with a glowing red gem",
        "orangekey": "an ornate orange metal key with a glowing orange gem",
        "crowbar": "a steel crowbar with a red handle",
        # Chests.
        "artchest": "a heavy metal treasure chest with red trim and a red glowing lock",
        "pupchest": "a heavy metal supply chest with orange trim and an orange glowing lock",
        "crate": "a military weapons crate, olive green wooden box with metal corners and stencilled markings",
        # Artifacts.
        "dd": "a glowing purple damage amplifier orb artifact with two prongs",
        "td": "a glowing crimson damage amplifier orb artifact with three prongs, bigger and more ornate",
    }),
}


def graph(prompt, seed, size=1024, steps=24, cfg=6.5, lora=1.0, prefix="slopmaster/item", init=None, denoise=1.0):
    """The API graph. With init (an image already uploaded to ComfyUI's
    input folder), it redraws that picture instead of starting from noise,
    keeping 1 - denoise of it."""
    g = graph_t2i(prompt, seed, size, steps, cfg, lora, prefix)
    if init:
        g["9"] = {"class_type": "LoadImage", "inputs": {"image": init}}
        g["10"] = {"class_type": "VAEEncode", "inputs": {"pixels": ["9", 0], "vae": ["1", 2]}}
        g["6"]["inputs"]["latent_image"] = ["10", 0]
        g["6"]["inputs"]["denoise"] = denoise
        del g["5"]
    return g


def graph_t2i(prompt, seed, size, steps, cfg, lora, prefix):
    return {
        "1": {"class_type": "CheckpointLoaderSimple", "inputs": {"ckpt_name": "sd_xl_base_1.0.safetensors"}},
        "2": {"class_type": "LoraLoader", "inputs": {"model": ["1", 0], "clip": ["1", 1],
              "lora_name": "pixel-art-xl.safetensors", "strength_model": lora, "strength_clip": lora}},
        "3": {"class_type": "CLIPTextEncode", "inputs": {"clip": ["2", 1], "text": prompt}},
        "4": {"class_type": "CLIPTextEncode", "inputs": {"clip": ["2", 1], "text": NEGATIVE}},
        "5": {"class_type": "EmptyLatentImage", "inputs": {"width": size, "height": size, "batch_size": 1}},
        "6": {"class_type": "KSampler", "inputs": {"model": ["2", 0], "positive": ["3", 0], "negative": ["4", 0],
              "latent_image": ["5", 0], "seed": seed, "steps": steps, "cfg": cfg,
              "sampler_name": "euler_ancestral", "scheduler": "normal", "denoise": 1.0}},
        "7": {"class_type": "VAEDecode", "inputs": {"samples": ["6", 0], "vae": ["1", 2]}},
        "8": {"class_type": "SaveImage", "inputs": {"images": ["7", 0], "filename_prefix": prefix}},
    }


def http(url, data=None):
    """GET or POST JSON. WSL can't always reach Windows' localhost, so fall
    back to Windows' own curl.exe."""
    try:
        req = urllib.request.Request(url, data=json.dumps(data).encode() if data is not None else None,
                                     headers={"Content-Type": "application/json"})
        with urllib.request.urlopen(req, timeout=30) as r:
            return r.read()
    except OSError:
        cmd = ["/mnt/c/Windows/System32/curl.exe", "-s", "-m", "60", url]
        if data is not None:
            cmd += ["-H", "Content-Type: application/json", "--data-binary", "@-"]
        return subprocess.run(cmd, input=json.dumps(data).encode() if data is not None else None,
                              capture_output=True, check=True).stdout


def upload(url, path):
    """Put an image in ComfyUI's input folder (as slopmaster-<name>) and
    return the name to load it by."""
    name = "slopmaster-" + os.path.basename(path)
    boundary = "----slopmaster"
    with open(path, "rb") as f:
        data = f.read()
    body = (f"--{boundary}\r\nContent-Disposition: form-data; name=\"overwrite\"\r\n\r\ntrue\r\n"
            f"--{boundary}\r\nContent-Disposition: form-data; name=\"image\"; filename=\"{name}\"\r\n"
            f"Content-Type: image/png\r\n\r\n").encode() + data + f"\r\n--{boundary}--\r\n".encode()
    try:
        req = urllib.request.Request(f"{url}/upload/image", data=body,
                                     headers={"Content-Type": f"multipart/form-data; boundary={boundary}"})
        with urllib.request.urlopen(req, timeout=60) as r:
            return json.loads(r.read())["name"]
    except OSError:
        win = subprocess.run(["wslpath", "-w", path], capture_output=True, text=True, check=True).stdout.strip()
        out = subprocess.run(["/mnt/c/Windows/System32/curl.exe", "-s", "-m", "60", "-F", "overwrite=true",
                              "-F", f"image=@{win};filename={name}", f"{url}/upload/image"],
                             capture_output=True, check=True).stdout
        return json.loads(out)["name"]


def run(url, prompt, seed, out_path, **kw):
    resp = json.loads(http(f"{url}/prompt", {"prompt": graph(prompt, seed, **kw)}))
    pid = resp["prompt_id"]
    while True:
        hist = json.loads(http(f"{url}/history/{pid}"))
        if pid in hist:
            h = hist[pid]
            if h.get("status", {}).get("status_str") == "error":
                raise RuntimeError(json.dumps(h["status"])[:500])
            if h.get("outputs"):
                break
        time.sleep(1)
    img = h["outputs"]["8"]["images"][0]
    q = urllib.parse.urlencode({"filename": img["filename"], "subfolder": img["subfolder"], "type": img["type"]})
    with open(out_path, "wb") as f:
        f.write(http(f"{url}/view?{q}"))


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("set", help="a set in SETS, or a name for --prompts")
    ap.add_argument("--prompts", help='a JSON file {"style": "...{subject}...", "subjects": {name: subject}} '
                    "(for sets kept out of this repo)")
    ap.add_argument("--out", required=True)
    ap.add_argument("--seeds", default="1,3,4", help="comma-separated seeds")
    ap.add_argument("--only", default="", help="comma-separated names")
    ap.add_argument("--url", default="http://127.0.0.1:8188")
    ap.add_argument("--init-dir", help="redraw <dir>/<name>.png instead of starting from noise")
    ap.add_argument("--denoise", type=float, default=0.65, help="with --init-dir: how much to redraw (0..1)")
    a = ap.parse_args()
    os.makedirs(a.out, exist_ok=True)
    only = set(filter(None, a.only.split(",")))
    if a.prompts:
        with open(a.prompts) as f:
            p = json.load(f)
        style, subjects = p["style"], p["subjects"]
        global NEGATIVE
        NEGATIVE = p.get("negative", NEGATIVE)
    else:
        style, subjects = SETS[a.set]
    for name, subject in subjects.items():
        if only and name not in only:
            continue
        for seed in [int(x) for x in a.seeds.split(",")]:
            path = os.path.join(a.out, f"{name}-{seed}.png")
            if os.path.exists(path):
                continue
            t = time.time()
            kw = {}
            if a.init_dir:
                kw = {"init": upload(a.url, os.path.join(a.init_dir, name + ".png")), "denoise": a.denoise}
            run(a.url, style.format(subject=subject), seed, path, prefix=f"slopmaster/{a.set}-{name}", **kw)
            print(f"{path} {time.time() - t:.1f}s", flush=True)


if __name__ == "__main__":
    sys.exit(main())
