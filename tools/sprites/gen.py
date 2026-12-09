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

# The look: chunky early-2000s arena-shooter weapons, our own designs (not
# any game's actual guns), all in side view so the set lines up.
STYLE = ("pixel art, single game weapon icon, {subject}, early 2000s sci-fi arena shooter style, "
         "chunky heavy industrial design, gunmetal grey metal with exposed pipes vents and bolts, "
         "side view, horizontal, facing right, centered, dark outline, limited palette, flat plain white background")
NEGATIVE = ("3d render, realistic, photo, blurry, noise, text, letters, watermark, signature, "
            "frame, border, hands, person, multiple items, pattern, tiled, shadow on ground, gradient background, "
            "diagonal, tilted")

# What each set draws: name -> subject. Gun names match game.Guns.
SETS = {
    "guns": {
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
    },
}


def graph(prompt, seed, size=1024, steps=24, cfg=6.5, lora=1.0, prefix="slopmaster/item"):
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
    ap.add_argument("set", choices=SETS)
    ap.add_argument("--out", required=True)
    ap.add_argument("--seeds", default="1,3,4", help="comma-separated seeds")
    ap.add_argument("--only", default="", help="comma-separated names")
    ap.add_argument("--url", default="http://127.0.0.1:8188")
    a = ap.parse_args()
    os.makedirs(a.out, exist_ok=True)
    only = set(filter(None, a.only.split(",")))
    for name, subject in SETS[a.set].items():
        if only and name not in only:
            continue
        for seed in [int(x) for x in a.seeds.split(",")]:
            path = os.path.join(a.out, f"{name}-{seed}.png")
            if os.path.exists(path):
                continue
            t = time.time()
            run(a.url, STYLE.format(subject=subject), seed, path, prefix=f"slopmaster/{a.set}-{name}")
            print(f"{path} {time.time() - t:.1f}s", flush=True)


if __name__ == "__main__":
    sys.exit(main())
