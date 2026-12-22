/**
 * The Vorpal cut-in (22 Dec 2026, the user): your own Vorpal plays in front
 * of the whole page. Your gun whirls in, fires a blade of light across the
 * window, and the boss comes apart along the cut. It never takes a click,
 * plays one at a time, and not with reduced motion.
 */
import { el, fmt, short } from './util.js';
import { reduced } from './pfx.js';
import { heatOf, spriteOf } from './items.js';
import { bossSVG } from './sprite.js';
import { VORPAL_BLAST, glow, gunSheet } from './gunart.js';

const GW = 104, GH = 72; // a frame of the gun's sheet
const RED = ['#6a0616', '#a80d1c', '#e0202a', '#ff4a36', '#ff8a5a', '#ffd0b0', '#ffffff'];
const BLAST = VORPAL_BLAST, HIT = BLAST + 260, STOP = 110, END = 2700;
/** Which way the cut runs: up to the right. */
const SLOPE = -0.42;

const ease = (u) => 1 - Math.pow(1 - Math.min(1, Math.max(0, u)), 3);
const clamp = (u) => Math.min(1, Math.max(0, u));

function picture(src) {
    const img = new Image();
    img.src = src;
    return img.decode().then(() => img).catch(() => null);
}

/** cutBoss splits a boss picture along the cut: its two halves and its white silhouette. */
function cutBoss(img) {
    const make = (paint) => {
        const c = Object.assign(document.createElement('canvas'), { width: 64, height: 64 });
        const g = c.getContext('2d');
        g.imageSmoothingEnabled = false;
        g.drawImage(img, 0, 0, 64, 64);
        paint(g);
        return c;
    };
    const half = (above) => make((g) => {
        for (let x = 0; x < 64; x++) {
            const y = Math.round(32 + (x - 32) * SLOPE);
            if (above) g.clearRect(x, y, 1, 64); else g.clearRect(x, 0, 1, y);
            // The cut's edge glows.
            g.globalCompositeOperation = 'source-atop';
            g.fillStyle = RED[4];
            g.fillRect(x, above ? y - 1 : y, 1, 1);
            g.fillStyle = RED[2];
            g.fillRect(x, above ? y - 2 : y + 1, 1, 1);
            g.globalCompositeOperation = 'source-over';
        }
    });
    return { top: half(true), bottom: half(false), whole: make(() => {}),
        white: make((g) => { g.globalCompositeOperation = 'source-in'; g.fillStyle = '#fff'; g.fillRect(0, 0, 64, 64); }) };
}

/** crescent draws the blade, its leading edge at x, r tall each way. */
function crescent(g, x, y, r, thick) {
    for (let j = -r; j <= r; j++) {
        const k = 1 - (j / r) ** 2, front = Math.round(x + r * 0.55 * (1 - Math.sqrt(k))), w = Math.max(1, Math.round(thick * k));
        const lean = Math.round(j * -SLOPE);
        [[1, RED[1]], [0.72, RED[2]], [0.5, RED[3]], [0.3, RED[5]], [0.16, RED[6]]].forEach(([s, c]) => {
            g.fillStyle = c;
            g.fillRect(front + lean, y + j, Math.max(1, Math.round(w * s)), 1);
        });
    }
}

/** spriteName is the gun's file name (sniper-rifle), which its sheets share. */
const spriteName = (weapon) => spriteOf(weapon)?.match(/([a-z-]+)\.png$/)?.[1];

let playing = false;

/**
 * vorpalCut plays it. gun is the gun's type (its sprite's name), hot its heat
 * (0 to 1), boss a boss view, slain whether it dies of it, and lines what to
 * say under the title.
 */
export async function vorpalCut({ gun, hot = 0, boss, slain = true, mega = false, lines = [] }) {
    if (playing || reduced() || document.hidden || !gun) return;
    playing = true;
    const src = boss.sprite || `data:image/svg+xml,${encodeURIComponent(bossSVG().replace('<svg ', '<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64" fill="#8a8a96" '))}`;
    const [pic, img] = await Promise.all([gunSheet(gun, 'vorpal'), picture(src)]);
    if (!pic || !img) { playing = false; return; }
    const parts = cutBoss(img);

    // The whole window in big pixels; on a phone the gun and boss overlap a little.
    const tall = innerHeight > innerWidth, s = Math.max(1.5, tall ? innerWidth / 150 : Math.min(innerWidth / 236, innerHeight / 118));
    const W = Math.ceil(innerWidth / s), H = Math.ceil(innerHeight / s), my = Math.round(H * (tall ? 0.42 : 0.4));
    const bx = tall ? 2 : Math.round(W / 2 - 98), gx = tall ? W - GW + 8 : Math.round(W / 2 - 2), k = tall ? 1 : 1.25;
    const box = el('div', `vorpal-cut${mega ? ' mega' : ''}`), c = document.createElement('canvas');
    box.setAttribute('aria-hidden', 'true');
    c.width = W;
    c.height = H;
    Object.assign(c.style, { width: `${W * s}px`, height: `${H * s}px` });
    const say = el('div', 'vc-say');
    say.append(el('div', 'vc-title', mega ? 'Mega Vorpal!' : 'Vorpal!'), ...lines.map((l) => el('div', 'vc-line', l)));
    box.append(c, say);
    document.body.append(box);
    say.style.top = `${Math.min((my + 36) * s, innerHeight - say.offsetHeight - 18)}px`; // always inside the window
    const g = c.getContext('2d'), frame = Object.assign(document.createElement('canvas'), { width: GW, height: GH });
    const f = frame.getContext('2d', { willReadFrequently: true });
    g.imageSmoothingEnabled = false;
    const fade = f.createLinearGradient(8, 0, 26, 0);
    fade.addColorStop(0, 'transparent');
    fade.addColorStop(1, '#000');
    const bits = Array.from({ length: mega ? 90 : 60 }, (_, n) => {
        const a = (n * 2.399) % (Math.PI * 2), v = 26 + (n * 37) % 90;
        return { x: Math.cos(a) * v - 30, y: Math.sin(a) * v * 0.8 - 20, c: RED[3 + n % 4], w: n % 4 ? 1 : 2, d: 0.5 + ((n * 13) % 10) / 18 };
    });
    const from = performance.now();

    const draw = (now) => {
        const t = now - from;
        if (t >= END) {
            box.remove();
            playing = false;
            return;
        }
        // Time stops for a moment as the blade lands.
        const at = t < HIT ? t : Math.max(HIT, t - STOP), hit = at - HIT, landed = t >= HIT;
        box.style.opacity = Math.min(1, t / 140, (END - t) / 320);
        g.setTransform(1, 0, 0, 1, 0, 0);
        g.clearRect(0, 0, W, H);
        const quake = t > BLAST ? (landed ? 5 * Math.pow(1 - clamp((t - HIT) / 520), 2) : 1) : clamp(t / BLAST) * 0.8;
        g.translate(Math.round(Math.sin(t * 0.9) * quake), Math.round(Math.cos(t * 1.3) * quake));

        // A slanted band sweeps in behind them, streaked with speed.
        const open = ease(t / 260), tallness = Math.round((tall ? 44 : 47) * open);
        for (let x = -8; x < W + 8; x += 2) {
            const y = my + Math.round((x - W / 2) * -0.07);
            g.fillStyle = '#16040c';
            g.fillRect(x, y - tallness, 2, tallness * 2);
            g.fillStyle = RED[2];
            g.fillRect(x, y - tallness - 1, 2, 2);
            g.fillRect(x, y + tallness - 1, 2, 2);
        }
        for (let n = 0; n < 34; n++) {
            const y = ((n * 47) % 89) - 44, len = 14 + (n * 29) % 40, speed = 0.12 + ((n * 17) % 10) / 45;
            if (Math.abs(y) > tallness - 4) continue;
            const x = W + 50 - ((t * speed + n * 71) % (W + 110));
            g.fillStyle = n % 3 ? '#3a0a18' : RED[0];
            g.fillRect(Math.round(x), my + y + Math.round((x - W / 2) * -0.07), len, 1);
        }

        // The boss: slides in, goes white as it's hit, then comes apart.
        const b = Math.round(bx - (1 - ease((t - 80) / 320)) * 90), by = my - Math.round(32 * k), size = Math.round(64 * k);
        if (!landed) g.drawImage(parts.whole, b, by, size, size);
        else if (t - HIT < STOP) g.drawImage(parts.white, b, by, size, size);
        else if (slain) {
            const u = hit / 1000, drop = u * u * 26;
            g.drawImage(parts.bottom, b + Math.round(ease(u) * 5), by + Math.round(ease(u) * 5 + drop * 0.4), size, size);
            g.drawImage(parts.top, b - Math.round(ease(u) * 20), by - Math.round(ease(u * 1.4) * 9 - drop), size, size);
        } else g.drawImage(parts.whole, b - Math.round(8 * Math.pow(1 - clamp(hit / 500), 2)), by, size, size);

        // The gun, as hot as it was, cooling once it has fired.
        const i = Math.min(39, Math.floor(t / 55)), cool = hot * (1 - clamp((t - BLAST) / 1300));
        f.clearRect(0, 0, GW, GH);
        f.drawImage(pic, i * GW, 0, GW, GH, 0, 0, GW, GH);
        // Its own small shot fades out ahead of it: the big blade takes over.
        f.globalCompositeOperation = 'destination-in';
        f.fillStyle = fade;
        f.fillRect(0, 0, GW, GH);
        f.globalCompositeOperation = 'source-over';
        if (cool > 0.02) glow(f, cool, t < BLAST);
        const kick = t > BLAST ? 14 * Math.pow(1 - clamp((t - BLAST) / 600), 2) : 0;
        g.drawImage(frame, Math.round(gx + (1 - ease(t / 340)) * 130 + kick), my - Math.round(36 * k), Math.round(GW * k), Math.round(GH * k));

        // The blade: from the muzzle, through the boss, and out of the window.
        const cx = b + size / 2;
        if (t > BLAST && t < HIT + 260) {
            const u = (t - BLAST) / (HIT - BLAST), x = gx + 26 + (cx - gx - 26) * u, r = Math.round(18 + 22 * Math.min(1.5, u));
            crescent(g, Math.round(x), my, r, 15);
            if (mega) { crescent(g, Math.round(x + 16), my, Math.round(r * 0.8), 10); crescent(g, Math.round(x + 30), my, Math.round(r * 0.6), 7); }
        }
        if (landed) {
            // The line of the cut, thinning out.
            const wide = Math.max(0, 5 * (1 - (t - HIT) / 420));
            if (wide > 0.4) for (let x = -W; x < W; x++) {
                g.fillStyle = RED[wide > 2.4 ? 6 : 4];
                g.fillRect(Math.round(cx) + x, Math.round(my + x * SLOPE - wide / 2), 1, Math.ceil(wide * (1 - Math.abs(x) / W)));
            }
            const u = Math.max(0, hit) / 1000;
            for (const p of bits) {
                if (u > p.d) continue;
                g.fillStyle = p.c;
                g.fillRect(Math.round(cx + p.x * u * 1.9), Math.round(my + p.y * u * 1.7 + 95 * u * u), p.w, p.w);
            }
            say.classList.add('on');
        }
        g.setTransform(1, 0, 0, 1, 0, 0);
        requestAnimationFrame(draw);
    };
    requestAnimationFrame(draw);
}

/**
 * vorpalMoment plays the cut-in for one of your own hits: prev is the page's
 * state before it, for the boss that was up and how long you'd waited.
 */
export function vorpalMoment(prev, st, h) {
    const weapon = prev?.me?.items.find((i) => i.equipped && i.kind === 'weapon');
    if (!weapon || !st.me) return;
    const mega = (h.special || []).includes('megavorpal');
    const dry = mega ? weapon.mega_dry : weapon.vorpal_dry, full = mega ? 300 : 200;
    const down = st.me.boss.idx - prev.me.boss.idx, own = down > 0;
    const lines = [];
    if (dry > full) lines.push(`${(dry / full).toFixed(1)}× after ${fmt(dry)} messages`);
    const did = [own && (down === 1 ? `${prev.me.boss.name} is down` : `${fmt(down)} bosses down`), h.raid > 0 && `${short(h.raid)} to the raid boss`].filter(Boolean);
    if (did.length) lines.push(did.join(' · '));
    vorpalCut({ gun: spriteName(weapon), hot: heatOf(weapon), boss: own ? prev.me.boss : prev.raid, slain: own || st.raid.idx > prev.raid.idx, mega, lines });
}

// ?pfx=vorpal or ?pfx=megavorpal plays it with your own gun, to see it without the wait.
const test = new URLSearchParams(location.search).get('pfx');
/** previewVorpal plays the test cut-in once, when the address asks for it. */
let previewed = false;
export function previewVorpal(st) {
    if (previewed || !/^(mega)?vorpal$/.test(test || '') || !st.me) return;
    previewed = true;
    const weapon = st.me.items.find((i) => i.equipped && i.kind === 'weapon');
    if (weapon) setTimeout(() => vorpalCut({ gun: spriteName(weapon), hot: heatOf(weapon), boss: st.me.boss, mega: test === 'megavorpal', lines: ['Just a preview'] }), 600);
}
