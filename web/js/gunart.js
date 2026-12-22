/**
 * The guns' moving pictures (22 Dec 2026): every gun is a small 3D model,
 * drawn ahead of time as pixel art. The still sprite stays in the page and
 * keeps the layout; a canvas over it plays a sheet from sprites/guns-anim:
 * the worn gun idles and fires on your messages, any other turns while you
 * point at it. Nothing plays with reduced motion.
 */
import { inView } from './util.js';
import { reduced } from './pfx.js';

/** A frame's size, and where the 64 px sprite's box sits in it. The rest is room for shots. */
const W = 104, H = 72, BOX = 64, OX = 26, OY = 4;
/** Each sheet's frame count and milliseconds a frame. */
const SHEETS = { idle: [24, 90], fire: [16, 60], crit: [22, 55], turn: [48, 60] };
/** The frame of the turn nearest the angled sprite, so a turn starts where the sprite is. */
const TURN_FROM = 5;

const sheets = new Map();
/** sheet loads one gun's sheet, once. */
function sheet(gun, kind) {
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

function show({ c, img, place }, pic, frame) {
    place(); // the card may have been resized
    const g = c.getContext('2d');
    g.clearRect(0, 0, W, H);
    g.drawImage(pic, frame * W, 0, W, H, 0, 0, W, H);
    img.classList.add('playing'); // the still hides once there's something over it
}

/* ---- The worn gun ---- */

let worn = null; // { gun, view, shot: { kind, from } | null, timer }

/** wearGun starts the worn gun's idle over its sprite (after every redraw of the gear). */
export function wearGun(img) {
    const shot = worn?.shot, before = worn?.gun;
    clearTimeout(worn?.timer);
    worn = null;
    const gun = img && gunOf(img);
    if (!gun || reduced()) return;
    worn = { gun, view: overlay(img), shot: before === gun ? shot : null };
    for (const k of ['idle', 'fire', 'crit']) sheet(gun, k);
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
        const pic = await sheet(w.gun, kind);
        if (worn !== w) return; // redrawn while it loaded
        if (pic) show(w.view, pic, frame);
    }
    w.timer = setTimeout(tick, kind === 'idle' && paused ? 500 : SHEETS[kind][1], w);
}

/** fireGun fires the worn gun, for one of your messages: bigger for a crit. */
export function fireGun(crit, delay = 0) {
    setTimeout(() => {
        if (!worn || document.hidden || !inView(worn.view.img)) return;
        worn.shot = { kind: crit ? 'crit' : 'fire', from: performance.now() };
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
    const pic = await sheet(gun, 'turn');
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

// The bag's full cards turn their gun while the mouse is over them.
const bagCard = (e) => e?.closest?.('#bag .item');
document.addEventListener('pointerover', (ev) => {
    if (ev.pointerType !== 'touch' && bagCard(ev.target)) turnGun(bagCard(ev.target));
});
document.addEventListener('pointerout', (ev) => {
    const card = bagCard(ev.target);
    if (card && !card.contains(ev.relatedTarget) && card.contains(turning?.view.img)) stopTurn();
});
