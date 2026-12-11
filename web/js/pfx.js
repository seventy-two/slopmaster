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
 * plays with reduced motion.
 *
 * `?pfx=<category/name>` in the address plays one in the middle of the window.
 */

const mods = new Map();

/** At most this many effects play at once; more are dropped. */
export const MAX_LIVE = 8;
let live = 0;

export const reduced = () => matchMedia('(prefers-reduced-motion: reduce)').matches;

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
export function play(id, at, { anchor, dx = 0, dy = 0, px = 2, delay = 0, speed = 1, hold = false, ...options } = {}) {
    const handle = { stopped: false, stop() { this.stopped = true; } };
    if (reduced() || !at) return handle;
    setTimeout(() => load(id).then(([mod, core]) => {
        const p = pointOf(at, anchor);
        if (!p || handle.stopped || (!hold && live >= MAX_LIVE)) return;
        if (!hold) live++;
        const { meta } = mod;
        const [W, H] = meta.size, [OX, OY] = meta.origin;
        const fx = core.createFx(mod, { x: OX, y: OY, ...(meta.actor ? { actor: NO_ACTOR } : {}), ...options });
        const frame = core.createFrame(W, H);
        const canvas = document.createElement('canvas');
        canvas.className = 'pfx';
        canvas.setAttribute('aria-hidden', 'true');
        canvas.dataset.pfx = id;
        canvas.width = W;
        canvas.height = H;
        Object.assign(canvas.style, {
            width: `${W * px}px`, height: `${H * px}px`,
            left: `${p.x + dx - OX * px}px`, top: `${p.y + dy - OY * px}px`,
        });
        document.body.append(canvas);
        const ctx = canvas.getContext('2d');
        const img = ctx.createImageData(W, H);
        let last = performance.now(), age = 0, stopping = false;
        const tick = (now) => {
            if (handle.stopped && !stopping) {
                stopping = true;
                fx.stop();
            }
            // Stay on the element as the page scrolls. If it's gone (a card
            // rebuilt), a one-shot plays out where it was; a held one fades.
            const q = at instanceof Element ? pointOf(at, anchor) : null;
            if (q) {
                canvas.style.left = `${q.x + dx - OX * px}px`;
                canvas.style.top = `${q.y + dy - OY * px}px`;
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
if (test) addEventListener('load', () => play(test, { x: innerWidth / 2, y: innerHeight / 2 }));
