/** Small helpers every part of the page uses: no state, no imports. */
export const $ = (sel, root = document) => root.querySelector(sel);
export const fmt = (n) => Math.round(Number(n)).toLocaleString('en-GB');

/** short is a big number made compact: 9,500, 134k, 34.7M, 245M, 1.2B. */
export function short(n) {
    const v = Math.round(Number(n)), a = Math.abs(v);
    if (a < 10000) return fmt(v);
    for (const [d, s] of [[1e12, 'T'], [1e9, 'B'], [1e6, 'M'], [1e3, 'k']]) {
        if (a < d) continue;
        const x = v / d, ax = Math.abs(x);
        return `${ax >= 100 ? Math.round(x) : ax >= 10 ? x.toFixed(1).replace(/\.0$/, '') : x.toFixed(2).replace(/\.?0+$/, '')}${s}`;
    }
    return fmt(v);
}

/** short1 is short with one decimal place at every size: 243.7k, 2.4M. */
function short1(n) {
    const v = Number(n), a = Math.abs(v);
    if (a < 10000) return fmt(v);
    const units = [[1e3, 'k'], [1e6, 'M'], [1e9, 'B'], [1e12, 'T']];
    let i = units.findLastIndex(([d]) => a >= d);
    // 999,960 rounds to 1000.0k: show it as 1M instead.
    if (i < units.length - 1 && Math.abs(v / units[i][0]) >= 999.95) i++;
    return `${(v / units[i][0]).toFixed(1).replace(/\.0$/, '')}${units[i][1]}`;
}

/** dpcText is a DPC or average for a weapon: two decimals when small, compact when big. */
export const dpcText = (n) => (n >= 100 ? short1(n) : n.toFixed(2));

/** inView says whether an element is (mostly) on screen. */
export function inView(e) {
    const r = e?.getBoundingClientRect();
    return !!r && r.height > 0 && r.bottom > 40 && r.top < innerHeight - 40;
}

/** el makes an element with a class and text. */
export function el(tag, cls, text) {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text != null) e.textContent = text;
    return e;
}

export function ago(unix) {
    const s = Math.max(0, Date.now() / 1000 - unix);
    if (s < 60) return 'just now';
    if (s < 3600) return `${Math.floor(s / 60)} min ago`;
    if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
    return `${Math.floor(s / 86400)} d ago`;
}

/** nums fills e with text, its numbers in the number font (Rajdhani, --num-font). */
export function nums(e, text) {
    e.replaceChildren();
    for (const part of String(text).split(/(\d[\d,.]*)/)) {
        if (part) e.append(/^\d/.test(part) ? el('span', 'num', part) : part);
    }
    return e;
}
export const SELL_CONFIRM_MS = 4000;

/** clock is "0:42" for 42 seconds. */
export const clock = (secs) => `${Math.floor(secs / 60)}:${String(secs % 60).padStart(2, '0')}`;

/** confirmTwice: the first press asks (the button shows `ask`), a second within 4 s does it. */
export function confirmTwice(b, ask, go) {
    if (b.classList.contains('armed')) {
        go();
        return;
    }
    const was = b.textContent;
    b.classList.add('armed');
    nums(b, ask);
    setTimeout(() => {
        b.classList.remove('armed');
        nums(b, was);
    }, SELL_CONFIRM_MS);
}

/** timeLeft is a short "7 min" or "1 h 50 min". */
export function timeLeft(secs) {
    const m = Math.ceil(secs / 60);
    return m < 60 ? `${m} min` : `${Math.floor(m / 60)} h${m % 60 ? ` ${m % 60} min` : ''}`;
}

/**
 * syncLoops puts every looping CSS animation (the glow round an Ultimate, the
 * shine) on one clock, the page's. A card rebuilt by a redraw then carries on
 * where the old one was instead of starting its glow again. Call it after
 * rebuilding part of the page; paused loops (html.still) are left alone.
 */
export function syncLoops() {
    for (const a of document.getAnimations?.() || []) {
        if (a.animationName && a.playState === 'running' && a.startTime !== 0
            && a.effect.getTiming().iterations === Infinity) a.startTime = 0;
    }
}
export function live() { return document.visibilityState === 'visible'; }
