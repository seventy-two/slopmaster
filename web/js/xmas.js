/**
 * Christmas: falling snow, while html.xmas is on (index.html sets it, xmas.css
 * is the rest of the look). It comes off by itself at the start of New
 * Year's Day, in a page left open too. The server puts the bosses' hats away then.
 * No snow falls in Ed Mode or with reduced motion.
 */
import { reduced } from './pfx.js';
import { live } from './util.js';

const END = Date.UTC(2027, 0, 1);
const root = document.documentElement;
const TICK = 50, PIXEL = 2; // 20 frames a second, in the page's pixel size

/** startSnow lets it snow, more on a bigger window. */
export function startSnow() {
    if (!root.classList.contains('xmas')) return;
    const over = setInterval(() => {
        if (Date.now() < END) return;
        clearInterval(over);
        root.classList.remove('xmas');
    }, 60 * 1000);
    if (reduced()) return;
    const c = document.createElement('canvas');
    c.id = 'snow';
    c.setAttribute('aria-hidden', 'true');
    document.body.append(c);
    const g = c.getContext('2d');
    let w = 0, h = 0, flakes = [];
    const fit = () => {
        w = c.width = Math.ceil(innerWidth / PIXEL);
        h = c.height = Math.ceil(innerHeight / PIXEL);
        const n = Math.max(30, Math.min(140, Math.round((innerWidth * innerHeight) / 14000)));
        flakes = Array.from({ length: n }, (_, i) => ({
            x: Math.random() * w, y: Math.random() * h, big: i % 3 === 0, v: 0.35 + Math.random() * 0.5, a: Math.random() * 6.3,
        }));
        // On light steel white alone wouldn't show.
        g.fillStyle = matchMedia('(prefers-color-scheme: dark)').matches ? '#e8f4ffb0' : '#7fa6c8b0';
    };
    fit();
    addEventListener('resize', fit);
    const timer = setInterval(() => {
        if (!root.classList.contains('xmas')) {
            clearInterval(timer);
            c.remove();
            return;
        }
        if (!live() || root.classList.contains('still')) return;
        g.clearRect(0, 0, w, h);
        for (const f of flakes) {
            f.a += 0.04;
            f.y += f.v * (f.big ? 1.3 : 1);
            f.x += Math.sin(f.a) * 0.25;
            if (f.y > h) { f.y = -2; f.x = Math.random() * w; }
            const s = f.big ? 2 : 1;
            g.fillRect(Math.round(f.x), Math.round(f.y), s, s);
        }
    }, TICK);
}
