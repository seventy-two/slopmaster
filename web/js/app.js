/**
 * The Slopmaster page: polls /api/state, draws the raid boss, your own boss,
 * your gear and the feed, and plays an effect for each new hit, kill and drop.
 */
import { play, preload } from './pfx.js';
import { bossSVG } from './sprite.js';

// The server pushes a notice the moment there are new hits (/api/events);
// polling is only the fallback if that connection drops.
const POLL_MS = 15000;
const $ = (sel, root = document) => root.querySelector(sel);
const fmt = (n) => Number(n).toLocaleString('en-GB');

let state = null;
let lastHit = null;   // newest hit already shown (null before the first load)
let knownItems = null; // item IDs already seen, to mark new loot
let busy = false;

preload('impacts/hit-spark', 'impacts/crit-hit', 'spawn/poof', 'spawn/coin-drop');

/** el makes an element with a class and text. */
function el(tag, cls, text) {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text != null) e.textContent = text;
    return e;
}

function ago(unix) {
    const s = Math.max(0, Date.now() / 1000 - unix);
    if (s < 60) return 'just now';
    if (s < 3600) return `${Math.floor(s / 60)} min ago`;
    if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
    return `${Math.floor(s / 86400)} d ago`;
}

/** drawBoss fills a boss card's sprite, name, weakness and bar. */
function drawBoss(card, b) {
    const sprite = $('[data-sprite]', card);
    if (sprite.dataset.boss !== b.name) {
        sprite.innerHTML = bossSVG(b.idx);
        sprite.dataset.boss = b.name;
    }
    $('[data-name]', card).textContent = b.name;
    $('[data-weak]', card).textContent = b.weak_text || 'No weakness';
    const left = Math.max(0, b.hp - b.dmg);
    const bar = $('[data-bar]', card);
    bar.setAttribute('aria-valuemax', b.hp);
    bar.setAttribute('aria-valuenow', left);
    bar.setAttribute('aria-label', `${b.name} hit points`);
    bar.classList.toggle('low', left / b.hp < 0.25);
    $('[data-fill]', card).style.width = `${(100 * left) / b.hp}%`;
    $('[data-hp]', card).textContent = `${fmt(left)} / ${fmt(b.hp)} HP`;
}

function drawTop(top, meName) {
    const ol = $('#raid-top');
    ol.replaceChildren();
    if (!top.length) {
        ol.append(el('li', 'empty', 'Nobody has hit it yet.'));
        return;
    }
    for (const t of top) {
        const li = el('li', t.name === meName ? 'me' : '');
        li.append(el('span', '', t.name), el('span', 'n', fmt(t.dmg)));
        ol.append(li);
    }
}

const SLOT_NAMES = { weapon: 'Weapon', armour: 'Armour', trinket: 'Trinket', pet: 'Pet' };

function itemCard(it, { tag = 'button', fresh = false } = {}) {
    const b = el(tag, `item r${it.rarity}${fresh ? ' new' : ''}`);
    b.append(el('div', 'slot-name', SLOT_NAMES[it.slot] || it.slot), el('div', 'item-name', it.name));
    const lines = el('div', 'lines');
    for (const l of it.lines) lines.append(el('div', '', l));
    b.append(lines);
    return b;
}

function drawGear(me) {
    const slots = $('#slots');
    slots.replaceChildren();
    const worn = Object.fromEntries(me.items.filter((i) => i.equipped).map((i) => [i.slot, i]));
    for (const slot of Object.keys(SLOT_NAMES)) {
        const it = worn[slot];
        if (!it) {
            const empty = el('div', 'item empty-slot');
            empty.append(el('div', 'slot-name', SLOT_NAMES[slot]), el('div', '', 'Empty'));
            slots.append(empty);
            continue;
        }
        const b = itemCard(it);
        b.title = 'Take off';
        b.addEventListener('click', () => act('/api/unequip', { slot }));
        slots.append(b);
    }

    const bag = $('#bag');
    bag.replaceChildren();
    const loose = me.items.filter((i) => !i.equipped);
    $('#bag-count').textContent = loose.length ? `${loose.length} item${loose.length === 1 ? '' : 's'} · tap to wear` : '';
    if (!loose.length) bag.append(el('li', 'empty', 'Kill bosses for loot.'));
    for (const it of loose) {
        const li = el('li');
        const b = itemCard(it, { fresh: knownItems && !knownItems.has(it.id) });
        b.title = 'Wear';
        b.append(el('div', 'source', `From ${it.source}`));
        b.addEventListener('click', () => act('/api/equip', { id: it.id }));
        li.append(b);
        bag.append(li);
    }
}

function drawFeed(st) {
    const kills = $('#kills');
    kills.replaceChildren();
    for (const k of st.kills.slice(0, 5)) {
        const li = el('li');
        const who = k.kind === 'raid' ? `${k.boss} defeated` : `${k.user} beat ${k.boss}`;
        li.append(el('div', '', `${who} · ${ago(k.at)}`));
        const notable = k.drops.filter((d) => d.notable);
        if (notable.length) {
            const drops = el('div', 'drops');
            notable.forEach((d, i) => {
                if (i) drops.append(' · ');
                drops.append(`${d.name}: `, el('span', `drop-name r${d.rarity}`, d.item));
            });
            li.append(drops);
        }
        kills.append(li);
    }
    const hits = $('#hits');
    hits.replaceChildren();
    if (!st.hits.length) hits.append(el('li', 'empty', 'No hits yet. Say something in #bot-garbage.'));
    for (const h of st.hits.slice(0, 12)) {
        const li = el('li');
        const name = el('span', '', h.name);
        if (h.crit) name.append(' ', el('span', 'crit-tag', 'crit'));
        li.append(name, el('span', 'n', `${fmt(h.raid)} raid · ${ago(h.at)}`));
        hits.append(li);
    }
}

/** floatDamage puts a damage number over a sprite. */
function floatDamage(sprite, n, crit) {
    const d = el('div', `dmg${crit ? ' crit' : ''}`, `${crit ? 'Crit ' : ''}${fmt(n)}`);
    sprite.append(d);
    d.addEventListener('animationend', () => d.remove());
    setTimeout(() => d.remove(), 2000);
}

function shake(sprite) {
    sprite.classList.remove('hit');
    void sprite.offsetWidth;
    sprite.classList.add('hit');
}

/** effects plays what changed since the last poll: hits, kills and new loot. */
function effects(prev, st) {
    const raidSprite = $('#raid [data-sprite]');
    const mineSprite = $('#mine [data-sprite]');
    const fresh = st.hits.filter((h) => h.id > lastHit).reverse().slice(-6);
    fresh.forEach((h, i) => {
        const delay = i * 350;
        setTimeout(() => {
            shake(raidSprite);
            floatDamage(raidSprite, h.raid, h.crit);
            if (st.me && h.user === st.me.id) {
                shake(mineSprite);
                floatDamage(mineSprite, h.ladder, h.crit);
            }
        }, delay);
        play(h.crit ? 'impacts/crit-hit' : 'impacts/hit-spark', raidSprite, { delay, anchor: [0.5, 0.6], seed: h.id });
        if (st.me && h.user === st.me.id) {
            play(h.crit ? 'impacts/crit-hit' : 'impacts/hit-spark', mineSprite, { delay, anchor: [0.5, 0.6], seed: h.id + 1 });
        }
    });
    if (prev && st.raid.idx > prev.raid.idx) play('spawn/poof', raidSprite, { anchor: [0.5, 0.9] });
    if (prev?.me && st.me && st.me.boss.idx > prev.me.boss.idx) play('spawn/poof', mineSprite, { anchor: [0.5, 0.9] });
    if (knownItems && st.me && st.me.items.some((i) => !knownItems.has(i.id))) {
        play('spawn/coin-drop', $('#bag-title'), { anchor: [0.5, 1], delay: 500 });
    }
}

function render(st) {
    const prev = state;
    state = st;
    const me = st.me;

    const who = $('#who');
    who.replaceChildren();
    if (me) {
        const out = el('button', '', 'Log out');
        out.addEventListener('click', logout);
        who.append(el('strong', '', me.name), out);
    }

    const notice = $('#notice');
    const expired = new URLSearchParams(location.search).get('login') === 'expired';
    notice.hidden = !!me;
    notice.textContent = expired
        ? 'That link has expired. Ask Evelyn for a new one with /slop.'
        : 'Type /slop in Discord to get your own link: your boss, your loot and your gear.';

    drawBoss($('#raid'), st.raid);
    drawTop(st.raid_top, me?.name);
    $('#mine').hidden = !me;
    $('#gear').hidden = !me;
    if (me) {
        drawBoss($('#mine'), me.boss);
        $('#mine [data-stats]').textContent = `${fmt(me.dealt)} dealt · ${fmt(me.messages)} messages`;
        drawGear(me);
    }
    drawFeed(st);

    if (lastHit !== null) effects(prev, st);
    lastHit = st.hits.length ? st.hits[0].id : 0;
    if (me) knownItems = new Set(me.items.map((i) => i.id));
}

async function poll() {
    if (busy || document.hidden) return;
    busy = true;
    try {
        const r = await fetch('/api/state', { cache: 'no-store' });
        if (r.ok) render(await r.json());
    } catch {
        // offline for a moment; try again next time
    } finally {
        busy = false;
    }
}

async function act(path, body) {
    const r = await fetch(path, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
    });
    if (r.ok) render(await r.json());
}

async function logout() {
    await fetch('/api/logout', { method: 'POST' });
    knownItems = null;
    poll();
}

let again = false;

/** refresh fetches now, or once more after the fetch in flight. */
async function refresh() {
    if (busy) {
        again = true;
        return;
    }
    await poll();
    if (again) {
        again = false;
        refresh();
    }
}

poll();
setInterval(poll, POLL_MS);
document.addEventListener('visibilitychange', poll);
if ('EventSource' in window) {
    new EventSource('/api/events').onmessage = () => refresh();
}
