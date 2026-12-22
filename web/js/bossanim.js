/**
 * The bosses' moving pictures (22 Dec 2026): each girl is a small 3D model,
 * drawn ahead of time as pixel art sheets that sit beside the roster's own
 * pictures (/bosses/anim/<id>-<clip>.webp; the state's `anim` says who has
 * them). The still stays in the page and keeps the layout; a canvas over it
 * plays the sheet, bigger than the frame so a swing or a blast can spill out.
 * Nothing plays with reduced motion or in Ed Mode: the still is her idle.
 */
import { reduced } from './pfx.js';
import { inView } from './util.js';

/** A frame's size, and where the 100 px still sits in it. */
const W = 168, H = 136, STILL = 100, OY = 28;
/** Each clip's frame count and frames a second. */
const CLIPS = { idle: [60, 12], attack: [40, 16], hurt: [12, 16], rage: [32, 14], arrive: [34, 16], defeat: [44, 16] };
/** Which clip may cut in on which: a hit never stops an attack, a defeat stops anything. */
const RANK = { idle: 0, hurt: 1, rage: 2, attack: 3, arrive: 4, defeat: 5 };
/** The frame a K.O.'d boss lies still on, before she fades. */
const LYING = 31;

const sheets = new Map();
function sheet(anim, clip) {
    const key = `${anim.replace(/\?.*/, '')}-${clip}.webp${anim.match(/\?.*/)?.[0] || ''}`;
    if (!sheets.has(key)) {
        const img = new Image();
        img.src = key;
        sheets.set(key, img.decode().then(() => img).catch(() => { sheets.delete(key); return null; }));
        // Three bosses' worth: she's a few megabytes once decoded.
        if (sheets.size > 18) sheets.delete(sheets.keys().next().value);
    }
    return sheets.get(key);
}

const players = new WeakMap(); // a boss's [data-sprite] box -> what's playing in it

/** animate starts (or stops, for a boss with no sheets) the boss in `box`, after its still is drawn. */
export function animate(box, anim) {
    const old = players.get(box);
    clearTimeout(old?.timer);
    old?.c.remove();
    players.delete(box);
    const img = box.querySelector('img.boss-art');
    if (!anim || !img || reduced()) return;
    const c = document.createElement('canvas');
    c.className = 'boss-anim';
    c.width = W;
    c.height = H;
    c.setAttribute('aria-hidden', 'true');
    img.after(c);
    const p = { box, anim, img, c, clip: 'idle', from: performance.now(), next: [], timer: 0 };
    players.set(box, p);
    for (const k of ['idle', 'hurt', 'attack']) sheet(anim, k);
    tick(p);
}

/**
 * act plays a clip on the boss in `box`, then goes back to idling. `loops`
 * repeats it; `then` is a clip to go on to; `anim` is someone else's sheets
 * (the boss who just died, before the new one arrives); `hold` stays on the
 * lying-down frame.
 */
export function act(box, clip, { loops = 1, then, anim, hold } = {}) {
    const p = box && players.get(box);
    if (!p || document.hidden || !inView(box)) return;
    if (RANK[clip] < RANK[p.clip]) return;
    Object.assign(p, { clip, loops, then, guest: anim, hold, from: performance.now(), fresh: true });
    clearTimeout(p.timer);
    tick(p);
}

async function tick(p) {
    if (!p.box.isConnected) return;
    const now = performance.now(), [n, fps] = CLIPS[p.clip];
    const paused = document.hidden || !inView(p.box) || document.documentElement.classList.contains('still');
    if (p.clip === 'idle' && paused) {
        p.timer = setTimeout(tick, 500, p);
        return;
    }
    const clip = p.clip, pic = await sheet(p.guest || p.anim, clip);
    if (players.get(p.box) !== p || p.clip !== clip) return; // redrawn, or on to something else, while it loaded
    if (p.fresh) { // its clock starts once it's here
        p.from = performance.now();
        p.fresh = false;
    }
    let f = Math.floor(((performance.now() - p.from) / 1000) * fps);
    if (clip === 'idle') f = Math.floor((now / 1000) * fps) % n;
    else if (p.hold && f >= LYING) {
        if (pic) show(p, pic, LYING);
        return;
    } else if (!pic || f >= n * p.loops) {
        const then = p.then;
        Object.assign(p, { clip: then || 'idle', then: null, guest: null, loops: 1, fresh: true });
        p.timer = setTimeout(tick, 0, p);
        return;
    }
    if (pic) show(p, pic, f % n);
    clearTimeout(p.timer);
    p.timer = setTimeout(tick, pic ? 1000 / fps : 5000, p);
}

function show({ c, img }, pic, frame) {
    const s = img.clientWidth / STILL; // the card may have been resized
    c.style.width = `${W * s}px`;
    c.style.top = `${img.offsetTop - OY * s}px`;
    const g = c.getContext('2d');
    g.clearRect(0, 0, W, H);
    g.drawImage(pic, frame * W, 0, W, H, 0, 0, W, H);
    img.classList.add('playing');
}
