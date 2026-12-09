#!/usr/bin/env python3
"""Generate item art with ComfyUI: SDXL base + the Pixel Art XL LoRA.

Builds an API graph per prompt and queues it on a running ComfyUI
(--url, default http://127.0.0.1:8188), then downloads each image into
--out as <name>-<seed>.png. The raw 1024 px images are only the start:
pixelate.py turns them into real pixel sprites at pixelfx's scale.

    python3 gen.py guns --out raw/guns --seeds 4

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

STYLE = ("pixel art, single game item icon, {subject}, diagonal, barrel pointing to the upper right, centered, "
         "clean bold shapes, dark outline, limited palette, flat plain white background")
NEGATIVE = ("3d render, realistic, photo, blurry, noise, text, letters, watermark, signature, "
            "frame, border, hands, person, multiple items, shadow on ground, gradient background")

# What each set draws: name -> subject. Gun names match game.Guns.
SETS = {
    "guns": {
        "shotgun": "a pump-action shotgun",
        "minigun": "a rotary minigun with six barrels",
        "flak-cannon": "a chunky sci-fi flak cannon with a wide muzzle",
        "rocket-launcher": "a shoulder rocket launcher with a rocket in the tube",
        "sniper-rifle": "a long sniper rifle with a scope",
        "lightning-gun": "a sci-fi lightning rifle with glowing blue coils",
        "plasma-rifle": "a sci-fi plasma rifle with a glowing green energy cell",
        "grenade-launcher": "a drum-fed grenade launcher",
        "assault-rifle": "an assault rifle with a curved magazine",
        "railgun": "a futuristic railgun with long parallel rails glowing cyan",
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
    ap.add_argument("--seeds", type=int, default=4)
    ap.add_argument("--only", default="", help="comma-separated names")
    ap.add_argument("--url", default="http://127.0.0.1:8188")
    a = ap.parse_args()
    os.makedirs(a.out, exist_ok=True)
    only = set(filter(None, a.only.split(",")))
    for name, subject in SETS[a.set].items():
        if only and name not in only:
            continue
        for seed in range(1, a.seeds + 1):
            path = os.path.join(a.out, f"{name}-{seed}.png")
            if os.path.exists(path):
                continue
            t = time.time()
            run(a.url, STYLE.format(subject=subject), seed, path, prefix=f"slopmaster/{a.set}-{name}")
            print(f"{path} {time.time() - t:.1f}s", flush=True)


if __name__ == "__main__":
    sys.exit(main())
