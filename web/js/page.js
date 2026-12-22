/** The page around the cards: phone tabs, the HUD strip, title, favicon and logo. */
import { reduced } from './pfx.js';
import { $, dpcText, el, fmt, live, short } from './util.js';
import { knownItems, state } from './state.js';
import { closePin } from './tips.js';
import { icon } from './items.js';
import { drawBag, unseen } from './gear.js';
import { eventLine } from './feed.js';
import { view } from './help.js';
import { castOf } from './season.js';

/* ---- Phones: the bottom tab bar (U17) ---- */

/** Phones (under 700 px) show one part of the game at a time. */
const phoneMQ = matchMedia('(max-width: 699px)');
export const phone = () => phoneMQ.matches;
const PHONE_TAB_KEY = 'slop:phone-tab';
/** The newest boss event you've seen on the Feed tab. */
const FEED_KEY = 'slop:feed-seen';

/** Which tab each part of the game is on (Gear's worn weapon is on Fight, its bag on Bag). */
export const TAB_OF = {
    raid: 'fight', mine: 'fight', you: 'fight', gear: 'fight', slots: 'fight',
    'bag-title': 'bag', bag: 'bag',
    shop: 'shop', exchange: 'shop',
    feed: 'feed', events: 'feed', kills: 'feed', hits: 'feed',
    'players-title': 'players', players: 'players',
};

/** setPhoneTab shows one tab on a phone; it's remembered, and the page goes back to its top. */
export function setPhoneTab(tab, scroll = true) {
    if (state && !state.me && tab === 'bag') tab = 'fight';
    const was = document.body.dataset.tab;
    document.body.dataset.tab = tab;
    localStorage.setItem(PHONE_TAB_KEY, tab);
    document.querySelectorAll('#tabbar [data-tab]').forEach((b) => {
        if (b.dataset.tab === tab) b.setAttribute('aria-current', 'page');
        else b.removeAttribute('aria-current');
    });
    if (was !== tab) {
        closePin();
        if (scroll && phone()) scrollTo(0, 0);
    }
    if (tab === 'feed' && state?.events.length) localStorage.setItem(FEED_KEY, String(state.events[0].id));
    if (tab === 'bag' && state?.me) drawBag(state.me); // looking at it clears the dots
    if (state) {
        drawHud(state, null);
        markTabs();
        markMore();
    }
}
document.querySelectorAll('#tabbar [data-tab]').forEach((b) => {
    b.addEventListener('click', () => setPhoneTab(b.dataset.tab));
});
setPhoneTab(localStorage.getItem(PHONE_TAB_KEY) || 'fight', false);
phoneMQ.addEventListener('change', () => {
    closePin();
    if (state) drawHud(state, null);
});

/**
 * markTabs puts a red count on the phone's tabs: Bag for loot you haven't
 * looked at, Feed for boss attacks on you since you last looked.
 */
export function markTabs() {
    const set = (tab, n) => {
        const b = $(`#tabbar [data-tab="${tab}"] .badge`);
        if (!b) return;
        b.textContent = n ? fmt(n) : '';
        b.hidden = !n;
    };
    set('bag', document.body.dataset.tab === 'bag' ? 0 : unseen.size);
    const me = state?.me;
    if (document.body.dataset.tab === 'feed' && state?.events.length) localStorage.setItem(FEED_KEY, String(state.events[0].id));
    const seen = Number(localStorage.getItem(FEED_KEY) || 0);
    set('feed', me ? state.events.filter((e) => e.id > seen && eventLine(e, me).mine).length : 0);
    document.querySelectorAll('#tabbar [data-me]').forEach((b) => { b.hidden = !me; });
}

/* ---- The HUD strip along the bottom (U9) ---- */

/** Whether the raid card is on screen: the strip shows only once it isn't. */
let raidInView = true;
new IntersectionObserver(([e]) => {
    raidInView = e.isIntersecting;
    if (state) drawHud(state, null);
}).observe($('#raid'));

/** hudBar fills one of the strip's gauges. */
function hudBar(cell, value, frac, label) {
    $('[data-v]', cell).textContent = value;
    $('[data-b]', cell).style.width = `${Math.max(0, Math.min(1, frac)) * 100}%`;
    if (label !== undefined) $('[data-l]', cell).textContent = label;
}

/**
 * drawHud fills the fixed strip along the bottom: your HP and adrenaline,
 * the raid boss's bar with her next attack's tick, your boss's bar and your
 * gun with its DPC. Logged in only, and only while the raid card is out of
 * view (in the Game view; on a phone, any tab but Fight). A hit flashes it.
 */
export function drawHud(st, prev) {
    const hud = $('#hud');
    const me = st.me;
    const phoneTab = document.body.dataset.tab;
    const show = !!me && view() === 'game' && (phone() ? phoneTab && phoneTab !== 'fight' : !raidInView);
    hud.hidden = !show;
    document.body.classList.toggle('has-hud', show);
    if (!show) return;
    const hp = $('.hp', hud);
    hudBar(hp, me.out ? 'Out' : fmt(me.hp), me.out ? 0 : me.hp / me.max_hp);
    hp.classList.toggle('low', me.hp / me.max_hp < 0.25);
    const cap = me.max_adrenaline || 100;
    hudBar($('.ad', hud), fmt(Math.floor(Math.min(cap, me.adrenaline))), me.adrenaline / cap);
    const r = st.raid, left = Math.max(0, r.hp - r.dmg);
    const raid = $('.raid', hud);
    hudBar(raid, short(left), left / r.hp, `Raid · ${r.name}`);
    const c = castOf(r.name);
    raid.style.setProperty('--sig', c?.colour || 'var(--hp)');
    const tick = $('[data-t]', raid);
    const next = st.threat?.next_pct;
    tick.hidden = !next || st.threat.arrives;
    if (next) tick.style.left = `${next}%`;
    const b = me.boss, bl = Math.max(0, b.hp - b.dmg);
    hudBar($('.mine', hud), short(bl), bl / b.hp, `Boss ${fmt(b.idx + 1)} · ${b.name}`);
    const gun = me.items.find((i) => i.equipped && i.kind === 'weapon');
    const g = $('.gun', hud);
    g.hidden = !gun;
    if (gun) {
        const art = icon(gun, 1, true);
        const img = $('[data-g]', g);
        if (art && img.getAttribute('src') !== art.getAttribute('src')) img.src = art.getAttribute('src');
        $('[data-v]', g).textContent = gun.dpc ? dpcText(gun.dpc) : '?';
    }
    // A hit on you flashes the strip, so an attack can't go unnoticed in the bag.
    if (prev?.me && me.hp < prev.me.hp && !prev.me.out && !reduced()) {
        hud.classList.remove('hurt');
        void hud.offsetWidth;
        hud.classList.add('hurt');
    }
}

/** The side column's lists that scroll inside their card (wide screens). */
const SCROLLERS = ['.feed-body', '.exchange-body'];

/** markMore fades the bottom of a side list while there's more to scroll to,
 * so a cut-off line reads as "more below" rather than a broken card. */
export function markMore() {
    for (const s of SCROLLERS) {
        const e = $(s);
        if (e) e.classList.toggle('more', e.scrollHeight - e.scrollTop - e.clientHeight > 2);
    }
}
for (const s of SCROLLERS) $(s)?.addEventListener('scroll', markMore, { passive: true });
addEventListener('resize', markMore);
// The right column is often taller than the window: it scrolls with the page
// until its end is in view and stays there (styles.css uses its height).
new ResizeObserver(([e]) => e.target.style.setProperty('--side-h', `${e.target.offsetHeight}px`)).observe($('.side'));

/**
 * The tab title and icon show the fight (U23): "Rei Kurogane 62% ·
 * Slopmaster" (or "Knocked out · Slopmaster" when you are), a dot while new
 * loot waits unseen, and the raid boss's head as the icon.
 */
let lootDot = false;
export function drawTitle(st, prev) {
    if (prev && st.me && knownItems && st.me.items.some((i) => !knownItems.has(i.id)) && !(live() && document.hasFocus())) lootDot = true;
    const left = Math.max(0, st.raid.hp - st.raid.dmg) / st.raid.hp;
    const fight = st.me?.out ? 'Knocked out' : `${st.raid.name} ${Math.ceil(left * 100)}%`;
    document.title = `${lootDot ? '● ' : ''}${fight} · Slopmaster`;
    drawFavicon(st.raid.sprite);
}

/** drawFavicon makes the tab's icon the raid boss's head: a 32 px crop of her sprite's top middle. */
let faviconFor = '';
function drawFavicon(src) {
    if (!src || src === faviconFor) return;
    faviconFor = src;
    const img = new Image();
    img.onload = () => {
        if (faviconFor !== src) return;
        const c = Object.assign(document.createElement('canvas'), { width: 32, height: 32 });
        const ctx = c.getContext('2d');
        ctx.imageSmoothingEnabled = false;
        // Her head: the sprite's top half, middle third, found from its opaque pixels.
        const w = img.naturalWidth, h = img.naturalHeight;
        const probe = Object.assign(document.createElement('canvas'), { width: w, height: h }).getContext('2d');
        probe.drawImage(img, 0, 0);
        const px = probe.getImageData(0, 0, w, h).data;
        let top = 0;
        find: for (; top < h; top++) for (let x = 0; x < w; x++) if (px[(top * w + x) * 4 + 3] > 40) break find;
        let sx = 0, n = 0; // the middle of her top rows
        for (let y = top; y < Math.min(h, top + Math.ceil(h / 4)); y++) {
            for (let x = 0; x < w; x++) if (px[(y * w + x) * 4 + 3] > 40) { sx += x; n++; }
        }
        const size = Math.round(Math.min(w, h) * 0.45);
        const cx = n ? sx / n : w / 2;
        const x0 = Math.max(0, Math.min(w - size, Math.round(cx - size / 2)));
        const y0 = Math.max(0, Math.min(h - size, top - Math.round(size * 0.05)));
        ctx.drawImage(img, x0, y0, size, size, 0, 0, 32, 32);
        let link = $('link[rel="icon"]');
        if (!link) {
            link = el('link');
            link.rel = 'icon';
            document.head.append(link);
        }
        link.type = 'image/png';
        link.href = c.toDataURL('image/png');
    };
    img.src = src;
}
addEventListener('focus', () => {
    if (!lootDot || !state) return;
    lootDot = false;
    drawTitle(state, null);
});

/**
 * fitLogo sizes the title art from the picture itself: pixel art shown at a
 * whole multiple (2x for art up to 300 px wide, like the 222 x 107 Season
 * Three title), so a new title of another shape needs no change to the page.
 * CSS still shrinks it to fit a narrow window.
 */
export function fitLogo() {
    const img = $('#logo');
    const fit = () => {
        if (!img.naturalWidth) return;
        const k = Math.max(1, Math.floor(600 / img.naturalWidth));
        img.width = img.naturalWidth * Math.min(k, 2);
        img.height = img.naturalHeight * Math.min(k, 2);
    };
    if (img.complete) fit();
    else img.addEventListener('load', fit, { once: true });
}
