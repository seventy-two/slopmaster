/**
 * The guns' moving pictures (22 Dec 2026): every gun is a small 3D model,
 * drawn ahead of time as pixel art. The still sprite stays in the page and
 * keeps the layout; a canvas over it plays a sheet from sprites/guns-anim:
 * the worn gun idles and fires on your messages, any other turns while you
 * point at it. Nothing plays with reduced motion. A long wait for a Vorpal
 * heats the worn gun: it glows from the muzzle back until the Vorpal lands.
 */
import { inView } from './util.js';
import { reduced } from './pfx.js';

/** A frame's size, and where the 64 px sprite's box sits in it. The rest is room for shots. */
const W = 104, H = 72, BOX = 64, OX = 26, OY = 4;
/** Each sheet's frame count and milliseconds a frame. */
const SHEETS = { idle: [24, 90], fire: [16, 60], crit: [22, 55], turn: [48, 60], vorpal: [40, 55] };
/** A Vorpal shot whirls the gun round first, and fires on this frame. */
const BLAST = 14;
/** Milliseconds from a Vorpal shot's start to its blast. */
export const VORPAL_BLAST = BLAST * SHEETS.vorpal[1];
/** The frame of the turn nearest the angled sprite, so a turn starts where the sprite is. */
const TURN_FROM = 5;

const sheets = new Map();
/** gunSheet loads one gun's sheet, once. */
export function gunSheet(gun, kind) {
    const key = `${gun}-${kind}`;
    if (!sheets.has(key)) {
        const img = new Image();
        img.src = `/sprites/guns-anim/${key}.webp`;
        sheets.set(key, img.decode().then(() => img).catch(() => { sheets.delete(key); return null; }));
    }
    return sheets.get(key);
}

/** gunOf is the gun a sprite shows, by its file name. */
const gunOf = (img) => img.getAttribute('src').match(/\/guns\/([a-z-]+)\.png$/)?.[1];

/** overlay puts a canvas over a gun's sprite, lined up with it to the pixel. */
function overlay(img) {
    const c = document.createElement('canvas');
    c.className = 'gun-anim';
    c.width = W;
    c.height = H;
    c.setAttribute('aria-hidden', 'true');
    const place = () => {
        const s = img.clientWidth / BOX;
        c.style.width = `${W * s}px`;
        c.style.left = `${img.offsetLeft - OX * s}px`;
        c.style.top = `${img.offsetTop + img.clientHeight / 2 - (OY + BOX / 2) * s}px`;
    };
    img.after(c);
    place();
    return { c, img, place };
}

function show({ c, img, place }, pic, frame, hot = 0, whirl = false) {
    place(); // the card may have been resized
    const g = c.getContext('2d');
    g.clearRect(0, 0, W, H);
    // Nearly white-hot, it rattles.
    const rattle = hot > 0.7 && !reduced() ? Math.floor(performance.now() / 90) % 2 : 0;
    g.drawImage(pic, frame * W, 0, W, H, rattle, 0, W, H);
    if (hot > 0) glow(g, hot, whirl);
    img.classList.add('playing'); // the still hides once there's something over it
}

/* ---- Heat ---- */

/** Hot metal, dull red to white. */
const HOT = [[58, 4, 12], [120, 8, 16], [186, 16, 20], [234, 40, 22], [255, 84, 26], [255, 140, 46], [255, 214, 128]];

/**
 * glow recolours the gun on a canvas as hot metal (hot is 0 to 1), from the
 * muzzle back, and lets embers off it. While it whirls the muzzle is
 * anywhere, so it glows all over.
 */
export function glow(g, hot, whirl) {
    const now = reduced() ? 0 : performance.now(), im = g.getImageData(0, 0, W, H), d = im.data;
    const pulse = 0.05 * Math.sin(now / 260);
    const tops = []; // the gun's top edge, where embers rise from
    for (let x = 0; x < W; x++) for (let y = 0; y < H; y++) {
        const p = (y * W + x) * 4;
        if (!d[p + 3]) continue;
        tops[x] ??= y;
        const lum = (d[p] * 0.3 + d[p + 1] * 0.55 + d[p + 2] * 0.15) / 255;
        // Leave light alone: a flash, a beam, a Vorpal's red blades.
        if (lum > 0.8 || (d[p] > 150 && d[p + 2] < d[p] * 0.6)) continue;
        const back = whirl ? 0.35 : (x - OX) / BOX; // 0 at the muzzle, 1 at the stock
        // A fixed speckle breaks up the edge of the heat.
        const speck = (((x * 73) ^ (y * 151)) % 16) / 16;
        const here = Math.min(1, hot * 1.75 - back * 1.05 + (speck - 0.5) * 0.22 + pulse + 0.08);
        if (here <= 0) continue;
        const c = HOT[Math.min(HOT.length - 1, Math.floor((lum * 1.15 + here * 0.62) * (HOT.length - 1)))];
        const mix = Math.ceil(Math.min(1, here * 1.5) * 5) / 5 * (lum < 0.05 ? 0.6 : 0.92);
        for (let k = 0; k < 3; k++) d[p + k] += (c[k] - d[p + k]) * mix;
    }
    g.putImageData(im, 0, 0);
    if (!now) return;
    const n = Math.floor(hot * 16);
    for (let k = 0; k < n; k++) {
        const life = now / (700 + (k * 97) % 500) + k * 0.37, u = life % 1, turn = Math.floor(life);
        const x = OX + 2 + ((k * 37 + turn * 23) % Math.round(14 + hot * 44)), top = tops[x];
        if (top == null) continue;
        const [r, gr, b] = HOT[Math.max(2, 6 - Math.floor(u * 5))];
        g.fillStyle = `rgb(${r} ${gr} ${b})`;
        g.fillRect(x + Math.round(Math.sin(u * 5 + k) * 2), Math.round(top + 2 - u * (12 + k % 7)), u < 0.35 && k % 3 === 0 ? 2 : 1, 1);
    }
}

/** The worn gun's heat: now eases down to target; peak is what it was before it dropped. */
const heat = { gun: '', now: 0, target: 0, peak: 0, from: 0, at: 0 };

/** heatGun sets how hot the worn gun is, 0 to 1. A Vorpal's reset cools it slowly, a new gun starts as it is. */
export function heatGun(gun, to) {
    const same = heat.gun === gun;
    heat.gun = gun;
    if (to === heat.target && same) return;
    if (to < heat.target && same) Object.assign(heat, { peak: heat.target, target: to, from: performance.now() + 500 });
    else Object.assign(heat, { now: to, target: to });
    if (worn && reduced()) drawStill(worn);
}

/** cool moves the heat along: it holds until a Vorpal's blast, then falls away. */
function cool(now, holding) {
    const dt = now - heat.at;
    heat.at = now;
    if (holding) heat.now = Math.max(heat.now, heat.peak);
    else if (heat.now > heat.target && now > heat.from) heat.now = Math.max(heat.target, heat.now - Math.min(dt, 200) / 1600);
    return heat.now;
}

/** drawStill is the worn gun with reduced motion: hot, but not moving. */
async function drawStill(w) {
    heat.now = heat.target;
    if (!heat.now) { w.view.img.classList.remove('playing'); w.view.c.getContext('2d').clearRect(0, 0, W, H); return warm(w); }
    const pic = await gunSheet(w.gun, 'idle');
    if (worn === w && pic) { show(w.view, pic, 0, heat.now); warm(w); }
}

/** warm lights the pool behind the gun to match. */
function warm(w) {
    const v = heat.now.toFixed(2);
    if (w.warm === v) return;
    w.warm = v;
    w.view.img.parentElement?.style.setProperty('--heat', v);
}

/* ---- The worn gun ---- */

let worn = null; // { gun, view, shot: { kind, from } | null, timer }

/** wearGun starts the worn gun's idle over its sprite (after every redraw of the gear). */
export function wearGun(img) {
    const shot = worn?.shot, before = worn?.gun;
    clearTimeout(worn?.timer);
    worn = null;
    const gun = img && gunOf(img);
    if (!gun) return;
    worn = { gun, view: overlay(img), shot: before === gun ? shot : null };
    if (reduced()) return void drawStill(worn);
    for (const k of ['idle', 'fire', 'crit']) gunSheet(gun, k);
    tick(worn);
}

/** tick draws the worn gun's frame for now, and books the next. */
async function tick(w) {
    const now = performance.now();
    let kind = 'idle', frame;
    if (w.shot) {
        frame = Math.floor((now - w.shot.from) / SHEETS[w.shot.kind][1]);
        if (frame < SHEETS[w.shot.kind][0]) kind = w.shot.kind;
        else w.shot = null;
    }
    // Paused with the page's other loops (battery saver), and while out of sight.
    const paused = document.hidden || !inView(w.view.img) || document.documentElement.classList.contains('still');
    if (kind === 'idle') frame = Math.floor(now / SHEETS.idle[1]) % SHEETS.idle[0];
    if (kind !== 'idle' || !paused) {
        const pic = await gunSheet(w.gun, kind);
        if (worn !== w) return; // redrawn while it loaded
        const whirl = kind === 'vorpal' && frame < BLAST;
        cool(now, whirl);
        if (pic) show(w.view, pic, frame, heat.now, whirl);
        warm(w);
    }
    w.timer = setTimeout(tick, kind === 'idle' && paused ? 500 : SHEETS[kind][1], w);
}

/** fireGun fires the worn gun, for one of your messages: 'fire', 'crit' or 'vorpal'. Nothing cuts a Vorpal short. */
export function fireGun(kind, delay = 0) {
    if (worn && kind === 'vorpal') gunSheet(worn.gun, kind);
    setTimeout(() => {
        if (!worn || reduced() || (worn.shot?.kind === 'vorpal' && kind !== 'vorpal') || document.hidden || !inView(worn.view.img)) return;
        worn.shot = { kind, from: performance.now() };
        clearTimeout(worn.timer);
        tick(worn);
    }, delay);
}

/* ---- Turning the gun you point at ---- */

let turning = null; // { view, timer }
/** The last turn, so the same gun drawn again a moment later carries on where it was. */
let lastTurn = { gun: '', from: 0, at: 0 };

export function stopTurn() {
    if (!turning) return;
    clearTimeout(turning.timer);
    turning.view.c.remove();
    turning.view.img.classList.remove('playing');
    turning = null;
}

/** turnGun turns the gun in a card round and round until stopTurn, or the card goes. */
export async function turnGun(card) {
    const img = card?.querySelector('.icon.gun');
    if (turning?.view.img === img) return;
    stopTurn();
    const gun = img && gunOf(img);
    if (!gun || reduced()) return;
    const t = turning = { view: { img, c: document.createElement('canvas') } };
    const pic = await gunSheet(gun, 'turn');
    if (turning !== t) return; // moved on while it loaded
    if (!pic || !img.isConnected) return stopTurn();
    t.view = overlay(img);
    const now = performance.now();
    const from = lastTurn.gun === gun && now - lastTurn.at < 1000 ? lastTurn.from : now;
    const step = () => {
        if (!img.isConnected || !img.clientWidth) return stopTurn();
        lastTurn = { gun, from, at: performance.now() };
        show(t.view, pic, (TURN_FROM + Math.floor((performance.now() - from) / SHEETS.turn[1])) % SHEETS.turn[0]);
        t.timer = setTimeout(step, SHEETS.turn[1]);
    };
    step();
}

// The bag's weapon rows turn their gun while the mouse is over them.
const bagCard = (e) => e?.closest?.('#bag .rack-row');
document.addEventListener('pointerover', (ev) => {
    if (ev.pointerType !== 'touch' && bagCard(ev.target)) turnGun(bagCard(ev.target));
});
document.addEventListener('pointerout', (ev) => {
    const card = bagCard(ev.target);
    if (card && !card.contains(ev.relatedTarget) && card.contains(turning?.view.img)) stopTurn();
});
