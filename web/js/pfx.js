/**
 * Pixel art effects from pixelfx (github.com/patch-gg/pixelfx, MIT; a copy of
 * its core and the effects used here is in /pixelfx/, licence included),
 * played over the page: a hit on a boss, a kill, a loot drop. Adapted from
 * relic's pfx.js.
 *
 * Each effect is drawn at its own small pixel size on a canvas, scaled up with
 * `image-rendering: pixelated`, over the element it plays on, following it
 * every frame as the page scrolls or shifts; the canvas removes itself when
 * the effect ends. Effects never take a click, and nothing
 * plays with reduced motion or in Ed Mode.
 *
 * `?pfx=<category/name>` in the address plays one in the middle of the window.
 */

const mods = new Map();

/** At most this many effects play at once; more are dropped, except `must` ones. */
export const MAX_LIVE = 8;
let live = 0;

/** ed says whether Ed Mode is on: no motion and fewer updates, to save battery (22 Dec 2026, the user's ask; set in index.html before anything draws). */
export const ed = () => document.documentElement.classList.contains('ed');
export const reduced = () => ed() || matchMedia('(prefers-reduced-motion: reduce)').matches;

function load(id) {
    if (!mods.has(id)) mods.set(id, Promise.all([import(`/pixelfx/fx/${id}.js`), import('/pixelfx/core/index.js')]));
    return mods.get(id);
}

/** preload fetches effects ahead of time, so the first one isn't late. */
export function preload(...ids) {
    if (!reduced()) ids.forEach((id) => load(id).catch(() => {}));
}

/**
 * A stand-in character with nothing in it, for effects that act on a body
 * (Vorpal's scythe, the level-up glow): they play over a boss sprite or a
 * card instead, so only their light and strokes show. From relic.
 */
const NO_ACTOR = Object.freeze({
    mask: { w: 1, h: 1, data: new Uint8Array(1) },
    pixels: new Uint32Array(1),
    x: 0, y: -1, w: 1, h: 1, k: 2,
    head: [0, -40], chest: [0, -26], eyes: [],
});

/** pointOf is the middle of an element (or `anchor` fractions of its box), or {x, y} as given. */
function pointOf(at, anchor = [0.5, 0.5]) {
    if (!(at instanceof Element)) return at;
    const r = at.getBoundingClientRect();
    if (!at.isConnected || (r.width === 0 && r.height === 0)) return null;
    return { x: r.left + r.width * anchor[0], y: r.top + r.height * anchor[1] };
}

/**
 * play runs effect `id` with its origin on `at` (an element or {x, y} in
 * window coordinates). Options: `anchor`, `dx`/`dy` (CSS px), `px` (CSS px
 * per effect pixel), `delay` (ms), `speed`, and anything the effect takes
 * (`palette`, `flip`, `seed`...).
 *
 * `hold: true` keeps a looping effect going (past the usual 8 s cap) until
 * the handle play returns is stopped: `stop()` lets it fade out, as does its
 * element going away. Held effects don't count towards MAX_LIVE.
 */
const sprites = new Map();

/**
 * sprite loads one of the page's pictures as pixels (size x size, nearest
 * neighbour) for effects that draw the game's own sprites.
 */
export function sprite(src, size = 32) {
    const key = `${src}@${size}`;
    if (!sprites.has(key)) {
        sprites.set(key, new Promise((resolve, reject) => {
            const img = new Image();
            img.onload = () => {
                const c = Object.assign(document.createElement('canvas'), { width: size, height: size });
                const ctx = c.getContext('2d');
                ctx.imageSmoothingEnabled = false;
                ctx.drawImage(img, 0, 0, size, size);
                resolve({ w: size, h: size, px: new Uint32Array(ctx.getImageData(0, 0, size, size).data.buffer) });
            };
            img.onerror = reject;
            img.src = src;
        }));
    }
    return sprites.get(key);
}

/**
 * pin marks a spot on the page (`anchor` fractions of `el`'s box, as it is
 * now) that outlives the element: the bag is rebuilt after every action, and
 * an effect anchored on a tile that has gone would not play. The pin scrolls
 * with the page and removes itself.
 */
export function pin(el, anchor = [0.5, 0.5]) {
    const r = el.getBoundingClientRect();
    const i = document.createElement('i');
    i.className = 'pfx-pin';
    Object.assign(i.style, { position: 'absolute', width: '1px', height: '1px', pointerEvents: 'none',
        left: `${r.left + r.width * anchor[0] + scrollX}px`, top: `${r.top + r.height * anchor[1] + scrollY}px` });
    document.body.append(i);
    setTimeout(() => i.remove(), 10000);
    return i;
}

/**
 * `must: true` plays past the MAX_LIVE cap (arrivals, kills, loot: the rare
 * moments, which would otherwise lose out to a burst of plain hits).
 * `keep: true` keeps the canvas inside the window.
 * One-shots that would start well outside the window don't play at all.
 */
export function play(id, at, { anchor, dx = 0, dy = 0, px = 2, delay = 0, speed = 1, hold = false, keep = false, must = false, ...options } = {}) {
    const handle = { stopped: false, stop() { this.stopped = true; } };
    if (reduced() || !at) return handle;
    setTimeout(() => load(id).then(([mod, core]) => {
        const p = pointOf(at, anchor);
        if (!p || handle.stopped || (!hold && !must && live >= MAX_LIVE)) return;
        const { meta } = mod;
        const [W, H] = meta.size, [OX, OY] = meta.origin;
        if (!hold && (p.y < -H * px || p.y > innerHeight + H * px)) return; // nobody would see it
        if (!hold) live++;
        // keep: the canvas stays inside the window, so a wide effect isn't cut off at a phone's edge
        const inX = (x) => (keep ? Math.max(4, Math.min(innerWidth - W * px - 4, x)) : x);
        const inY = (y) => (keep ? Math.max(4, y) : y);
        // how far the edge pushed it (effect pixels): an effect that takes `nudge` keeps its subject on the anchor
        const want = p.x + dx - OX * px, nudge = Math.round((want - inX(want)) / px);
        const fx = core.createFx(mod, { x: OX, y: OY, ...(meta.actor ? { actor: NO_ACTOR } : {}), ...(keep ? { nudge } : {}), ...options });
        const frame = core.createFrame(W, H);
        const canvas = document.createElement('canvas');
        canvas.className = 'pfx';
        canvas.setAttribute('aria-hidden', 'true');
        canvas.dataset.pfx = id;
        canvas.width = W;
        canvas.height = H;
        Object.assign(canvas.style, {
            width: `${W * px}px`, height: `${H * px}px`,
            left: `${inX(p.x + dx - OX * px)}px`, top: `${inY(p.y + dy - OY * px)}px`,
        });
        document.body.append(canvas);
        const ctx = canvas.getContext('2d');
        const img = ctx.createImageData(W, H);
        let last = performance.now(), age = 0, stopping = false, at0 = '';
        const tick = (now) => {
            if (handle.stopped && !stopping) {
                stopping = true;
                fx.stop();
            }
            // Stay on the element as the page scrolls. If it's gone (a card
            // rebuilt), a one-shot plays out where it was; a held one fades.
            const q = at instanceof Element ? pointOf(at, anchor) : null;
            if (q) {
                const left = `${inX(q.x + dx - OX * px)}px`, top = `${inY(q.y + dy - OY * px)}px`;
                if (left + top !== at0) { // only when it moved: saves a style change a frame
                    at0 = left + top;
                    canvas.style.left = left;
                    canvas.style.top = top;
                }
            } else if (hold && at instanceof Element) {
                handle.stopped = true;
            }
            const dt = Math.min(0.05, (now - last) / 1000) * speed; // a hidden tab doesn't skip it along
            last = now;
            age += dt;
            fx.update(dt);
            core.clearFrame(frame);
            fx.draw(frame);
            core.composite(frame, img.data, null);
            ctx.putImageData(img, 0, 0);
            // stop() fades a loop out, after which done() is true.
            if (fx.done() || (!hold && age > 8)) {
                canvas.remove();
                if (!hold) live--;
                return;
            }
            requestAnimationFrame(tick);
        };
        tick(last);
    }).catch(() => {}), delay);
    return handle;
}

const test = new URLSearchParams(location.search).get('pfx');
if (test && !/^(mega)?vorpal$/.test(test)) addEventListener('load', () => play(test, { x: innerWidth / 2, y: innerHeight / 2 }));
