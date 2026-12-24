/**
 * The phone page (24 Dec 2026, the user: "tap in, see everything at a glance,
 * then tap out"): the Fight tab fits both bosses, your health and your new
 * drops on one screen. What's folded away opens with each card's arrow, and
 * the other pages are behind Menu. Its styles are in phone.css.
 */
import { $, el, fmt, nums } from './util.js';
import { state } from './state.js';
import { icon } from './items.js';
import { view } from './help.js';
import { phone, setPhoneTab } from './page.js';

/* ---- Menu: the other pages, Ed Mode and Log out ---- */

const menu = $('#menu');
function openMenu(on) {
    document.body.classList.toggle('menu-open', on);
    menu.setAttribute('aria-expanded', String(on));
}
menu.addEventListener('click', () => openMenu(!document.body.classList.contains('menu-open')));
$('.views').addEventListener('click', (ev) => { if (ev.target.closest('a')) openMenu(false); });

/* ---- Cards that open out: the bosses, you, and today's jobs ---- */

const OPEN_KEY = 'slop:phone-open';
let open;
try { open = new Set(JSON.parse(localStorage.getItem(OPEN_KEY) || '[]')); } catch { open = new Set(); }

for (const b of document.querySelectorAll('.unfold')) {
    const box = document.getElementById(b.getAttribute('aria-controls'));
    const show = () => {
        box.classList.toggle('unfolded', open.has(box.id));
        b.setAttribute('aria-expanded', String(open.has(box.id)));
    };
    b.addEventListener('click', () => {
        if (!open.delete(box.id)) open.add(box.id);
        try { localStorage.setItem(OPEN_KEY, JSON.stringify([...open])); } catch { /* not kept */ }
        show();
    });
    show();
}

/* ---- New drops: what bosses and chat gave you since you last looked ---- */

const SEEN_KEY = 'slop:drops-seen';
/** Away for less than this (seconds) and it's still the same visit. */
const SAME_VISIT = 120;
const SHOWN = 12;
const now = () => Date.now() / 1000;

let since = Number(localStorage.getItem(SEEN_KEY)) || 0;
let left = 0;
function leave() {
    left = now();
    if (state?.me) localStorage.setItem(SEEN_KEY, String(Math.floor(left)));
}
addEventListener('pagehide', leave);
document.addEventListener('visibilitychange', () => {
    if (document.hidden) leave();
    else if (left && now() - left > SAME_VISIT) {
        since = left;
        if (state) drawDrops(state);
    }
});

/** Things you did yourself (bought, opened, melted, took back) aren't drops. */
const YOURS = /shop|Melting Pot|Exchange|refund|Chest|Crate|Pack|Extractor/i;

let entries = null, whose = '', asked = '';

/** drawDrops fetches your timeline when something of yours has changed, and draws the card. */
export async function drawDrops(st) {
    const me = st.me;
    $('#drops').hidden = !me;
    if (!me || !phone()) return;
    if (whose !== me.id) entries = null;
    whose = me.id;
    fill();
    const key = JSON.stringify([me.id, me.boss.idx, st.raid.idx, Math.max(0, ...me.items.map((i) => i.id))]);
    if (key === asked) return;
    asked = key;
    try {
        const r = await fetch('/api/timeline?n=100', { cache: 'no-store' });
        if (!r.ok) throw new Error(r.status);
        const got = await r.json();
        if (asked !== key) return; // a newer fetch is on its way
        entries = got.entries;
        fill();
    } catch {
        if (asked === key) asked = ''; // try again at the next redraw
    }
}

/** gathered adds up the drops of some entries: guns and pets first, the rarest first, then the newest. */
function gathered(from) {
    const all = new Map();
    for (const e of from) {
        for (const d of e.drops) {
            const was = all.get(d.item + d.rarity);
            if (was) was.n += d.n;
            else all.set(d.item + d.rarity, { ...d });
        }
    }
    const gear = (d) => d.kind === 'weapon' || d.kind === 'pet';
    return [...all.values()].sort((a, b) => gear(b) - gear(a) || (gear(a) ? b.rarity - a.rarity : 0));
}

/** ago is how long since a time, in one short piece. */
function ago(at) {
    const m = Math.max(1, Math.round((now() - at) / 60));
    return m < 60 ? `${m} min` : m < 2880 ? `${Math.round(m / 60)} h` : `${Math.round(m / 1440)} days`;
}

function fill() {
    const list = $('#drops-list'), tag = $('#drops-tag'), title = $('#drops-title');
    const drops = (entries || []).filter((e) => e.drops?.length && (e.kill || !YOURS.test(e.source || '')));
    const fresh = since ? drops.filter((e) => e.at > since) : [];
    // Nothing since you last looked (or your first look): the last few.
    const what = gathered(fresh.length ? fresh : drops.slice(0, 5));
    const n = what.reduce((a, d) => a + d.n, 0);
    title.textContent = fresh.length ? 'New drops' : 'Latest drops';
    nums(tag, fresh.length ? `${fmt(n)} in ${ago(since)}` : since && entries ? 'Nothing new' : '');
    if (!what.length) {
        list.replaceChildren(el('li', 'empty', entries ? 'Nothing yet. Kill bosses for loot.' : 'Loading…'));
        return;
    }
    const rows = what.slice(0, SHOWN).map((d) => {
        const li = el('li', d.kind === 'weapon' || d.kind === 'pet' ? `gear r${d.rarity}` : '');
        const pic = icon(d, 1, true);
        if (pic) li.append(pic);
        li.append(el('span', 'name', d.item));
        if (d.n > 1) li.append(nums(el('span', 'x'), `×${fmt(d.n)}`));
        return li;
    });
    if (what.length > SHOWN) {
        const li = el('li', 'rest');
        const b = nums(el('button'), `+${fmt(what.length - SHOWN)} more`);
        b.addEventListener('click', showAll);
        li.append(b);
        rows.push(li);
    }
    list.replaceChildren(...rows);
}

/** showAll opens your own timeline on the Feed tab. */
function showAll() {
    setPhoneTab('feed');
    $('#feed-tabs [data-feed="you"]').click();
}
$('#drops-all').addEventListener('click', showAll);

addEventListener('hashchange', () => { if (view() !== 'game') openMenu(false); });
