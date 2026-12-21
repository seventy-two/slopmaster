/**
 * The Slopmaster page: draws the raid boss, the players bar, your own boss,
 * your gear and bag and the feed, and plays an effect for each new hit,
 * poison tick, Vorpal kill, boss kill and drop. The server pushes a notice
 * the moment there are new hits (/api/events); polling is only a fallback.
 */
import { play, preload, sprite, pin, reduced } from './pfx.js';
import { bossSVG } from './sprite.js';

const POLL_MS = 15000;
const $ = (sel, root = document) => root.querySelector(sel);
const fmt = (n) => Math.round(Number(n)).toLocaleString('en-GB');

/** short is a big number made compact: 9,500, 134k, 34.7M, 245M, 1.2B. */
function short(n) {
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
const dpcText = (n) => (n >= 100 ? short1(n) : n.toFixed(2));

/** The worn weapon's all-in figure, for the ▲/▼ chips on other weapons. */
let wornAllIn = 0;

let state = null;
let lastHit = null;   // newest hit already shown (null before the first load)
let knownItems = null; // item IDs already seen, to mark new loot
let lastEvent = null; // newest boss event (attack, rage, knockout) already shown
let busy = false;
const prevBoss = new WeakMap(); // card -> boss name shown, to animate a new arrival

/**
 * Plain hits roll one of these at random, separately on each boss. The
 * melee ones are drawn beside a fighter, so dx/dy pull them onto the boss;
 * the impacts sit on their origin.
 */
const HIT_FX = [
    { id: 'impacts/hit-spark' },
    { id: 'impacts/blunt-hit', anchor: [0.5, 0.75] },
    { id: 'impacts/bullet-impact', dx: 45 },
    { id: 'melee/sword-slash', dx: -45, dy: 35 },
    { id: 'melee/claw-swipe', dx: -45, dy: 10 },
    { id: 'melee/uppercut', dx: -20, dy: 60 },
];

preload(...HIT_FX.map((f) => f.id), 'impacts/crit-hit', 'melee/double-slash', 'spawn/poof', 'slop/chest-loot',
    'explosions/firework-burst', 'spawn/spawn-portal', 'status/rage', 'ui/level-up', 'pickups/collect-burst');

/** Hits older than this when they first show (a tab coming back) play no effect. */
const FRESH_S = 30;

/** inView says whether an element is (mostly) on screen. */
function inView(e) {
    const r = e?.getBoundingClientRect();
    return !!r && r.height > 0 && r.bottom > 40 && r.top < innerHeight - 40;
}

/**
 * ramp is an 8-colour palette for an effect from one colour: dark shades of
 * it, the colour, then towards white.
 */
function ramp(c) {
    const rgb = (c.trim().match(/^#?([\da-f]{6})$/i) ? c.trim().replace('#', '') : 'ffe066').match(/../g).map((h) => parseInt(h, 16));
    const mix = (to, p) => `#${rgb.map((v) => Math.round(v + (to - v) * p).toString(16).padStart(2, '0')).join('')}`;
    return [mix(0, 0.88), mix(0, 0.72), mix(0, 0.5), mix(0, 0.25), mix(0, 0), mix(255, 0.35), mix(255, 0.7), '#ffffff'];
}

/**
 * standIn is an invisible body w x h effect pixels with its feet on the
 * origin, for effects that act on a character (stars round the head, a
 * rage, wings unfolding): sized to the bar or sprite they play on.
 */
function standIn(w, h) {
    return {
        mask: { w: 1, h: 1, data: new Uint8Array(1) }, pixels: new Uint32Array(1),
        x: -Math.round(w / 2), y: -h, w, h, k: 2,
        head: [0, -h + 4], chest: [0, -Math.round(h / 2)], eyes: [[-8, -h + 8], [8, -h + 8]],
    };
}

/** TOXIC turns the blunt hit's puff into a green gas burst, for poison ticks. */
const TOXIC = {
    anchor: [0.5, 0.75],
    palette: ['#0b1a05', '#1f4010', '#3f7a1a', '#6fbf2a', '#a8e83a', '#d8ff8a', '#f4ffd8'],
    warm: '#c8ff6a', dust: '#6fbf2a', clods: false, wedges: false, // just the cloud
};

/** BLOOD recolours the crit burst for the raid boss hitting you. */
const BLOOD = ['#1a0206', '#3d0710', '#6b0d18', '#a3142a', '#d42a2a', '#ff5a4a', '#ffb0a0', '#ffffff'];

/** arrival plays a new boss turning up: a portal for a variant, else a puff. */
function arrival(sprite, boss, delay = 0) {
    const px = sprite.offsetWidth / 128 > 1.5 ? 4 : 2;
    if (boss?.variant) play('spawn/spawn-portal', sprite, { anchor: [0.5, 0.95], delay, px, must: true });
    else play('spawn/poof', sprite, { anchor: [0.5, 0.9], delay, px, must: true });
}

/** youEffects plays what happened to you: hit back, back on your feet, levelled up. */
function youEffects(prev, me, st) {
    const life = $('#life');
    if (!prev?.me || !me || prev.me.id !== me.id) return;
    const news = st.events.filter((e) => e.id > (lastEvent ?? Infinity));
    if (me.hp < prev.me.hp && !prev.me.out) {
        // A rage aimed at you knocks you out: a bigger splash.
        const raged = news.some((e) => e.kind === 'rage' && e.text.includes(me.name));
        play('impacts/crit-hit', life, { anchor: [0.5, 0.5], px: raged ? 2 : 1, height: 0, palette: BLOOD });
    }
    // Your Shield took a hit for you (it lasts an hour, so the attack's own text says so).
    if (news.some((e) => (e.kind === 'attack' || e.kind === 'rage') && e.text.includes(me.name) && /Shield/.test(e.text))) {
        play('impacts/shield-block', life, { anchor: [0.5, 0.5], px: 1, must: true });
    }
    if (prev.me.out && !me.out) {
        play('holy/resurrection', life, { anchor: [0.5, 0.9], actor: standIn(60, 24), must: true });
    }
    if (me.level > prev.me.level) play('ui/level-up', $('#xp'), { anchor: [0.5, 0.9], delay: 300, must: true });
}

/**
 * Each chest's key, where the key's working end is in its sprite, and the
 * colour of the light that comes out (dark to bright).
 */
const CHESTS = {
    crate: { key: 'crowbar', keyTip: [5, 5], palette: ['#10140a', '#2a3314', '#4d5c24', '#7d8f3a', '#b4c458', '#e2ee8a', '#f8ffd0', '#ffffff'] },
    pupchest: { key: 'orangekey', keyTip: [19, 29], palette: ['#1e0e04', '#4a2208', '#86400c', '#c46a12', '#f09424', '#ffc866', '#ffeec4', '#ffffff'] },
    crate7: { key: 'crowbar', keyTip: [5, 5], palette: ['#041414', '#0a2e2e', '#145252', '#237f7f', '#46c7c7', '#8ae6e6', '#d0fafa', '#ffffff'] },
    crate8: { key: 'crowbar', keyTip: [5, 5], palette: ['#1e0e02', '#4a2406', '#86440e', '#c4661e', '#ff8c42', '#ffbc88', '#ffe8d4', '#ffffff'] },
    crate9: { key: 'crowbar', keyTip: [5, 5], palette: ['#1e0416', '#4a0c36', '#861a60', '#c43294', '#ff5cc8', '#ff9ade', '#ffd8f2', '#ffffff'] },
    pupchest2: { key: 'orangekey', keyTip: [19, 29], palette: ['#040c1e', '#0a1c4a', '#143686', '#2456c4', '#4c8dff', '#8ab6ff', '#d4e4ff', '#ffffff'] },
    pupchest3: { key: 'orangekey', keyTip: [19, 29], palette: ['#14041e', '#2e0a4a', '#521486', '#8a32c4', '#c66cff', '#dca6ff', '#f2deff', '#ffffff'] },
    artchest2: { key: 'redkey', keyTip: [29, 26], keyFlip: true, palette: ['#040c1e', '#0a1c4a', '#143686', '#2456c4', '#4c8dff', '#8ab6ff', '#d4e4ff', '#ffffff'] },
    artchest3: { key: 'redkey', keyTip: [29, 26], keyFlip: true, palette: ['#14041e', '#2e0a4a', '#521486', '#8a32c4', '#c66cff', '#dca6ff', '#f2deff', '#ffffff'] },
    pupchest4: { key: 'orangekey', keyTip: [19, 29], palette: ['#1e1404', '#4a3008', '#86580c', '#c48a12', '#f0b424', '#ffd866', '#fff2c4', '#ffffff'] },
    artchest4: { key: 'redkey', keyTip: [29, 26], keyFlip: true, palette: ['#1e1404', '#4a3008', '#86580c', '#c48a12', '#f0b424', '#ffd866', '#fff2c4', '#ffffff'] },
    artchest: { key: 'redkey', keyTip: [29, 26], keyFlip: true, palette: ['#1e0606', '#4a0c0c', '#861414', '#c42222', '#f04a3a', '#ff9a80', '#ffe0d0', '#ffffff'] },
};

/** chestEffect opens `chest` at `at` and shows what came out of it, each thing in its own colour. */
async function chestEffect(chest, got, at) { // eslint-disable-line no-param-reassign
    const k = CHESTS[chest.thing];
    if (!k || reduced()) return;
    const css = getComputedStyle(document.documentElement);
    const load = (src, size) => (src ? sprite(src, size).catch(() => null) : null);
    const [box, key, ...pics] = await Promise.all([load(spriteOf(chest)), load(`/sprites/items/${k.key}.png`),
        ...got.map((i) => load(spriteOf(i), i.kind === 'weapon' ? 64 : 32))]);
    // A Mythic or better weapon out of it: centre stage, bigger, with the names underneath.
    const stage = got.some((i) => i.kind === 'weapon' && i.rarity >= 6), big = stage && innerWidth >= 700 ? 3 : 2;
    if (stage) {
        at = { x: innerWidth / 2, y: Math.round(innerHeight * 0.58) };
        lootBanner(chest, got, at.y + 14);
    }
    play('slop/chest-loot', at, {
        px: big, keep: true, must: true, shadow: false, chest: box, key, keyTip: k.keyTip, keyFlip: !!k.keyFlip, palette: k.palette,
        plate: css.getPropertyValue('--inset').trim(),
        items: got.map((i, n) => ({
            sprite: pics[n],
            color: i.color || (i.kind === 'weapon' ? css.getPropertyValue(`--r${i.rarity}`).trim() : k.palette[5]),
            rare: i.kind === 'weapon' && i.rarity >= 6,
        })),
    });
}

/**
 * openChest plays a chest opening on its tile. The redraw can move the tile
 * (new loot above it pushes it down), so it's found again afterwards, and its
 * own picture is hidden while the opening plays so there's one chest, not two.
 * `at` is where to play it anyway (mid-window for the last one); `was` is where
 * it was pressed, for when the tile can't be found or is out of view.
 */
function openChest(chest, got, at, was) {
    if (!at) {
        const tile = [...document.querySelectorAll('#bag .item')].find((t) => t.dataset.thing === chest.thing && t.offsetParent);
        const icon = tile && $('.icon', tile);
        if (icon && inView(icon)) {
            at = pin(icon, [0.5, 1]);
            icon.style.visibility = 'hidden';
            setTimeout(() => { icon.style.visibility = ''; }, 2300);
        } else {
            at = was;
        }
    }
    chestEffect(chest, got, at);
}

/** What an item glows: a power-up's own colour, a weapon's rarity, otherwise `other`. */
function glowOf(i, other) {
    return i.color || (i.kind === 'weapon' || i.kind === 'pet'
        ? getComputedStyle(document.documentElement).getPropertyValue(`--r${i.rarity}`).trim() : other);
}

/** lootEffect pops new loot out of `at` (a boss sprite): each thing hangs over it in its own colour. */
async function lootEffect(got, at, delay = 0) {
    if (reduced() || !at) return;
    const css = getComputedStyle(document.documentElement);
    const pics = await Promise.all(got.map((i) => {
        const src = spriteOf(i);
        return src ? sprite(src, i.kind === 'weapon' ? 64 : 32).catch(() => null) : null;
    }));
    play('slop/chest-loot', at, {
        anchor: [0.5, 0.95], delay, keep: true, must: true, chest: false, plate: css.getPropertyValue('--inset').trim(),
        items: got.map((i, n) => ({ sprite: pics[n], color: glowOf(i, '#ffe066'), rare: i.kind === 'weapon' && i.rarity >= 6 })),
    });
}

/** lootToast says what you just picked up, with its picture, in the You panel's heading. */
function lootToast(got) {
    const t = document.createDocumentFragment();
    t.append('You got ');
    got.slice(0, 3).forEach((it, n) => {
        if (n) t.append(', ');
        const i = icon(it, 1);
        if (i) t.append(i, ' ');
        t.append(named(it));
    });
    if (got.length > 3) t.append(` and ${got.length - 3} more`);
    youNote([t]);
}

/**
 * lootBanner (design B) dims the page a little behind the chest and names
 * what came out, each in its own colour, once the loot is hanging there.
 */
function lootBanner(chest, got, y) {
    const dim = el('div', 'loot-dim');
    const b = el('div', 'loot-banner');
    b.style.top = `${y + 6}px`;
    b.append(el('div', 'lb-title', chest.name));
    const names = el('div', 'lb-names');
    got.forEach((it) => {
        const n = named(it);
        n.style.color = glowOf(it, '#e8eaee');
        names.append(n);
    });
    b.append(names);
    document.body.append(dim, b);
    setTimeout(() => b.classList.add('on'), 1250);
    setTimeout(() => { b.classList.remove('on'); dim.classList.add('off'); }, 2900);
    setTimeout(() => { b.remove(); dim.remove(); }, 3400);
}

/** Set while act() draws its own result, so effects() doesn't also announce the same items as new loot. */
let quietLoot = false;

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

/** toast says what just happened: in the You panel's heading when you're
 * logged in (like new loot), otherwise along the bottom of the page. */
let toastTimer = 0;
function toast(text, bad = false) {
    if (!$('#you').hidden) {
        youNote([text], bad);
        return;
    }
    const t = $('#toast');
    t.textContent = text;
    t.classList.toggle('bad', bad);
    t.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => { t.hidden = true; }, 5000);
}

/** youNote shows `parts` in the You panel's heading, in place of the level line, for a few seconds. */
let lootTimer = 0;
function youNote(parts, bad = false) {
    const t = $('#you-loot');
    t.replaceChildren(...parts);
    t.classList.toggle('bad', bad);
    t.hidden = false;
    $('#you-level').hidden = true;
    t.classList.remove('flash');
    void t.offsetWidth; // restart the flash
    t.classList.add('flash');
    clearTimeout(lootTimer);
    lootTimer = setTimeout(() => { t.hidden = true; $('#you-level').hidden = false; }, 6000);
}

/** A pixel crown for Mega bosses (12 x 6). */
const CROWN = '<svg class="crown" viewBox="0 0 12 6" aria-hidden="true">'
    + '<path fill="#f5c542" d="M0 2h1v1h1v-1h1v1h1v-2h1v-1h2v1h1v2h1v-1h1v1h1v-1h1v4h-12z"/>'
    + '<path fill="#e65a5a" d="M5 3h2v1h-2z"/></svg>';

/**
 * weakMult is how much a weakness multiplies your hits: triple with the
 * Weakspot unique on your worn weapon, otherwise double.
 */
function weakMult(me) {
    const w = me?.items.find((i) => i.equipped && i.kind === 'weapon');
    return w?.lines.some((l) => l.startsWith('★ Weakspot')) ? 3 : 2;
}

/** What each trait's weakness or resistance changes, for its chip's hover. */
const TRAIT = {
    poison: ['poison', 'Poison ticks'],
    crit: ['crits', 'The extra damage a crit adds'],
    echo: ['echoes', 'Echoes'],
    vorpal: ['Vorpal', 'The Vorpal chance'],
};

/** drawBoss fills a boss card: her portrait, title, name, rules and bar. */
function drawBoss(card, b, mult, rank) {
    const sprite = $('[data-sprite]', card);
    const key = `${b.name}|${b.sprite || ''}|${b.variant || ''}`;
    card.style.setProperty('--sig', b.colour || 'var(--accent)');
    if (sprite.dataset.boss !== key) {
        const art = b.sprite
            ? `<img class="boss-art" src="${b.sprite}" alt="" width="128" height="128">`
            : `<div class="boss-art">${bossSVG()}</div>`;
        // A variant changes the frame (U4); one with its own picture shows it
        // as drawn, one without gets a tint on the normal picture.
        const ownArt = !!b.variant && (b.sprite || '').includes(`-${b.variant}.png`);
        sprite.innerHTML = art + (b.variant === 'mega' ? CROWN : '');
        sprite.dataset.boss = key;
        sprite.className = `sprite${b.variant ? ` v-${b.variant}` : ''}${ownArt ? ' own-art' : ''}`;
        if (prevBoss.get(card) && prevBoss.get(card) !== b.name) sprite.classList.add('arrive');
        prevBoss.set(card, b.name);
    }
    if (rank) sprite.dataset.rank = rank;
    else delete sprite.dataset.rank;
    $('[data-title]', card).textContent = b.title || '';
    const name = $('[data-name]', card);
    name.textContent = b.name;
    // Flavour and lore on hover over the name or picture (the flavour line
    // itself hides on phones).
    const about = [b.blurb, b.history].filter(Boolean).join('\n\n');
    name.className = `boss-name${b.variant ? ` vn-${b.variant}` : ''}${about ? ' has-history' : ''}`;
    for (const e of [name, sprite]) {
        if (about) tip(e, about);
        else { delete e.dataset.tip; e.removeAttribute('tabindex'); }
    }
    const weak = $('[data-weak]', card);
    weak.replaceChildren();
    if (b.blurb) weak.append(el('div', 'blurb', b.blurb));
    weak.append(ruleChips(b, mult));
    const left = Math.max(0, b.hp - b.dmg);
    const bar = $('[data-bar]', card);
    bar.setAttribute('aria-valuemax', b.hp);
    bar.setAttribute('aria-valuenow', left);
    bar.setAttribute('aria-label', `${b.name} hit points`);
    bar.classList.toggle('low', left / b.hp < 0.25);
    $('[data-fill]', card).style.width = `${(100 * left) / b.hp}%`;
    // The ghost of recent damage (U7) follows the fill a moment later.
    let ghost = $('.ghost', bar);
    if (!ghost) {
        ghost = el('i', 'ghost');
        bar.prepend(ghost);
    }
    ghost.style.width = `calc((100% - 4px) * ${left / b.hp})`;
    const hp = $('[data-hp]', card);
    hp.textContent = `${short(left)} / ${short(b.hp)} HP`;
    hp.title = `${fmt(left)} / ${fmt(b.hp)} HP`;
}

/**
 * ruleChips is a boss's rules as one row of chips (U11): the mutator in its
 * colour, each weakness red, each resistance grey, the full sentence of
 * each on hover or tap.
 */
function ruleChips(b, mult) {
    const row = el('div', 'mods');
    const chip = (cls, text, about) => {
        const c = nums(el('span', `m ${cls}`), text);
        tip(c, about).tabIndex = 0;
        row.append(c);
        return c;
    };
    if (b.mutator_name) term(chip(`mut mut-${b.mutator}`, b.mutator_name), 'mutator', `${b.mutator_name}: ${b.mutator_desc}`).tabIndex = 0;
    for (const t of b.weak || []) {
        const [name, what] = TRAIT[t] || [t, t];
        chip('wk', `Weak: ${name} ×${mult}`, `Weak to ${name}: ${what.toLowerCase()} ×${mult} against this boss${mult === 3 ? ' (×3 with your Weakspot)' : ' (×3 with the Weakspot unique)'}.`);
    }
    for (const t of b.resist || []) {
        const [name, what] = TRAIT[t] || [t, t];
        chip('rs', `Resists: ${name} ×½`, `Resists ${name}: ${what.toLowerCase()} count half against this boss (Opportunist ignores it).`);
    }
    if (!(b.weak || []).length && !(b.resist || []).length) {
        chip('none', 'No weaknesses', 'Nothing is doubled or halved against this boss.');
    }
    return row;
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
        li.append(el('span', '', t.name), el('span', 'n', short(t.dmg)));
        ol.append(li);
    }
}

/**
 * spriteOf is an item's pixel sprite (32 x 32, drawn at pixelfx's scale):
 * guns by type, everything else by what it is. Pets have none yet.
 */
function spriteOf(it, side = false) {
    if (it.sprite) return it.sprite; // pets: served with the bosses
    // Guns are drawn three-quarter on; the side-on set fits the short rows
    // of the Players list and the Exchange (the user, 15 Dec 2026).
    if (it.kind === 'weapon' && it.gun) return `/sprites/${side ? 'guns-side' : 'guns'}/${it.gun.toLowerCase().replace(/ /g, '-')}.png`;
    if (it.thing) return `/sprites/items/${it.thing}.png`;
    return null;
}

/** icon is an item's sprite at `scale` (2 is pixelfx's), or nothing if it has none yet; side picks a gun's side-on sprite. */
function icon(it, scale = 2, side = false) {
    const src = spriteOf(it, side);
    if (!src) return null;
    const img = el('img', `icon${it.kind === 'pet' ? ' pet' : ''}${it.kind === 'weapon' ? ' gun' : ''}`);
    img.src = src;
    img.alt = '';
    img.width = img.height = 32 * scale;
    img.addEventListener('error', () => img.remove());
    return img;
}

/** named is an item's name in its rarity colour. */
function named(it) {
    return el('span', `r${it.rarity}`, keepLevel(it.name));
}

/** keepLevel joins a weapon's level ("+7", "-3") to the last word of its
 * name with a non-breaking space, so a wrapped name never leaves the level
 * alone on the next line. */
function keepLevel(name) {
    return name.replace(/ ([+\-−]\d+)$/, '\u00a0$1');
}

/** chips shows a weapon's power-ups in their colours, then its empty slots. */
function chips(powerups, slots) {
    const box = el('div', 'chips');
    for (const p of powerups || []) {
        const c = el('span', 'chip', p.name);
        c.style.setProperty('--pc', p.color);
        if (p.desc) tip(c, `${p.name}: ${p.desc}`);
        box.append(c);
    }
    for (let i = (powerups || []).length; i < (slots || 0); i++) {
        const c = tip(el('span', 'chip empty', 'empty'), 'An empty slot: slot in a power-up from your bag.');
        c.tabIndex = -1; // the label says it; 20 of them shouldn't be 20 tab stops
        box.append(c);
    }
    return box;
}

/**
 * tip gives an element a tooltip: shown at once on hover or keyboard focus,
 * and for a few seconds on a tap (phones have no hover). One floating box
 * over the page, so the cards' clipped corners can't cut it off.
 */
function tip(e, text) {
    e.dataset.tip = text;
    e.tabIndex = 0;
    return e;
}

/** nums fills e with text, its numbers in the number font (Rajdhani, --num-font). */
function nums(e, text) {
    e.replaceChildren();
    for (const part of String(text).split(/(\d[\d,.]*)/)) {
        if (part) e.append(/^\d/.test(part) ? el('span', 'num', part) : part);
    }
    return e;
}

const tipBox = el('div', 'tip');
tipBox.setAttribute('role', 'tooltip');
tipBox.hidden = true;
document.body.append(tipBox);
let tipTimer = 0;

/** Elements whose tip is a drawn card (a player's weapon), not text. */
const tipCards = new WeakMap();

/** tipCard gives an element a hover card drawn by `draw` when it shows. */
function tipCard(e, draw) {
    tipCards.set(e, draw);
    return tip(e, '');
}

let tipFor = null; // what the tip box is showing now
function showTip(e) {
    if (pinned?.li === e) return; // its card is already open
    if (tipFor === e && !tipBox.hidden) return; // already up: don't redraw it somewhere else
    tipFor = e;
    const draw = tipCards.get(e);
    tipBox.classList.toggle('card-tip', !!draw);
    if (draw) tipBox.replaceChildren(draw());
    else tipBox.textContent = e.dataset.tip;
    tipBox.hidden = false;
    tipBox.style.bottom = '';
    const r = e.getBoundingClientRect(), t = tipBox.getBoundingClientRect();
    // Cards from the Players bar open beside it, not over the list.
    const bar = draw && innerWidth > 960 && e.closest('.players');
    if (bar) {
        tipBox.style.left = `${bar.getBoundingClientRect().right + 8}px`;
        tipBox.style.top = `${Math.min(innerHeight - t.height - 8, Math.max(8, r.top + r.height / 2 - t.height / 2))}px`;
        return;
    }
    const x = Math.min(innerWidth - t.width - 8, Math.max(8, r.left + r.width / 2 - t.width / 2));
    const above = r.top - t.height - 6;
    tipBox.style.left = `${x}px`;
    // Above it, the box hangs from its bottom edge, so a picture loading late
    // grows it upwards instead of pushing it down over what you're pointing at.
    if (above >= 8) {
        tipBox.style.top = 'auto';
        tipBox.style.bottom = `${innerHeight - r.top + 6}px`;
    } else if (r.bottom + 6 + t.height <= innerHeight - 8) {
        tipBox.style.top = `${r.bottom + 6}px`;
    } else {
        // Too tall for above or below (a big weapon card in a short window):
        // kept whole inside the window, beside what you're pointing at if
        // there's room there.
        tipBox.style.top = `${Math.max(8, Math.min(r.top, innerHeight - t.height - 8))}px`;
        const right = r.right + 8, left = r.left - t.width - 8;
        if (right + t.width <= innerWidth - 8) tipBox.style.left = `${right}px`;
        else if (left >= 8) tipBox.style.left = `${left}px`;
    }
}

function hideTip() {
    clearTimeout(tipTimer);
    tipBox.hidden = true;
    tipFor = null;
}

const tipOf = (ev) => ev.target.closest?.('[data-tip]');
document.addEventListener('pointerover', (ev) => { if (ev.pointerType !== 'touch' && tipOf(ev)) showTip(tipOf(ev)); });
// Moving between the parts of one thing (its picture, its name) isn't leaving it.
document.addEventListener('pointerout', (ev) => {
    const t = tipOf(ev);
    if (ev.pointerType !== 'touch' && t && !t.contains(ev.relatedTarget)) hideTip();
});
document.addEventListener('focusin', (ev) => { if (tipOf(ev)) showTip(tipOf(ev)); });
document.addEventListener('focusout', (ev) => { if (tipOf(ev)) hideTip(); });
document.addEventListener('pointerdown', (ev) => {
    if (ev.pointerType !== 'touch') return;
    const t = tipOf(ev);
    if (!t) return hideTip();
    showTip(t);
    clearTimeout(tipTimer); // a tap also focuses the chip; the timer still hides it
    tipTimer = setTimeout(hideTip, 3000);
});
addEventListener('scroll', hideTip, { passive: true });

/** drawPlayers fills the side bar: everyone, their gear and their damage. */
function drawPlayers(players, meId, medkits = 0) {
    const ol = $('#players');
    ol.replaceChildren();
    if (!players.length) {
        ol.append(el('li', 'empty', 'Nobody has played yet.'));
        return;
    }
    // No weapon, or never opened the page (on autopilot): one line each, at the bottom.
    const small = (p) => p.id !== meId && (!p.weapon || (!p.joined && !p.bot));
    for (const p of players.filter(small).length ? [...players.filter((p) => !small(p)), ...players.filter(small)] : players) {
        if (small(p)) {
            const li = el('li', `compact${p.out ? ' out' : ''}`);
            const name = el('span', 'pname', p.name);
            if (!p.joined && p.weapon) tip(name, `On autopilot until they open the page: wearing ${p.weapon.name}`).tabIndex = -1;
            li.append(name, nums(el('span', 'plevel'), `Lv ${p.level}`));
            if (p.out) li.append(el('span', 'pko', 'KO'));
            li.append(el('span', 'dealt', short(p.dealt)));
            if (p.out && medkits && meId) li.append(reviveButton(p));
            ol.append(li);
            continue;
        }
        const li = el('li', p.id === meId ? 'me' : '');
        const row = el('div', 'row');
        const pname = el('span', 'pname', p.name);
        if (p.bot) pname.append(tip(el('span', 'bot-tag', 'BOT'), 'A bot: it plays on autopilot.'));
        const dealt = el('span', 'dealt', short(p.dealt));
        dealt.title = fmt(p.dealt);
        row.append(pname, dealt);
        li.append(row);
        // Level and hit points: a small bar, or knocked out.
        const life = el('div', 'plife');
        life.append(nums(el('span', 'plevel'), `Lv ${p.level}`));
        if (p.out) {
            life.append(el('span', 'pko', 'Knocked out'));
            if (medkits && meId && p.id !== meId) life.append(reviveButton(p));
        } else {
            const bar = el('span', `mini${p.hp / p.max_hp < 0.25 ? ' low' : ''}`);
            tip(bar, `${fmt(p.hp)} / ${fmt(p.max_hp)} HP`).tabIndex = -1;
            const fill = el('span');
            fill.style.width = `${(100 * p.hp) / p.max_hp}%`;
            bar.append(fill);
            life.append(bar, el('span', 'php', fmt(p.hp)));
        }
        li.append(life);
        // The weapon (hover or tap it for its full card) with its DPC on the
        // right, then the pet: a line each.
        if (p.weapon) {
            const line = el('div', 'pline');
            const w = tipCard(el('span', 'pweapon'), () => itemCard(p.weapon, { column: true }));
            w.append(named(p.weapon));
            if (p.weapon.cursed) w.append(el('span', 'cursed-tag', '\u00a0(cursed)'));
            line.append(w);
            // DPC, with the average (crits, echoes, poison counted) under it.
            if (p.weapon.dpc) {
                const fig = el('span', 'pdpc');
                fig.append(dpc(p.weapon.dpc));
                if (p.weapon.all_in && Math.abs(p.weapon.all_in - p.weapon.dpc) >= 0.005) fig.append(allIn(p.weapon.all_in));
                line.append(fig);
            }
            li.append(line);
        } else {
            li.append(el('div', 'pgear', 'No weapon'));
        }
        if (p.pet) {
            const line = el('div', 'pline');
            const pet = el('span', 'ppet'); // the name only: the sprite is in their own You card
            pet.append(named(p.pet));
            line.append(pet);
            li.append(line);
        }
        // Which boss they're on only once they've opened their page.
        const status = [p.joined ? `On ${p.boss} (${fmt(p.boss_num)})` : '', p.boosted ? `${p.boosted}×\u00a0damage` : ''].filter(Boolean).join(' · ');
        if (status) li.append(el('div', 'pgear', status));
        // The gun at its own size (64 x 24, cropped), with the slot bar beside it.
        if (p.weapon) {
            const row = el('div', 'pgun');
            const g = icon(p.weapon, 2, true);
            if (g) row.append(g);
            if (slotsOf(p.weapon)) row.append(slotBar(p.weapon));
            if (row.childNodes.length) li.append(row);
        }
        ol.append(li);
    }
}

/** reviveButton uses one of your Medkits on a knocked-out friend. */
function reviveButton(p) {
    const b = tip(el('button', 'revive', 'Medkit'), `Use one of your Medkits to get ${p.name} back up at full HP`);
    b.addEventListener('click', () => confirmTwice(b, 'Use one?', () => act('/api/revive', { user: p.id }, b)));
    return b;
}

/** Power-ups in a fixed order, so slot bars line up from player to player. */
const PU_ORDER = ['Damage', 'Super Damage', 'Poison', 'Super Poison', 'Poison+', 'Poison++', 'Vampire',
    'Crit', 'Crit Damage', 'Super Crit', 'Mega Crit', 'Mega Crit Damage',
    'Vorpal', 'Mega Vorpal', 'Lucky', 'Super Lucky', 'Mega Lucky', 'Energy', 'Echo', 'Super Echo', 'Mega Echo',
    'Opener', 'Thorns', 'Second Wind', 'Padding', 'Trophy'];
const puRank = (n) => (PU_ORDER.indexOf(n) + PU_ORDER.length + 1) % (PU_ORDER.length + 1);

/**
 * slotBar sums up a player's weapon slots in the scoreboard: one segment
 * per slot in its power-up's colour (empty ones dashed) and the count, with
 * the slots as chips on hover.
 */
function slotBar(w) {
    const pus = [...(w.powerups || [])].sort((a, b) => puRank(a.name) - puRank(b.name));
    const slots = slotsOf(w);
    const bar = el('div', 'slotbar');
    const seg = el('span', 'seg');
    for (const p of pus) {
        const i = el('i');
        i.style.setProperty('--pc', p.color);
        seg.append(i);
    }
    for (let i = pus.length; i < slots; i++) seg.append(el('i', 'empty'));
    bar.append(seg, el('span', 'n', `${pus.length}/${slots}`));
    // On hover: the slots as the worn weapon shows them, a column of chips.
    return tipCard(bar, () => {
        const box = el('div', 'slot-tip');
        box.append(nums(el('div', 'vhead'), `Slots ${pus.length}/${slots}`), chips(pus, slots));
        return box;
    });
}

/**
 * vorpalDry is a worn Vorpal weapon's dry streak: messages since the
 * wearer's last Vorpal, and how often a streak gets that long.
 */
function vorpalDry(n, chance) {
    const odds = Math.pow(1 - chance, n);
    const pct = odds >= 0.1 ? Math.round(odds * 100) : odds >= 0.01 ? (odds * 100).toFixed(1) : '<1';
    const d = el('div', 'vorpal-dry');
    d.textContent = `${fmt(n)} since last Vorpal`;
    return tip(d, n === 0
        ? 'Vorpal hit on the last message.'
        : `Messages since the last Vorpal. It hits 1 message in ${Math.round(1 / chance)}, so ${pct}% of players go this long without one.`);
}

/**
 * The game's jargon, explained where it shows (U21): a dotted underline, a
 * one-line tip, and a click (a second tap on a phone) opens its Help section.
 */
const TERMS = {
    dpc: ['Damage per character. Each character you type does this much damage, before crits, weaknesses and artefacts.', 'weapons'],
    avg: ["Average damage per character with this weapon's own crits, echoes and poison counted (not Vorpal, artefacts or weaknesses). The fair way to compare two guns.", 'weapons'],
    tier: ['The boss this weapon came from: each tier hits a little harder than the one before.', 'weapons'],
    wall: ['Bosses up to the wall are quick; past it each is tougher than the last. Every raid kill moves it on.', 'bosses'],
    free: ['Adrenaline not held by a running artefact: what you can spend on another one now. An artefact holds its cost while it runs and gives it back when it ends.', 'weapons'],
    mutator: ["This raid boss's rule for the whole fight.", 'bosses'],
    award: ['A raid award: an extra drop for whoever earned it in that fight.', 'drops'],
};
const AWARDS = {
    'First Blood': 'the first hit on the boss',
    Chatterbox: 'the most messages that hit it',
    'Head Shot': 'the biggest single message on it',
    Medic: 'the most knocked-out friends revived',
    'Punching Bag': 'the most of its attacks taken',
    'Last Man Standing': 'everyone still standing when a Last Man Standing boss died',
};

/** term marks e as a piece of jargon: its tip (or `text`) and a way into Help. */
function term(e, key, text) {
    const [what, help] = TERMS[key];
    e.classList.add('term');
    e.dataset.help = help;
    tip(e, text || what);
    e.tabIndex = -1;
    return e;
}

/** award is a raid award's name, explained on hover. */
function award(name) {
    return term(el('span', 'award', name), 'award', `${name}: ${AWARDS[name] || 'a raid award'}. An extra drop.`);
}

// A term's click opens its Help section; on a touch screen the first tap shows the tip.
let termTipUp = null;
document.addEventListener('pointerdown', (ev) => {
    const t = ev.target.closest?.('[data-help]');
    termTipUp = t && tipFor === t && !tipBox.hidden ? t : null;
}, true);
document.addEventListener('click', (ev) => {
    const t = ev.target.closest?.('[data-help]');
    if (!t) return;
    if (matchMedia('(pointer: coarse)').matches && termTipUp !== t) return;
    ev.preventDefault();
    ev.stopPropagation();
    hideTip();
    location.hash = `#help-${t.dataset.help}`;
});

/** dpc shows a weapon's damage per character, explained on hover. */
function dpc(n) {
    return term(el('span', 'dpc', `${dpcText(n)} DPC`), 'dpc',
        n >= 10000 ? `${fmt(n)} DPC: ${TERMS.dpc[0].toLowerCase()}` : undefined);
}

/** allIn shows a weapon's all-in figure: DPC with its crits, echoes and poison averaged in. */
function allIn(n) {
    return term(el('span', 'allin', `Avg ${dpcText(n)}`), 'avg',
        n >= 10000 ? `${fmt(n)}: ${TERMS.avg[0].toLowerCase()}` : undefined);
}

/** versus is a ▲/▼ chip: how a weapon's all-in compares with the one you're wearing. */
function versus(it) {
    if (it.kind !== 'weapon' || it.equipped || !it.all_in || !wornAllIn) return null;
    const p = it.all_in / wornAllIn - 1;
    const c = Math.abs(p) < 0.005 ? el('span', 'vs-chip same', '= yours')
        : el('span', `vs-chip ${p > 0 ? 'up' : 'down'}`, `${p > 0 ? '▲' : '▼'} ${Math.abs(p) >= 10 ? `${Math.round(p + 1)}×` : `${Math.round(Math.abs(p) * 100)}%`} vs yours`);
    tip(c, 'Average damage compared with the weapon you\'re wearing').tabIndex = -1;
    return c;
}

const KIND_ORDER = [
    ['weapon', 'Weapons'], ['powerup', 'Power-ups'], ['kit', 'Kits'],
    ['chest', 'Chests'], ['key', 'Keys'], ['artefact', 'Artefacts'], ['pet', 'Pets'],
];

/** slotsOf reads a Weapon of Power's slot count from its description. */
function slotsOf(it) {
    const m = it.lines.join(' ').match(/slots: \d+ of (\d+) used/);
    return m ? Number(m[1]) : 0;
}

/** A unique effect's line: its name, with what it does in small underneath. */
function uniqueLine(l) {
    const d = el('div', 'unique');
    const i = l.indexOf(': ');
    if (i < 0) { d.textContent = l; return d; }
    const what = l.slice(i + 2);
    d.append(l.slice(0, i), el('small', '', what[0].toUpperCase() + what.slice(1)));
    return d;
}

/**
 * itemCard draws an item with its button. `count` stacks identical things.
 * `column` puts a weapon's power-up slots in a column down the right (the
 * worn weapon; CSS turns it back into a row on narrow screens).
 */
function itemCard(it, { count = 1, fresh = false, column = false } = {}) {
    const cls = ['item', it.kind === 'powerup' ? 'powerup' : `r${it.rarity}`];
    if (it.cursed) cls.push('cursed');
    if (fresh) cls.push('new');
    const box = el('div', cls.join(' '));
    box.dataset.thing = it.thing || '';
    if (it.color) box.style.setProperty('--pc', it.color);
    const name = el('div', 'item-name', it.name);
    if (count > 1) name.append(' ', el('span', 'count', `×${count}`));
    const head = el('div', 'item-head');
    const i = icon(it);
    if (i) head.append(i);
    head.append(name);
    box.append(head);
    if (it.kind === 'weapon') {
        // Rarity (unless the name already says it) and tier.
        const bits = [];
        if (it.rarity_name && !it.name.startsWith(it.rarity_name)) bits.push(it.rarity_name);
        if (bits.length || it.tier) {
            const src = nums(el('div', 'source'), bits.join(' · '));
            if (it.tier) src.append(bits.length ? ' · ' : '', term(nums(el('span', ''), `Tier ${fmt(it.tier)}`), 'tier'));
            box.append(src);
        }
    }
    if (it.dpc) {
        const d = el('div', 'dpc-line');
        d.append(dpc(it.dpc));
        box.append(d);
        // Underneath, smaller: the average with crits, echoes and poison, and how it compares with yours.
        const avg = it.all_in && Math.abs(it.all_in - it.dpc) >= 0.005 ? allIn(it.all_in) : null;
        const v = versus(it);
        if (avg || v) {
            const s = el('div', 'dpc-sub');
            if (avg) s.append(avg);
            if (v) s.append(v);
            box.append(s);
        }
    }
    const lines = el('div', 'lines');
    const slots = slotsOf(it);
    for (const l of it.lines) {
        if (slots && l.startsWith('Power-up slots:')) continue; // the chips say it
        if (!column && l.startsWith('Unidentified')) {
            const u = tip(el('div', 'unid', 'Unidentified'), 'Wear it to find out what it is. It might be cursed.');
            u.tabIndex = -1;
            lines.append(u);
            continue;
        }
        lines.append(l.startsWith('★') ? uniqueLine(l) : el('div', '', l));
    }
    if (it.vorpal_dry != null) lines.append(vorpalDry(it.vorpal_dry, it.vorpal_chance));
    box.append(lines);
    const slotChips = slots ? chips(it.powerups, slots) : null;
    if (slotChips) box.append(slotChips);
    if (it.source && !it.equipped && it.kind !== 'artefact') box.append(el('div', 'source', `From ${it.source}`));
    if (it.action) {
        const row = el('div', 'item-actions');
        const b = el('button', '', it.action);
        b.disabled = !!it.why;
        if (it.why) b.title = it.why;
        b.addEventListener('click', () => {
            if (it.action === 'Unequip') act('/api/unequip', { slot: it.kind });
            else if (it.thing === 'extractor') extractDialog(it);
            else act('/api/use', { id: it.id }, b);
        });
        row.append(b);
        // An unidentified weapon: try it on, and keep it on only if it's better.
        if (it.kind === 'weapon' && !it.equipped && it.lines.some((l) => l.startsWith('Unidentified'))) {
            const t = tip(el('button', '', 'Try on'), 'Wear it to see what it is, then put your old weapon back unless this one is better (all-in). Stops if it\'s cursed.');
            t.addEventListener('click', () => act('/api/tryon', { id: it.id }, t));
            row.append(t);
        }
        if (it.sell || it.listable) row.append(sellButton(it));
        potButtons(row, it, count);
        // An artefact's reason shows only on hover, on the button.
        if (it.why && it.kind !== 'artefact') row.append(el('span', 'why', it.why));
        box.append(row);
    } else if (it.sell || it.listable || (state?.me && it.pot)) {
        const row = el('div', 'item-actions');
        if (it.sell || it.listable) row.append(sellButton(it));
        potButtons(row, it, count);
        box.append(row);
    }
    if (column && slotChips) {
        const main = el('div', 'vmain');
        main.append(...[...box.childNodes].filter((n) => n !== slotChips));
        const col = el('div', 'vcol');
        col.append(nums(el('div', 'vhead'), `Slots ${(it.powerups || []).length}/${slots}`), slotChips);
        // More than 10 slots: two equal columns, filled top to bottom.
        if (slots > 10) {
            col.classList.add('two');
            slotChips.style.setProperty('--rows', Math.ceil(slots / 2));
        }
        box.append(main, col);
        box.classList.add('vs');
    }
    return box;
}

/**
 * The Sell button waiting for its confirming second press: which item, and
 * until when. Kept outside the button because the bag is redrawn whenever it
 * changes, and a redrawn button has to stay armed.
 */
let sellArmed = null;
const SELL_CONFIRM_MS = 4000;

/** sellButton sells an item for slopcoin: the first tap asks, the second sells.
 * A power-up asks instead whether to sell it now or put it on the Exchange. */
function sellButton(it) {
    const b = el('button', 'sell', 'Sell');
    if (it.listable) {
        b.addEventListener('click', () => sellDialog(it));
        return b;
    }
    const show = () => {
        const on = sellArmed?.id === it.id && Date.now() < sellArmed.until;
        nums(b, on ? `Sell for ${fmt(it.sell)}?` : 'Sell');
        b.classList.toggle('armed', on);
        return on;
    };
    if (show()) setTimeout(show, sellArmed.until - Date.now());
    b.addEventListener('click', () => {
        if (show()) {
            sellArmed = null;
            act('/api/sell', { id: it.id });
            return;
        }
        sellArmed = { id: it.id, until: Date.now() + SELL_CONFIRM_MS };
        show();
        setTimeout(show, SELL_CONFIRM_MS);
    });
    return b;
}

/** Rarities the bulk sell can go up to, and the last choice. */
const SELL_UPTO = ['Junk', 'Common', 'Superior', 'Heroic', 'Fabled', 'Eternal', 'Mythic', 'Ancient', 'Legendary', 'Ultimate'];
const UPTO_KEY = 'slop:sell-upto';

/** weaponTools: Sell all bare, Try on all and Sell bare up to a rarity, over the bag's weapons. */
function weaponTools(these) {
    const unknown = these.filter((i) => i.lines.some((l) => l.startsWith('Unidentified')));
    const box = el('div', 'bag-tools');
    const bare = these.filter((i) => !i.equipped && !(i.powerups?.length));
    if (bare.length) {
        const all = tip(el('button', 'sell', `Sell all · ${bare.length}`), 'Sell every weapon in the bag with no power-ups slotted, whatever its rarity or tier.');
        all.addEventListener('click', () => confirmTwice(all, `Sell ${bare.length}?`, () => act('/api/sellbare', {}, all)));
        box.append(all);
    }
    if (unknown.length) {
        const tryAll = tip(el('button', '', `Try on all · ${unknown.length}`), 'Try each unidentified weapon in turn and keep the best on. Stops at a cursed one.');
        tryAll.addEventListener('click', () => act('/api/tryon', { id: 0 }, tryAll));
        box.append(tryAll);
    }
    if (!bare.length) return box;
    const pick = el('select');
    pick.setAttribute('aria-label', 'Sell weapons with no power-ups up to this rarity');
    const upto = Number(localStorage.getItem(UPTO_KEY) ?? 1);
    SELL_UPTO.forEach((n, r) => {
        const o = el('option', '', `up to ${n}`);
        o.value = r;
        o.selected = r === upto;
        pick.append(o);
    });
    pick.addEventListener('change', () => localStorage.setItem(UPTO_KEY, pick.value));
    const sell = tip(el('button', 'sell', 'Sell'), 'Sell every weapon with no power-ups slotted up to the rarity picked, identified or not. The one you wear stays.');
    sell.addEventListener('click', () => {
        const r = Number(pick.value);
        const n = bare.filter((i) => i.rarity <= r).length;
        if (!n) return toast(`No weapons without power-ups up to ${SELL_UPTO[r]}.`, true);
        confirmTwice(sell, `Sell ${n}?`, () => act('/api/sellunknown', { up_to: r }, sell));
    });
    box.append(sell, pick);
    return box;
}

/** potButton adds "Pot" to a bag stack that can go into the Melting Pot. */
function potButtons(row, it, count) {
    if (!state?.me || !it.pot) return;
    const b = el('button', 'forge', 'Pot');
    tip(b, `Put ${it.name} into the Melting Pot: ${it.pot} point${it.pot === 1 ? '' : 's'} each.`).tabIndex = 0;
    b.addEventListener('click', () => potDialog(it, count));
    row.append(b);
}

/** potOf is the player's pot for a bag item's kind. */
const potOf = (kind) => (state?.pots || []).find((p) => p.kind === kind);

/** potTier is the best chest `points` make in a pot, and the next one up. */
function potTier(p, points) {
    let best = null;
    let next = null;
    for (const t of p.tiers) {
        if (points >= t.points) best = t;
        else if (!next) next = t;
    }
    return { best, next };
}

/** potDialog asks how many of a stack go into the pot, and shows what that makes. */
function potDialog(it, count) {
    const d = $('#sell-dialog');
    const p = potOf(it.kind) || { points: 0, tiers: [] };
    d.replaceChildren(el('h2', '', `${it.name} into the Melting Pot`));
    const list = el('div', 'forge-list');
    const opts = count > 1 ? [1, count] : [1];
    for (const n of opts) {
        const after = p.points + n * it.pot;
        const { best } = potTier(p, after);
        const b = el('button', 'forge-opt');
        b.type = 'button';
        const what = el('span', 'fo-what');
        what.append(nums(el('span', 'fo-in'), n === count && n > 1 ? `All ${n}` : `${n}`));
        const text = el('span', 'fo-text');
        text.append(nums(el('b', ''), `+${fmt(n * it.pot)} points (${fmt(after)} in the pot)`),
            el('small', '', best ? `Melting then makes a ${best.name}` : `Melting needs ${p.tiers[0]?.points ?? 20} points`));
        what.append(text);
        b.append(what);
        b.addEventListener('click', () => {
            d.close();
            act('/api/pot/add', { thing: it.thing, n: n === count ? 0 : n });
        });
        list.append(b);
    }
    const cancel = el('button', 'quiet', 'Cancel');
    cancel.addEventListener('click', () => d.close());
    d.append(el('p', 'muted', `What goes in can't come out. ${it.name} is worth ${it.pot} point${it.pot === 1 ? '' : 's'}.`), list, cancel);
    d.showModal();
}

/** drawPots fills the Melting Pot card: each pot's points, a bar to its next chest, and Melt. */
function drawPots(st) {
    const help = $('#pot-help');
    if (!help.dataset.tip) {
        help.dataset.tip = '1';
        tip(help, 'Put power-ups or artefacts in from your bag (the Pot button) for points: rarer ones are worth more. Melt empties a pot into the best chest its points reach; anything past that chest is lost, so save up for a better one.').tabIndex = 0;
    }
    const ul = $('#pots');
    ul.replaceChildren();
    for (const p of st.pots || []) {
        const { best, next } = potTier(p, p.points);
        const li = el('li', 'pot');
        const shown = best || p.tiers[0];
        const pic = el('img', `pot-chest${best ? '' : ' dim'}`);
        pic.src = `/sprites/items/${shown.chest}.png`;
        pic.alt = '';
        const body = el('div', 'pot-body');
        const head = el('div', 'pot-head');
        head.append(el('span', 'pot-name', p.kind === 'artefact' ? 'Artefacts' : 'Power-ups'),
            nums(el('span', 'pot-pts'), `${fmt(p.points)} pts`));
        // One segment per chest; each fills as the pot climbs from the chest below.
        const bar = el('div', 'pot-bar');
        let lo = 0;
        for (const t of p.tiers) {
            const seg = el('span', 'pot-seg');
            const f = Math.max(0, Math.min(1, (p.points - lo) / (t.points - lo)));
            seg.style.setProperty('--f', String(f));
            if (f >= 1) seg.classList.add('full');
            tip(seg, `${t.name}${t.key ? ' and its key' : ''}: ${t.points} points`);
            bar.append(seg);
            lo = t.points;
        }
        const note = el('div', 'pot-note');
        if (best) nums(note, `Makes a ${best.name}${next ? ` · ${fmt(next.points - p.points)} more for ${next.name.replace(/ (Power-up|Artefact) Chest$/, '')}` : ''}`);
        else nums(note, p.points ? `${fmt(shown.points - p.points)} more points for a ${shown.name}` : `Put ${p.kind === 'artefact' ? 'artefacts' : 'power-ups'} in from your bag (the Pot button)`);
        body.append(head, bar, note);
        const melt = el('button', 'pot-melt', 'Melt');
        melt.type = 'button';
        melt.disabled = !best;
        if (best) {
            tip(melt, next ? `Empties the pot into a ${best.name}. The ${fmt(p.points - best.points)} points past it are lost.` : `Empties the pot into a ${best.name}.`);
            melt.addEventListener('click', () => (p.points > best.points && next
                ? confirmTwice(melt, 'Sure?', () => act('/api/pot/melt', { kind: p.kind }, melt))
                : act('/api/pot/melt', { kind: p.kind }, melt)));
        }
        li.append(pic, body, melt);
        ul.append(li);
    }
}

/** miniItem is a folded bag group's line for an item: sprite, name, count. */
/**
 * The card a folded bag item pins open when clicked: the full tile with its
 * Use/Sell buttons, until a click elsewhere, Escape or the bag redrawing.
 */
let pinned = null;

function pinCard(li, draw) {
    closePin();
    hideTip();
    const box = el('div', 'pin-card');
    box.append(draw());
    document.body.append(box);
    const r = li.getBoundingClientRect(), t = box.getBoundingClientRect();
    // Placed on the page (it scrolls with it), so a phone can scroll down to
    // its buttons without it closing.
    const x = Math.min(innerWidth - t.width - 8, Math.max(8, r.left));
    const below = r.bottom + 6;
    const top = below + t.height <= innerHeight - 8 || r.top - t.height - 6 < 8 ? below : r.top - t.height - 6;
    box.style.left = `${x + scrollX}px`;
    box.style.top = `${top + scrollY}px`;
    pinned = { box, li };
    li.setAttribute('aria-expanded', 'true');
}

function closePin() {
    if (!pinned) return;
    pinned.li.setAttribute('aria-expanded', 'false');
    pinned.box.remove();
    pinned = null;
}

// A click elsewhere closes it: a click, not a pointerdown, so a finger
// scrolling the page doesn't.
document.addEventListener('click', (ev) => {
    if (pinned && ev.target.isConnected && !pinned.box.contains(ev.target) && !pinned.li.contains(ev.target)) closePin();
});
document.addEventListener('keydown', (ev) => { if (ev.key === 'Escape') closePin(); });
// A shop card pinned from the side column (wide screens: it stays put while
// the page scrolls) would be left behind by a scroll, so it closes.
const wideSide = matchMedia('(min-width: 1260px)');
const sideScroll = () => { if (pinned && wideSide.matches && pinned.li.closest('.side')) closePin(); };
addEventListener('scroll', sideScroll, { passive: true });
$('#shop-list')?.addEventListener('scroll', sideScroll, { passive: true });

/** miniItem is a folded bag group's line for an item: its full card on
 * hover, pinned open (with Use and Sell) on a click. */
function miniItem(it, count) {
    const li = tipCard(el('li', 'fold-item'), () => itemCard(it, { count }));
    li.setAttribute('role', 'button');
    li.setAttribute('aria-expanded', 'false');
    li.addEventListener('click', () => (pinned?.li === li ? closePin() : pinCard(li, () => itemCard(it, { count }))));
    li.addEventListener('keydown', (ev) => {
        if (ev.key === 'Enter' || ev.key === ' ') { ev.preventDefault(); li.click(); }
    });
    const i = icon(it, 1);
    if (i) li.append(i);
    const nm = it.kind === 'powerup' ? el('span', '', it.name) : named(it);
    if (it.kind === 'powerup') nm.style.color = `color-mix(in srgb, ${it.color}, var(--ink) var(--pc-ink))`;
    nm.classList.add('fold-name');
    li.append(nm);
    if (count > 1) li.append(el('span', 'count', `×${count}`));
    if (it.cursed) li.append(el('span', 'cursed-tag', '(cursed)'));
    return li;
}

function drawGear(me) {
    closePin(); // its item may have changed or gone
    const slots = $('#slots');
    slots.replaceChildren();
    // The worn weapon, the whole width: its picture on the left, the text
    // beside it, the slots in a column on the right.
    const weapon = me.items.find((i) => i.equipped && i.kind === 'weapon');
    wornAllIn = weapon?.all_in || 0;
    if (!weapon) {
        const empty = el('div', 'item empty-slot');
        empty.append(el('div', 'slot-name', 'Weapon'), el('div', '', 'Empty: your messages hit at +0. Wear a weapon from your bag.'));
        slots.append(empty);
    } else {
        const card = itemCard(weapon, { column: true });
        const art = $('.item-head .icon', card);
        if (art) {
            const side = el('div', 'vart');
            side.append(art);
            card.prepend(side);
        }
        ($('.vmain', card) || card).prepend(el('div', 'slot-name', 'Weapon'));
        card.classList.add('worn', 'wide');
        slots.append(card);
    }
    drawPet(me);

    drawBag(me);
}

/** The bag tab showing (U12), kept between visits. */
const TAB_KEY = 'slop:bag-tab';
let bagTab = localStorage.getItem(TAB_KEY) || 'weapon';
/** Whether the bag shows every kind at once instead of tabs (the toggle), kept between visits. */
const ALL_KEY = 'slop:bag-all';
let bagAll = localStorage.getItem(ALL_KEY) === '1';
/**
 * Which kinds show as full cards (expanded) rather than short lines, per
 * mode, kept between visits (21 Dec 2026, the user: every section can be
 * opened or folded in both modes). Show all starts every kind expanded;
 * tabs start every kind folded.
 */
const FOLD_KEY = { all: 'slop:bag-folded-all', tab: 'slop:bag-open-tab' };
function foldSet(mode) {
    try { return new Set(JSON.parse(localStorage.getItem(FOLD_KEY[mode]) || '[]')); } catch { return new Set(); }
}
function isOpen(mode, kind) {
    const has = foldSet(mode).has(kind);
    return mode === 'all' ? !has : has;
}
function flipOpen(mode, kind) {
    const set = foldSet(mode);
    if (set.has(kind)) set.delete(kind); else set.add(kind);
    localStorage.setItem(FOLD_KEY[mode], JSON.stringify([...set]));
}
/** foldButton is a section's Expand/Collapse toggle. */
function foldButton(mode, kind, label) {
    const open = isOpen(mode, kind);
    const b = el('button', 'bag-fold', open ? 'Collapse' : 'Expand');
    b.type = 'button';
    b.setAttribute('aria-expanded', String(open));
    tip(b, open ? `Fold ${label} into short lines.` : `Show ${label} as full cards with their buttons.`);
    b.addEventListener('click', (e) => {
        e.stopPropagation();
        flipOpen(mode, kind);
        closePin();
        drawBag(state.me);
    });
    return b;
}
/** New loot not yet looked at, by item id: a dot on its tab (and a count on the phone's Bag tab). */
const unseen = new Set();

/**
 * drawBag fills the bag as tabs (U12): Weapons, Power-ups, Kits, Chests,
 * Keys, Artefacts (and Pets), each with its count and a dot for new loot.
 * One shows at a time. Weapons are cards along the top row and short lines
 * under them; every other tab is short lines, the card on hover or pinned
 * open on a click.
 */
function drawBag(me) {
    const bag = $('#bag');
    bag.replaceChildren();
    // Only kinds the bag draws: anything else would be counted but invisible.
    const loose = me.items.filter((i) => !i.equipped && KIND_ORDER.some(([k]) => k === i.kind));
    nums($('#bag-count'), loose.length ? `${fmt(loose.length)} item${loose.length === 1 ? '' : 's'}` : '');
    if (knownItems) for (const i of loose) if (!knownItems.has(i.id)) unseen.add(i.id);
    for (const id of unseen) if (!loose.some((i) => i.id === id)) unseen.delete(id);
    if (!loose.length) {
        bag.append(el('p', 'empty', 'Kill bosses for loot.'));
        markTabs();
        return;
    }
    const kinds = KIND_ORDER.filter(([k]) => loose.some((i) => i.kind === k));
    if (!kinds.some(([k]) => k === bagTab)) bagTab = kinds[0][0];
    // What's in the tab you're looking at counts as seen.
    for (const i of loose) if (i.kind === bagTab) unseen.delete(i.id);
    const tabs = el('div', 'bagtabs');
    // The toggle (20 Dec 2026, players: "having to click the bag tabs is
    // annoying"): every kind at once, one under another, or one tab at a time.
    const toggle = el('button', 'bag-view', bagAll ? 'Tabs' : 'Show all');
    toggle.type = 'button';
    tip(toggle, bagAll ? 'Show one kind of thing at a time, in tabs.' : 'Show everything in your bag at once, every item as a full card with its buttons.');
    toggle.addEventListener('click', () => {
        bagAll = !bagAll;
        localStorage.setItem(ALL_KEY, bagAll ? '1' : '');
        closePin();
        drawBag(state.me);
    });
    if (bagAll) {
        for (const i of loose) unseen.delete(i.id);
        tabs.classList.add('all');
        tabs.append(toggle);
        bag.append(tabs);
        for (const [kind, label] of kinds) {
            const these = loose.filter((i) => i.kind === kind).sort(bagOrder);
            const head = el('h3', 'bag-kind');
            const name = el('span');
            name.append(label, ' ', nums(el('span', 'num'), fmt(these.length)));
            head.append(name, foldButton('all', kind, label));
            bag.append(head);
            bagGroup(bag, kind, these, isOpen('all', kind));
        }
        markTabs();
        return;
    }
    // What's in the tab you're looking at counts as seen.
    for (const i of loose) if (i.kind === bagTab) unseen.delete(i.id);
    tabs.setAttribute('role', 'tablist');
    for (const [kind, label] of kinds) {
        const n = loose.filter((i) => i.kind === kind).length;
        const t = el('button', kind === bagTab ? 'on' : '');
        t.type = 'button';
        t.setAttribute('role', 'tab');
        t.setAttribute('aria-selected', String(kind === bagTab));
        t.append(label, ' ', el('span', 'num', fmt(n)));
        if (loose.some((i) => i.kind === kind && unseen.has(i.id))) {
            t.append(el('i', 'dot'));
            t.setAttribute('aria-label', `${label}, ${n}, new loot`);
        }
        t.addEventListener('click', () => {
            bagTab = kind;
            localStorage.setItem(TAB_KEY, kind);
            closePin();
            drawBag(state.me);
        });
        tabs.append(t);
    }
    const fold = foldButton('tab', bagTab, kinds.find(([k]) => k === bagTab)[1]);
    fold.classList.add('push');
    tabs.append(fold, toggle);
    bag.append(tabs);
    const group = bagGroup(bag, bagTab, loose.filter((i) => i.kind === bagTab).sort(bagOrder), isOpen('tab', bagTab));
    group.setAttribute('role', 'tabpanel');
    markTabs();
}

/**
 * bagGroup appends one kind's things to the bag: weapons as cards along the
 * top row and short lines under them, the rest as short lines. With full
 * (Show all, 20 Dec 2026, players: "three clicks to equip something"), every
 * one is a whole card with its buttons, as in Season 2.
 */
function bagGroup(bag, kind, these, full = false) {
    const group = el('div', 'bag-group');
    if (kind === 'weapon') group.append(weaponTools(these));
    // Weapons and pets are each their own; the rest stack by what they are.
    const groups = new Map();
    for (const it of these) {
        const key = kind === 'weapon' || kind === 'pet' ? `#${it.id}` : it.thing;
        if (!groups.has(key)) groups.set(key, []);
        groups.get(key).push(it);
    }
    const fresh = (same) => knownItems && same.some((i) => !knownItems.has(i.id));
    if (full) {
        const ul = el('ul', 'bag');
        for (const same of groups.values()) {
            const li = el('li');
            li.append(itemCard(same[0], { count: same.length, fresh: fresh(same) }));
            ul.append(li);
        }
        group.append(ul);
        bag.append(group);
    } else if (kind === 'weapon') {
        const ul = el('ul', 'bag');
        for (const same of groups.values()) {
            const li = el('li');
            li.append(itemCard(same[0], { count: same.length, fresh: fresh(same) }));
            ul.append(li);
        }
        group.append(ul);
        const fit = topRowOnly(group, ul, groups);
        bag.append(group);
        // Fold the weapons at once, not when the resize observer gets round to
        // it a frame later: until then every weapon was a full card, the bag
        // was a screen taller, and the page jumped and played effects off target.
        fit();
    } else {
        const mini = el('ul', 'bag-mini');
        for (const same of groups.values()) {
            const li = miniItem(same[0], same.length);
            if (fresh(same)) li.classList.add('new');
            mini.append(li);
        }
        group.append(mini);
        bag.append(group);
    }
    return group;
}

/* ---- A "next step" line for new players (U20) ---- */

const TIPS_KEY = 'slop:tips-off';

/**
 * nextStep picks one thing for a new player to do from their state, first
 * match wins, as [lead, name in bold, rest] (or null): open the Welcome
 * Pack, wear a better weapon, wear an unknown gun to identify it, slot a
 * power-up, a Medkit when knocked out, keys for their chests.
 */
function nextStep(me) {
    const bag = me.items.filter((i) => !i.equipped);
    const worn = me.items.find((i) => i.equipped && i.kind === 'weapon');
    const pack = bag.find((i) => i.thing === 'welcome');
    if (pack) return ['You have a ', pack.name, '. Press Open on it in your bag: it holds kits, Medkits and three chests with their keys.'];
    const better = bag.filter((i) => i.kind === 'weapon' && i.dpc && !i.why && (!worn || (i.all_in || i.dpc) > (worn.all_in || worn.dpc || 0)))
        .sort((a, b) => (b.all_in || b.dpc) - (a.all_in || a.dpc))[0];
    if (better) return ['Your ', better.name, ` does more damage than ${worn ? 'the gun you\'re wearing' : 'your bare hands'}. Press Wear on it in your bag.`];
    const unknown = bag.find((i) => i.kind === 'weapon' && !i.dpc && !i.why);
    if (unknown) return ['Your ', unknown.name, " is unidentified. Wear it to find out what it does; if it's cursed, a Repair Kit takes it off."];
    const pu = bag.find((i) => i.kind === 'powerup' && i.action && !i.why);
    if (pu && worn) return ['Slot your ', pu.name, ' into your weapon: press Slot in on it in your bag (Power-ups tab).'];
    if (me.out && me.medkits) return ["You're knocked out. A ", 'Medkit', ' revives you now: press Use on it in your bag (Kits tab).'];
    const locked = bag.find((i) => i.kind === 'chest' && /key|crowbar/i.test(i.why || ''));
    if (locked) return ['Your ', locked.name, ` needs a key: ${locked.why.replace(/\.$/, '')}. Keys are 50 slopcoin in the shop.`];
    return null;
}

function drawNextStep(me) {
    const p = $('#next-step');
    const step = me.raid_kills < 10 && !localStorage.getItem(TIPS_KEY) ? nextStep(me) : null;
    p.hidden = !step;
    if (!step) return;
    const key = step.join('');
    if (p.dataset.key === key) return;
    p.dataset.key = key;
    const hide = el('button', 'quiet', 'Hide tips ✕');
    hide.addEventListener('click', () => {
        localStorage.setItem(TIPS_KEY, '1');
        p.hidden = true;
    });
    p.replaceChildren(el('span', 'ns-label', 'Next step'), el('span', 'ns-text'), hide);
    $('.ns-text', p).append(step[0], el('b', '', step[1]), step[2]);
}

/* ---- Phones: the bottom tab bar (U17) ---- */

/** Phones (under 700 px) show one part of the game at a time. */
const phoneMQ = matchMedia('(max-width: 699px)');
const phone = () => phoneMQ.matches;
const PHONE_TAB_KEY = 'slop:phone-tab';
/** The newest boss event you've seen on the Feed tab. */
const FEED_KEY = 'slop:feed-seen';

/** Which tab each part of the game is on (Gear's worn weapon is on Fight, its bag on Bag). */
const TAB_OF = {
    raid: 'fight', mine: 'fight', you: 'fight', gear: 'fight', slots: 'fight',
    'bag-title': 'bag', bag: 'bag',
    shop: 'shop', exchange: 'shop',
    feed: 'feed', events: 'feed', kills: 'feed', hits: 'feed',
    'players-title': 'players', players: 'players',
};

/** setPhoneTab shows one tab on a phone; it's remembered, and the page goes back to its top. */
function setPhoneTab(tab, scroll = true) {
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
function markTabs() {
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

/**
 * topRowOnly keeps the weapons group tidy: only as many full cards as fit on
 * the first row; the rest are short lines underneath (hover for the card,
 * click to wear or sell), like a folded group. Re-done as the width changes;
 * returns the fitting, to run once the group is on the page.
 */
function topRowOnly(group, ul, groups) {
    const rest = el('ul', 'bag-mini bag-rest');
    const minis = [...groups.values()].map((same) => miniItem(same[0], same.length));
    rest.append(...minis);
    const fit = () => {
        const cols = getComputedStyle(ul).gridTemplateColumns.split(' ').filter(Boolean).length || 1;
        [...ul.children].forEach((li, i) => { li.hidden = i >= cols; });
        minis.forEach((li, i) => { li.hidden = i < cols; });
        rest.hidden = minis.length <= cols;
    };
    new ResizeObserver(fit).observe(ul);
    group.append(rest);
    return fit;
}

/**
 * bagOrder sorts a bag group rarest first, so nothing moves when something
 * else is used or sold: weapons and pets by rarity (then DPC), everything
 * else by what it sells for (the rarer drops are worth more), then by name.
 */
function bagOrder(a, b) {
    const rank = (i) => (i.kind === 'weapon' || i.kind === 'pet' ? i.rarity : i.sell || 0);
    return rank(b) - rank(a) || (b.dpc || 0) - (a.dpc || 0) || a.name.localeCompare(b.name) || a.id - b.id;
}

/** drawPet shows the worn pet, small, in the You card. */
function drawPet(me) {
    const box = $('#you-pet');
    box.replaceChildren(el('h3', '', 'Pet'));
    const pet = me.items.find((i) => i.equipped && i.kind === 'pet');
    box.hidden = !pet; // only shown when you have one
    if (!pet) return;
    // Text on the left, the sprite on the right, against the card's edge.
    const row = el('div', 'pet-row');
    const i = icon(pet, 1.5);
    const text = el('div', 'pet-text');
    const name = tip(el('div', 'pet-name', pet.name), (pet.lines || []).join(' '));
    name.style.color = `var(--r${pet.rarity})`;
    text.append(name);
    if (pet.action) {
        const b = el('button', '', pet.action);
        b.addEventListener('click', () => act('/api/unequip', { slot: 'pet' }));
        text.append(b);
    }
    row.append(text);
    if (i) row.append(i);
    box.append(row);
}

/** drawFinds lists the player's lucky finds in the last 30 minutes, newest first. */
function drawFinds(me) {
    const finds = me.finds || [];
    $('#finds').hidden = !finds.length;
    const ul = $('#finds-list');
    ul.replaceChildren();
    for (const f of finds) {
        const li = el('li');
        const i = icon(f, 1);
        if (i) li.append(i);
        li.append(el('span', 'name', f.name), el('span', 'n', ago(f.at)));
        ul.append(li);
    }
}

/**
 * drawJobs lists today's three daily jobs (M6) with a bar each: two your
 * own, one everyone fills together, and what each pays.
 */
function drawJobs(me) {
    const jobs = me.jobs || [];
    $('#jobs').hidden = !jobs.length;
    const ul = $('#jobs-list');
    ul.replaceChildren();
    for (const j of jobs) {
        const have = (j.group ? j.total : j.have) || 0;
        const done = have >= j.target;
        const li = el('li', ['job', j.group ? 'group' : '', done ? 'done' : ''].filter(Boolean).join(' '));
        const top = el('div', 'job-top');
        top.append(el('span', 'job-text', j.text), nums(el('span', 'job-n'), `${fmt(Math.min(have, j.target))}/${fmt(j.target)}`));
        const bar = el('div', 'bar job-bar');
        bar.setAttribute('role', 'meter');
        bar.setAttribute('aria-label', j.text);
        bar.setAttribute('aria-valuemin', '0');
        bar.setAttribute('aria-valuemax', String(j.target));
        bar.setAttribute('aria-valuenow', String(Math.min(have, j.target)));
        const fill = el('span');
        fill.style.width = `${Math.min(100, (100 * have) / j.target)}%`;
        bar.append(fill);
        let pays = j.paid ? `Done: you got ${j.reward.text}` : `Pays ${j.reward.text}`;
        if (j.group && !j.paid) pays += done ? ' to everyone who helped; help once to get yours' : ` to everyone who helps${j.have ? ` (you: ${fmt(j.have)})` : ''}`;
        li.append(top, bar, nums(el('div', 'job-pays'), pays));
        ul.append(li);
    }
}

/** drawLife shows the player's level, hit points and experience. */
function drawLife(me, prev) {
    // Each part on one line: the tag wraps only between parts on phones.
    nums($('#you-level'), [`Level ${me.level}`, `${short(me.dealt)} raid damage`, `${fmt(me.messages)} messages`].map((s) => s.replaceAll(' ', '\u00a0')).join(' · '));
    const life = $('#life');
    life.setAttribute('aria-valuemax', me.max_hp);
    life.setAttribute('aria-valuenow', me.hp);
    life.classList.toggle('low', me.hp / me.max_hp < 0.25);
    $('span', life).style.width = `${(100 * me.hp) / me.max_hp}%`;
    if (prev && me.hp < prev.hp && me.level === prev.level) {
        life.classList.remove('hurt');
        void life.offsetWidth; // restart the animation
        life.classList.add('hurt');
    }
    $('#life-text').textContent = me.out
        ? `0 / ${fmt(me.max_hp)} HP`
        : `${fmt(me.hp)} / ${fmt(me.max_hp)} HP${me.full_in ? ` · full in ${timeLeft(me.full_in)}` : ''}`;
    const ko = $('#ko');
    ko.hidden = !me.out;
    if (me.out) {
        ko.textContent = `Knocked out: your messages don't hit the raid boss until it dies, a Medkit, or ${timeLeft(me.back_in)} from now. Your own boss still takes them.`;
    }
    const xp = $('#xp');
    const span = me.next_xp - me.level_xp;
    const into = me.xp - me.level_xp;
    xp.setAttribute('aria-valuemax', span);
    xp.setAttribute('aria-valuenow', into);
    $('span', xp).style.width = `${Math.min(100, (100 * into) / span)}%`;
    $('#xp-text').textContent = `${fmt(into)} / ${fmt(span)} XP to level ${me.level + 1}`;
    tip(xp, `XP comes from raid kills: everyone who hit the boss gets the same, the top three by damage a quarter more, and anyone under half the top hitter's level double. Each level is +10% damage and +10 HP.`).tabIndex = -1;
}

/** lifeTip says what the raid boss's next attack would do to you. */
function lifeTip(st) {
    const me = st.me, t = st.threat, life = $('#life');
    let text;
    if (me.out) text = 'Knocked out of this raid.';
    else if (!t.next_pct) text = 'The raid boss has no attacks left.';
    else {
        const dmg = Math.ceil((t.share / 100) * me.max_hp);
        text = dmg >= me.hp
            ? `Its next attack (at ${t.next_pct}%) takes ${t.share}% of your max HP, ${fmt(dmg)}: enough to knock you out.`
            : `Its next attack (at ${t.next_pct}%) takes ${t.share}% of your max HP, ${fmt(dmg)}: you'd be left on ${fmt(me.hp - dmg)}.`;
    }
    tip(life, text).tabIndex = -1;
}

/** The new raid boss's arrival countdown (T6), ticking each second as
 * `show(seconds left)`; the state is fetched again when she's here. */
let arrivalTimer = 0;
/** The page's clock behind the server's, in seconds (threat.at is the server's now). */
let skew = 0;
/** What the running arrival clock writes to, so a redraw can re-arm it. */
let arrivalShow = null;
let arrivalKick = 0;
/**
 * arrivalClock counts down to a raid boss's arrival on the server's clock,
 * then fetches. If the fetch still says she's on her way (the page's clock
 * ran ahead), the redraw re-arms it, and it asks again every two seconds
 * rather than freezing (20 Dec 2026: a countdown stuck at 0:18).
 */
function arrivalClock(at, show) {
    clearInterval(arrivalTimer);
    arrivalShow = show;
    const tick = () => {
        const left = Math.ceil(at - (Date.now() / 1000 + skew));
        if (left <= 0) {
            show(0);
            clearInterval(arrivalTimer);
            const wait = Math.max(0, 2000 - (Date.now() - arrivalKick));
            setTimeout(() => { arrivalKick = Date.now(); refresh(); }, wait);
            return;
        }
        show(left);
    };
    tick();
    arrivalTimer = setInterval(tick, 1000);
}

/** clock is "0:42" for 42 seconds. */
const clock = (secs) => `${Math.floor(secs / 60)}:${String(secs % 60).padStart(2, '0')}`;

/** The raid boss just killed, for the K.O. card, and until when it shows. */
let ko = null;
const KO_MS = 5000;
let koTimer = 0;

/**
 * drawCutin fills the raid card in the minute between raid bosses (U5):
 * the dead boss under a K.O. stamp for a few seconds, then the new one's
 * cut-in, which slides in once and holds until she arrives.
 */
function drawCutin(st) {
    const box = $('#cutin');
    const t = st.threat;
    if (t.at) skew = t.at - Date.now() / 1000;
    if (!t.arrives) {
        clearTimeout(koTimer);
        box.hidden = true;
        box.replaceChildren();
        delete box.dataset.shown;
        return;
    }
    box.hidden = false;
    if (ko && Date.now() < ko.until) {
        if (box.dataset.shown === `ko-${ko.boss.idx}`) {
            if (arrivalShow) arrivalClock(t.arrives, arrivalShow);
            return;
        }
        clearTimeout(koTimer);
        box.dataset.shown = `ko-${ko.boss.idx}`;
        box.className = 'cutin';
        box.style.setProperty('--sig', ko.boss.colour || 'var(--accent)');
        const panel = el('div', 'ko-panel');
        const pic = el('div', 'sprite');
        pic.dataset.rank = `Raid ${fmt(ko.boss.idx + 1)}`;
        pic.dataset.ko = '';
        pic.innerHTML = ko.boss.sprite ? `<img class="boss-art" src="${ko.boss.sprite}" alt="" width="128" height="128">` : `<div class="boss-art">${bossSVG()}</div>`;
        const text = el('div', 'ko-text');
        const sub = el('div', 'ko-sub');
        const left = el('span', 'num');
        sub.append(ko.finisher ? `Finished by ${ko.finisher} · ` : '', 'next boss in ', left);
        // One that got away (R2) says so, without the K.O. stamp.
        const fled = ko.outcome === 'escaped' || ko.outcome === 'wounded';
        const what = ko.outcome === 'escaped' ? 'got away' : ko.outcome === 'wounded' ? 'got away wounded' : 'defeated';
        text.append(nums(el('div', 'ko-what'), `Raid ${fmt(ko.boss.idx + 1)} ${what}`), el('div', 'ko-name', ko.boss.name), sub);
        panel.append(pic, el('div', 'stamp', fled ? 'FLED' : 'K.O.'), text);
        box.replaceChildren(panel);
        arrivalClock(t.arrives, (n) => { left.textContent = clock(n); });
        koTimer = setTimeout(() => drawCutin(state), ko.until - Date.now());
        return;
    }
    const b = st.raid;
    if (box.dataset.shown === `in-${b.idx}`) {
        if (arrivalShow) arrivalClock(t.arrives, arrivalShow);
        return;
    }
    // It slides in once: not again when the page redraws or reloads mid-minute.
    const slide = box.dataset.shown !== undefined || Date.now() / 1000 - (t.arrives - 60) < 8;
    box.dataset.shown = `in-${b.idx}`;
    box.className = `cutin${slide ? ' slide' : ''}`;
    box.style.setProperty('--sig', b.colour || 'var(--accent)');
    const band = el('div', 'band');
    const parts = [band];
    if (b.sprite) {
        const img = el('img', 'big');
        img.src = b.sprite;
        img.alt = '';
        parts.push(img);
    }
    const txt = el('div', 'txt');
    const when = el('div', 'incoming');
    txt.append(when, el('div', 'nm', b.name));
    if (b.title) txt.append(el('div', 'ep', b.title));
    if (b.blurb) txt.append(el('div', 'fl', b.blurb));
    parts.push(txt);
    if (b.mutator_name) {
        const m = el('div', 'mods');
        const c = el('span', `m mut mut-${b.mutator}`, b.mutator_name);
        term(c, 'mutator', `${b.mutator_name}: ${b.mutator_desc}`);
        m.append(c);
        parts.push(m);
    }
    box.replaceChildren(...parts);
    arrivalClock(t.arrives, (n) => nums(when, `Incoming · Raid ${fmt(b.idx + 1)} · ${clock(n)}`));
}

function drawThreat(st) {
    const t = st.threat;
    const p = $('#threat');
    p.replaceChildren();
    $('#raid').classList.toggle('arriving', !!t.arrives);
    drawCutin(st);
    // A minute between raid bosses: the kill has its moment, and damage in
    // that minute doesn't count. The cut-in covers the card meanwhile.
    if (t.arrives) return;
    clearInterval(arrivalTimer);
    // One status line (U11): tiring first when it matters, then its next
    // attack, then Rally.
    const parts = [];
    // Its clock runs on chat time (R1): it carries on for up to ten minutes
    // after the last message from a person, then waits for the next one.
    const real = Date.now() / 1000;
    const paused = !!t.clock_stops && real >= t.clock_stops;
    const now = t.clock_stops ? Math.min(real, Math.max(t.clock_stops, t.at)) : real;
    let life;
    if (now < t.tire_from) {
        life = el('span', 'tiring', `Tires in ${timeLeft(Math.ceil(t.tire_from - now))} of chat${paused ? ' (paused)' : ''}`);
    } else if (now < t.tire_to) {
        const gone = Math.round((100 * (now - t.tire_from)) / (t.tire_to - t.tire_from));
        life = el('span', 'tired', `Tiring: ${gone}% of its HP gone`);
    } else {
        life = el('span', 'tired', 'Worn out');
        life.append(el('span', 'tiring', ': the next hit kills it'));
    }
    const from = Math.round(4 - (t.tire_to - t.tire_from) / 3600);
    tip(life, `This raid boss starts tiring after ${from} hours of chat, losing HP evenly until it has none at 4 hours. Its clock runs only while people chat: a quiet spell counts ten minutes at most${paused ? ', and it has stopped until the next message' : ''}. The damage already on it counts.`).tabIndex = -1;
    const attack = el('span', 'attack', t.next_pct
        ? `Hits back ${t.share}% of your HP at ${t.next_pct}%`
        : 'No more attacks');
    // Worn out or tiring reads first; otherwise the attack does.
    if (now >= t.tire_from) parts.push(life, attack);
    else parts.push(attack, life);
    if (t.rage) parts.push(el('span', 'rage-tag', 'Can fly into a rage'));
    // Overheat (R4): your share of the cap this window, and when it cools
    // once you've hit it.
    const heat = st.me?.heat;
    if (heat && heat.dealt > 0 && heat.cools > real) {
        const full = heat.dealt >= heat.cap;
        const h = el('span', full ? 'heat hot' : 'heat',
            full ? `Overheated: cools in ${timeLeft(Math.ceil(heat.cools - real))}` : `Heat ${Math.min(99, Math.floor(100 * heat.dealt / heat.cap))}%`);
        tip(h, `Overheat: you can take at most a tenth of a raid boss's hit points (${fmt(heat.cap)} on this one) in any ten minutes. Past that your messages still hit your own boss but not the raid boss until your gun cools. Vorpal, Mega Vorpal and Thunderclap cut through.`).tabIndex = -1;
        parts.push(h);
    }
    if (t.rally.length) {
        const r = el('span', 'rally', st.me
            ? `Rally +${Math.round(t.rally_bonus * 100)}%`
            : `${t.rally.length} rallying`);
        tip(r, `Rally: each other player who has hit this boss, isn't knocked out and has chatted in the last hour adds 10% to your raid damage, up to 50%, and the extra counts as their damage. Now: ${t.rally.join(', ')}.`).tabIndex = -1;
        parts.push(r);
    }
    parts.forEach((x, i) => {
        if (i) p.append(el('span', 'sep', ' · '));
        p.append(x);
    });
    // A mark at every tenth where it hits back (U7): passed ones dim, the
    // next one lit.
    const bar = $('#raid [data-bar]');
    bar.querySelectorAll('.mark').forEach((m) => m.remove());
    const left = 100 * Math.max(0, st.raid.hp - st.raid.dmg) / st.raid.hp;
    for (let pct = 90; pct >= 10; pct -= 10) {
        const m = el('i', `mark${pct === t.next_pct ? ' next' : pct > left ? ' past' : ''}`);
        m.style.left = `${pct}%`;
        bar.append(m);
    }
}

/** The shop's crates and chests start folded (U18); opening them is remembered. */
const SHOP_KEY = 'slop:shop-chests';

/** drawShop lists what slopcoin buys in two groups (U18): the everyday
 * things (kits, keys, today's deal) open, the crates and chests folded to a
 * line with their count and prices. Each is a short row, its full card on
 * hover and pinned open (blurb whole, with Buy) on a click or tap. */
function drawShop(st, me) {
    nums($('#shop-coins'), `${fmt(me.slopcoin)} slopcoin`);
    const ul = $('#shop-list');
    // A card pinned open stays open across a redraw (coins came in), on the new row.
    const open = pinned && ul.contains(pinned.li) ? pinned.li.dataset.thing : '';
    if (open) closePin();
    ul.replaceChildren();
    const chests = st.shop.filter((x) => x.kind === 'chest' && !x.deal);
    const everyday = [...st.shop.filter((x) => x.deal), ...st.shop.filter((x) => x.kind !== 'chest' && !x.deal)];
    const shut = localStorage.getItem(SHOP_KEY) !== 'open';
    const row = (s) => {
        const r = shopCard(s, me);
        r.classList.add('row');
        tipCard(r, () => shopCard(s, me));
        r.dataset.thing = s.thing;
        r.setAttribute('role', 'button');
        r.setAttribute('aria-expanded', 'false');
        r.addEventListener('click', (ev) => {
            if (ev.target.closest('button')) return; // Buy buys; the rest of the row opens the card
            if (pinned?.li === r) closePin();
            else pinCard(r, () => shopCard(s, me));
        });
        r.addEventListener('keydown', (ev) => {
            if (ev.target === r && (ev.key === 'Enter' || ev.key === ' ')) { ev.preventDefault(); r.click(); }
        });
        const li = el('li');
        li.append(r);
        return li;
    };
    for (const s of everyday) ul.append(row(s));
    if (chests.length) {
        const prices = chests.map((x) => x.price);
        const head = el('li', 'shop-fold');
        const t = el('button', 'shop-toggle');
        t.type = 'button';
        t.setAttribute('aria-expanded', String(!shut));
        t.append(el('span', 'st-name', 'Crates and chests'), nums(el('span', 'tag'), `${chests.length} · ${short(Math.min(...prices))}–${short(Math.max(...prices))}`));
        t.addEventListener('click', () => {
            localStorage.setItem(SHOP_KEY, shut ? 'open' : 'shut');
            closePin();
            drawShop(st, me);
            markMore();
        });
        head.append(t);
        ul.append(head);
        if (!shut) for (const s of chests) ul.append(row(s));
    }
    if (open) {
        const r = ul.querySelector(`[data-thing="${open}"]`);
        if (r) pinCard(r, () => shopCard(st.shop.find((x) => x.thing === open), me));
    }
}

/** shopCard is one thing in the shop: sprite, name, blurb and Buy. */
function shopCard(s, me) {
    const box = el('div', 'item shop-item');
    const head = el('div', 'item-head');
    const i = icon({ kind: 'kit', thing: s.thing });
    if (i) head.append(i);
    head.append(el('div', 'item-name', s.name));
    if (s.deal) {
        box.classList.add('deal');
        head.append(el('span', 'deal-tag', 'Today'));
    }
    box.append(head, el('div', 'lines', s.desc));
    const row = el('div', 'item-actions');
    const b = nums(el('button'), `Buy · ${fmt(s.price)}`);
    b.disabled = me.slopcoin < s.price || (s.deal && me.deal_bought);
    if (s.deal && me.deal_bought) b.title = 'Bought today: a new deal at midnight (UTC)';
    else if (b.disabled) b.title = `Costs ${fmt(s.price)} slopcoin`;
    b.addEventListener('click', () => act('/api/buy', { thing: s.thing }, b));
    row.append(b);
    box.append(row);
    return box;
}

/* ---- The Slop Exchange ---- */

/** Listing lengths a seller can pick, in hours (matching ListingHours). */
const LISTING_HOURS = [1, 6, 12, 24, 48];

/** Each listing's countdown and when it ends, ticked once a second. */
let auctionClocks = [];
setInterval(() => {
    for (const c of auctionClocks) c.e.textContent = auctionLeft(Math.max(0, (c.ends - Date.now()) / 1000));
}, 1000);

/** auctionLeft is "2 h 5 min", "12 min" or, at the very end, "45 s". */
function auctionLeft(secs) {
    if (secs <= 0) return 'ending';
    return secs < 60 ? `${Math.ceil(secs)} s` : timeLeft(secs);
}

/** drawExchange lists the power-ups for sale (cheapest first for each) and the newest sales. */
function drawExchange(st, me) {
    const ls = st.exchange || [];
    nums($('#exchange-count'), ls.length ? `${ls.length} for sale` : '');
    $('#exchange-empty').hidden = ls.length > 0;
    $('#exchange-empty').textContent = me
        ? 'Nothing for sale. Press Sell on a power-up in your bag to put it up here.'
        : 'Nothing for sale just now.';
    const ul = $('#listings');
    ul.replaceChildren();
    auctionClocks = [];
    for (const l of ls) {
        const it = l.item;
        // One compact row: sprite, name and seller, then price, time left and Buy.
        const box = el('div', `item listing pu${l.mine ? ' mine' : ''}`);
        if (it.color) box.style.setProperty('--pc', it.color);
        const head = tipCard(el('div', 'item-head'), () => itemCard(it));
        const i = icon(it, 1);
        if (i) head.append(i);
        const text = el('div', 'ltext');
        const nm = el('div', 'item-name', it.name);
        nm.style.color = `color-mix(in srgb, ${it.color}, var(--ink) var(--pc-ink))`;
        const clock = el('span', 'left');
        auctionClocks.push({ e: clock, ends: Date.now() + l.left * 1000 });
        clock.textContent = auctionLeft(l.left);
        // A long seller's name is cut short; the time left always shows.
        const who = el('div', 'who-line');
        const seller = el('span', 'seller', l.mine ? 'Yours' : l.seller);
        if (!l.mine) seller.title = l.seller;
        who.append(seller, '·', clock);
        text.append(nm, who);
        head.append(text);
        box.append(head);
        if (me) box.append(listingActions(l, me));
        else box.append(nums(el('span', 'bid'), fmt(l.price)));
        const li = el('li');
        li.append(box);
        ul.append(li);
    }
    const news = $('#exchange-news');
    news.replaceChildren(...(st.exchange_news || []).map((e) => {
        const li = el('li');
        li.append(el('span', '', e.text.replace(/^🏷️\s*/, '')), el('span', 'n', ago(e.at)));
        return li;
    }));
}

/** listingActions: the seller can take it back; others buy it at the price. */
function listingActions(l, me) {
    const row = el('div', 'item-actions');
    if (l.mine) {
        const b = el('button', '', 'Take back');
        b.title = 'Take it off the Exchange and put it back in your bag';
        b.addEventListener('click', () => confirmTwice(b, 'Take it back?', () => act('/api/exchange/withdraw', { id: l.id }, b)));
        row.append(b);
        return row;
    }
    const b = nums(el('button', 'buy-now'), `Buy · ${fmt(l.price)}`);
    b.disabled = me.slopcoin < l.price;
    if (b.disabled) b.title = `Costs ${fmt(l.price)} slopcoin; you have ${fmt(me.slopcoin)}`;
    b.addEventListener('click', () => confirmTwice(b, `Pay ${fmt(l.price)}?`, () => act('/api/exchange/buy', { id: l.id }, b)));
    row.append(b);
    return row;
}

/** confirmTwice: the first press asks (the button shows `ask`), a second within 4 s does it. */
function confirmTwice(b, ask, go) {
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

/** extractDialog asks which power-up an Extractor takes out of the worn weapon. */
function extractDialog(it) {
    const w = state?.me?.items.find((i) => i.equipped && i.kind === 'weapon');
    const d = $('#sell-dialog');
    d.replaceChildren(el('h2', '', 'Extractor'), el('p', 'muted', 'Which power-up should come out? It goes back in your bag.'));
    const list = el('div', 'extract-list');
    (w?.powerups || []).forEach((p, slot) => {
        const b = el('button', 'chip', p.name);
        b.style.setProperty('--pc', p.color);
        b.addEventListener('click', () => {
            d.close();
            act('/api/extract', { id: it.id, slot });
        });
        list.append(b);
    });
    const cancel = el('button', 'quiet', 'Cancel');
    cancel.addEventListener('click', () => d.close());
    d.append(list, cancel);
    d.showModal();
}

/** sellDialog asks how to sell a power-up: to the game now, or on the Exchange at a price. */
function sellDialog(it) {
    const d = $('#sell-dialog');
    d.replaceChildren();
    // A power-up in its own colour, as on its tile in the bag.
    const card = el('div', it.kind === 'powerup' ? 'item powerup' : `item r${it.rarity}`);
    if (it.color) card.style.setProperty('--pc', it.color);
    const head = el('div', 'item-head');
    const i = icon(it);
    if (i) head.append(i);
    head.append(el('div', 'item-name', it.name));
    card.append(head);
    d.append(el('h2', '', 'Sell'), card);

    const choose = el('div', 'sell-choices');
    const now = nums(el('button'), `Sell now · ${fmt(it.sell)}`);
    now.addEventListener('click', () => {
        d.close();
        act('/api/sell', { id: it.id });
    });
    const list = el('button', 'primary', 'Put it on the Exchange');
    choose.append(now, list);
    const blurb = el('p', 'muted', 'Sell it to the game now, or put it on the Slop Exchange at your own price for another player to buy.');
    const cancel = el('button', 'quiet', 'Cancel');
    cancel.addEventListener('click', () => d.close());
    d.append(blurb, choose, cancel);

    list.addEventListener('click', () => {
        const form = el('form', 'list-form');
        form.method = 'dialog';
        const field = (label, input, hint) => {
            const l = el('label', '');
            l.append(el('span', '', label), input);
            if (hint) l.append(el('small', 'muted', hint));
            return l;
        };
        const price = el('input');
        Object.assign(price, { type: 'number', min: 1, step: 1, required: true, value: Math.max(1, it.sell * 3) });
        price.inputMode = 'numeric';
        const hours = el('select');
        for (const h of LISTING_HOURS) {
            const o = el('option', '', `${h} hour${h === 1 ? '' : 's'}`);
            o.value = h;
            o.selected = h === 24;
            hours.append(o);
        }
        form.append(
            field('Price', price, `The game would pay ${fmt(it.sell)}. The first player to pay your price gets it.`),
            field('Length', hours),
        );
        const go = el('button', 'primary', 'List it');
        go.type = 'submit';
        const back = el('button', 'quiet', 'Cancel');
        back.type = 'button';
        back.addEventListener('click', () => d.close());
        const row = el('div', 'sell-choices');
        row.append(go, back);
        form.append(row);
        form.addEventListener('submit', (e) => {
            e.preventDefault();
            d.close();
            act('/api/exchange/list', { id: it.id, price: Math.floor(Number(price.value)), hours: Number(hours.value) });
        });
        blurb.replaceWith(form);
        choose.remove();
        cancel.remove();
        price.focus();
    });
    d.showModal();
}

function drawAdrenaline(me) {
    const cap = me.max_adrenaline || 100; // more with Energy
    const a = Math.min(cap, me.adrenaline);
    const bar = $('#adrenaline');
    bar.setAttribute('aria-valuenow', Math.floor(a));
    bar.setAttribute('aria-valuemax', Math.floor(cap));
    $('span', bar).style.width = `${(100 * a) / cap}%`;
    // What's free, and what running artefacts are holding (nothing said when nothing is held).
    const held = Math.floor(cap) - Math.floor(a);
    const at = $('#adrenaline-text');
    at.replaceChildren(`${fmt(Math.floor(a))} / ${fmt(Math.floor(cap))} `, term(el('span', '', 'free'), 'free'), held > 0 ? ` · ${fmt(held)} held` : '');
    const arts = me.items.filter((i) => i.kind === 'artefact');
    const ready = [...new Set(arts.filter((i) => !i.why).map((i) => i.name))];
    const how = 'An artefact holds its cost of the bar while it runs and gives it back when it ends.';
    tip(bar, !arts.length ? `${how} You have no artefacts.`
        : ready.length ? `${how} Enough free for: ${ready.join(', ')}.` : `${how} Not enough free for any of your artefacts.`).tabIndex = -1;
    const boost = $('#boost');
    const fx = $('#effects');
    // A × waiting for its second click survives the redraw a message brings.
    if (boost.querySelector('.armed') || fx.querySelector('.armed')) return;
    boost.hidden = me.boost <= 1;
    if (me.boost > 1) {
        nums(boost, `${me.boost}× damage · ${timeLeft(me.boost_left)} left`);
        boost.append(stopButton('damage', `${me.boost}× damage`));
    }
    // The other artefacts running, a chip each, with a × to stop it.
    fx.replaceChildren(...(me.effects || []).map((e) => {
        const c = nums(el('span', `boost fx fx-${e.effect}`), `${e.name} · ${timeLeft(e.left)}`);
        if (e.effect !== 'hourglass') c.append(stopButton(e.effect, e.name));
        return c;
    }));
    if (me.second_wind) {
        fx.append(tip(el('span', `boost fx fx-wind${me.second_wind === 'spent' ? ' spent' : ''}`), me.second_wind === 'ready'
            ? 'Second Wind: the next knockout leaves you on 1 HP instead.'
            : 'Second Wind is spent: it comes back when you kill your own boss.'));
        fx.lastChild.textContent = `Second Wind · ${me.second_wind}`;
    }
}

/**
 * stopButton is a running artefact's ×: it ends it early (asks twice), and
 * what it held of the adrenaline bar is free again, so a gun with a smaller
 * bar can be worn (20 Dec 2026, the user). No refund.
 */
function stopButton(effect, name) {
    const b = el('button', 'fx-stop', '×');
    b.type = 'button';
    b.setAttribute('aria-label', `Stop ${name}`);
    tip(b, `Stop ${name} now. Its adrenaline is free again; the artefact is used up.`);
    b.addEventListener('click', () => confirmTwice(b, 'Stop?', () => {
        b.classList.remove('armed'); // so the redraw that follows isn't held back
        act('/api/deactivate', { effect }, b);
    }));
    return b;
}

/** timeLeft is a short "7 min" or "1 h 50 min". */
function timeLeft(secs) {
    const m = Math.ceil(secs / 60);
    return m < 60 ? `${m} min` : `${Math.floor(m / 60)} h${m % 60 ? ` ${m % 60} min` : ''}`;
}

/** A boss's line at the end of an event's text, in quotes (U6). */
const TAUNT = / "([^"]+)"$/;

/**
 * eventLine reads a boss event for Recent (U15): which boss (from the cast,
 * so her name can be in her colour), the rest of the line with the viewer's
 * own name as "you", her line if she said one, and whether it's about them.
 */
function eventLine(e, me) {
    let text = e.text.replace(/\uFE0F/g, '');
    const said = text.match(TAUNT)?.[1] || '';
    text = text.replace(TAUNT, '');
    const icon = text.match(/^(\p{Extended_Pictographic}\s*)/u)?.[1] || '';
    text = text.slice(icon.length);
    // The longest cast name the line starts with (variants carry a prefix: "Mega-Yuki").
    const c = cast.filter((x) => new RegExp(`^(\\w+-)?${x.name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}\\b`).test(text))
        .sort((a, b) => b.name.length - a.name.length)[0];
    let boss = '';
    if (c) {
        boss = text.slice(0, text.indexOf(c.name) + c.name.length);
        text = text.slice(boss.length);
    } else if (e.short) {
        text = e.short.replace(/\uFE0F/g, '').slice(icon.length); // an older line: its short form
    }
    const mine = !!me && new RegExp(`(^|[\\s,(])${me.name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}([\\s,.:)]|$)`).test(text);
    if (mine && e.kind === 'knockout') text = text.replace(me.name, 'you');
    return { icon, boss, colour: c?.colour, rest: text, said, mine };
}

/** eventRow draws one boss event (or a run of her attacks) for Recent. */
function eventRow(e, me, run = []) {
    const l = eventLine(e, me);
    const li = el('li', `ev-${e.kind}${l.mine || run.some((x) => eventLine(x, me).mine) ? ' ev-me' : ''}`);
    const what = el('span', 'ev');
    if (l.icon) what.append(el('span', 'ev-icon', l.icon.trim()), ' ');
    if (l.boss) {
        const b = el('span', 'bname', l.boss);
        if (l.colour) b.style.setProperty('--sig', l.colour);
        what.append(b);
    }
    if (run.length > 1) {
        // A run of attacks from one boss: one line, opened for each one.
        const pcts = run.map((x) => x.text.match(/at (\d+)%/)?.[1]).filter(Boolean).reverse();
        const d = el('details', 'ev-run');
        const sum = el('summary');
        sum.append(nums(el('span', ''), ` hit back ${run.length} times${pcts.length ? `: ${pcts.map((p) => `${p}%`).join(', ')}` : ''}`));
        d.append(sum);
        for (const x of run) {
            const one = el('div', 'ev-one');
            nums(one, (x.short || eventLine(x, me).rest).replace(/\uFE0F/g, ''));
            d.append(one);
        }
        what.append(d);
    } else {
        what.append(l.rest);
    }
    if (l.said && e.kind !== 'attack') what.append(el('div', 'said', `“${l.said}”`));
    li.append(what, el('span', 'n', ago(e.at)));
    return li;
}

function drawFeed(st) {
    const events = $('#events');
    events.replaceChildren();
    // Boss attacks: red only for the lines about you (U15); a boss's attacks
    // in a row fold into one line.
    const rows = [];
    for (const e of st.events) {
        const last = rows[rows.length - 1];
        if (last && e.kind === 'attack' && last.kind === 'attack' && eventLine(e, st.me).boss === eventLine(last.run[0], st.me).boss) {
            last.run.push(e);
        } else rows.push({ kind: e.kind, run: [e] });
    }
    const shown = rows.slice(0, 6);
    $('#events-h').hidden = !shown.length;
    for (const r of shown) events.append(eventRow(r.run[0], st.me, r.run));
    const kills = $('#kills');
    kills.replaceChildren();
    $('#kills-h').hidden = !st.kills.length;
    // A run of one player's ladder kills in a row folds into one line.
    const runs = [];
    for (const k of st.kills) { // newest first
        const r = runs[runs.length - 1];
        if (r && k.kind !== 'raid' && r.kind !== 'raid' && r.user === k.user) {
            r.first = k.boss;
            r.n++;
            r.drops = [...r.drops, ...k.drops];
        } else runs.push({ ...k, n: 1, last: k.boss });
    }
    for (const k of runs.slice(0, 5)) {
        const li = el('li');
        const what = el('span', '');
        // How it ended (R2): killed, or it got away (wounded) with the share
        // players did.
        if (k.kind === 'raid' && k.outcome === 'escaped') what.append(bossName(k.boss), nums(el('span', 'got-away'), ` got away (${Math.floor(k.done * 100)}% done)`));
        else if (k.kind === 'raid' && k.outcome === 'wounded') what.append(bossName(k.boss), nums(el('span', 'got-away'), ` got away wounded (${Math.floor(k.done * 100)}% done)`));
        else if (k.kind === 'raid') what.append(bossName(k.boss), ' defeated');
        else if (k.n > 1) what.append(`${k.user} beat `, bossName(k.first), ' → ', bossName(k.last), ` (${k.n})`);
        else what.append(`${k.user} beat `, bossName(k.boss));
        if (k.finisher) what.append(el('div', 'sub', `Finished by ${k.finisher}`));
        if (k.awards?.length) {
            // Raid awards (an extra drop each), announcer style.
            const aw = el('div', 'awards');
            for (const a of k.awards) {
                const one = el('span', 'aw');
                one.append(award(a.award), ` ${a.name}`);
                aw.append(one);
            }
            tip(aw, 'Raid awards: an extra drop each. First Blood landed the first hit, Chatterbox sent the most messages that hit it, Head Shot the biggest one, Medic revived the most friends, Punching Bag took the most of its attacks.').tabIndex = -1;
            what.append(aw);
        }
        const notable = k.drops.filter((d) => d.notable);
        if (notable.length) {
            const drops = el('div', 'drops');
            notable.forEach((d, i) => {
                if (i) drops.append(' · ');
                drops.append(`${d.name}: `, el('span', `drop-name r${d.rarity}`, d.item));
            });
            what.append(drops);
        }
        li.append(what, el('span', 'n', ago(k.at)));
        kills.append(li);
    }
    // Recent hits, one row per player: their total and what happened,
    // the most recently active first.
    const hits = $('#hits');
    hits.replaceChildren();
    if (!st.hits.length) {
        hits.append(el('li', 'empty', `No hits yet. Say something in ${st.channel}.`));
        return;
    }
    const byUser = new Map();
    for (const h of st.hits) { // newest first
        let g = byUser.get(h.user);
        if (!g) byUser.set(h.user, g = { name: h.name, raid: 0, msgs: 0, voice: 0, crits: 0, poison: 0, thorns: 0, vorpal: 0, special: {}, found: [], at: h.at });
        for (const sp of h.special || []) g.special[sp] = (g.special[sp] || 0) + 1;
        g.raid += h.raid;
        if (h.kind === 'poison') g.poison++; else if (h.kind === 'thorns') g.thorns++; else if (h.kind === 'voice') g.voice++; else g.msgs++;
        if (h.crit) g.crits++;
        if (h.vorpal) g.vorpal++;
        if (h.found) g.found.push(h.found);
    }
    for (const g of [...byUser.values()].slice(0, 12)) {
        // Who and their raid damage on top; what happened and when underneath.
        const li = el('li', 'chat');
        const what = el('span', 'what');
        const bits = [];
        if (g.msgs) bits.push(`${g.msgs} message${g.msgs === 1 ? '' : 's'}`);
        if (g.voice) bits.push(`${g.voice} min in voice`);
        what.append(el('span', 'sub', bits.join(' · ')));
        if (g.crits) what.append(' ', el('span', 'crit-tag', `${g.crits} crit${g.crits === 1 ? '' : 's'}`));
        if (g.poison) what.append(' ', el('span', 'poison-tag', `${g.poison} poison`));
        if (g.thorns) what.append(' ', el('span', 'special-tag', `${g.thorns > 1 ? `${g.thorns} × ` : ''}thorns`));
        if (g.vorpal) what.append(' ', el('span', 'vorpal-tag', 'vorpal'));
        for (const [sp, n] of Object.entries(g.special)) {
            what.append(' ', el('span', 'special-tag', `${n > 1 ? `${n} × ` : ''}${SPECIAL[sp] || sp}`));
        }
        if (g.found.length) what.append(el('span', 'found', `found ${g.found.join(', ')}`));
        li.append(el('span', 'cname', g.name), el('span', `raid${g.raid ? '' : ' none'}`, `${short(g.raid)} raid`), what, el('span', 'n', ago(g.at)));
        hits.append(li);
    }
}

/** SPECIAL names the unique effects in the feed. */
const SPECIAL = { double: 'double tap', thunder: 'thunderclap', execute: 'execute', echo: 'echo', chain: 'chain crit', megavorpal: 'MEGA VORPAL', opener: 'opener', aftershock: 'aftershock', overheat: 'overheated' };

/** bark shows a boss's line in a speech bubble beside her portrait for 4 seconds (U6). */
function bark(card, line) {
    const boss = $('.boss', card);
    $('.bark', boss)?.remove();
    const b = el('div', 'bark', line);
    b.setAttribute('role', 'status');
    boss.append(b);
    setTimeout(() => b.remove(), 4000);
}

/** floatDamage puts a damage number over a sprite. */
function floatDamage(sprite, n, kind) {
    const label = { crit: `Crit ${short(n)}`, chain: `Chain crit ${fmt(n)}`, vorpal: 'Vorpal!', megavorpal: 'MEGA VORPAL!', double: `Double ${fmt(n)}`, thunder: `Thunder ${fmt(n)}`, echo: 'Echo' }[kind] || fmt(n);
    const d = el('div', `dmg ${kind}`.trim(), label);
    sprite.append(d);
    d.addEventListener('animationend', () => d.remove());
    setTimeout(() => d.remove(), 2000);
}

function shake(sprite) {
    sprite.classList.remove('hit');
    void sprite.offsetWidth;
    sprite.classList.add('hit');
}

/** hitEffect plays one hit (or poison tick) on a boss sprite. */
function hitEffect(sprite, h, n, delay) {
    const sp = h.special || [];
    // Effects are tuned for the 128 px sprite: scale offsets (and, for the big guest sprite, pixels) with it.
    const k = sprite.offsetWidth / 128 || 1;
    const kind = sp.includes('megavorpal') ? 'megavorpal' : h.vorpal ? 'vorpal' : sp.includes('thunder') ? 'thunder' : sp.includes('double') ? 'double'
        : h.kind === 'poison' ? 'poison' : sp.includes('chain') ? 'chain' : h.crit ? 'crit' : '';
    setTimeout(() => {
        shake(sprite);
        floatDamage(sprite, n, kind);
    }, delay);
    const special = { vorpal: 'melee/scythe-reap', megavorpal: 'melee/scythe-reap', poison: 'impacts/blunt-hit', crit: 'impacts/crit-hit', chain: 'impacts/crit-hit',
        double: 'melee/double-slash', thunder: 'lightning/zap-hit' }[kind];
    const { id, ...place } = special
        ? { id: special, ...(kind === 'double' ? { dx: -45, dy: 10 } : kind === 'poison' ? TOXIC : {}) }
        : HIT_FX[Math.floor(Math.random() * HIT_FX.length)];
    play(id, sprite, { delay, anchor: [0.5, 0.6], seed: h.id, ...place,
        px: k > 1.5 ? 4 : 2, dx: (place.dx || 0) * k, dy: (place.dy || 0) * k });
    // An echo: a smaller repeat of a plain hit just after, in Echo's colour.
    if (sp.includes('echo')) {
        const e = HIT_FX[(h.id + 1) % HIT_FX.length];
        play(e.id, sprite, { delay: delay + 150, anchor: [0.5, 0.6], seed: h.id + 1, px: k > 1.5 ? 3 : 1.5,
            dx: (e.dx || 0) * k * 0.75, dy: (e.dy || 0) * k * 0.75 });
        setTimeout(() => floatDamage(sprite, 0, 'echo'), delay + 150);
    }
}

/** effects plays what changed since the last update: hits, kills, rages, arrivals and new loot. */
function effects(prev, st) {
    const raidSprite = $('#raid [data-sprite]');
    const mineSprite = $('#mine [data-sprite]');
    const now = Date.now() / 1000;
    // Only hits from the last half minute (a tab coming back doesn't replay old ones),
    // and of a burst only the newest few plain ones; crits, Vorpals and specials always.
    const fresh = st.hits.filter((h) => h.id > lastHit && now - h.at < FRESH_S).reverse();
    const notable = (h) => h.crit || h.vorpal || (h.special || []).length;
    const plainKeep = new Set(fresh.filter((h) => !notable(h)).slice(-4));
    const shown = fresh.filter((h) => notable(h) || plainKeep.has(h)).slice(-8);
    // The killing blow would land on the next boss, already drawn: skip hits on a boss that just died.
    const raidDied = prev && st.raid.idx > prev.raid.idx;
    const mineDied = prev?.me && st.me && st.me.boss.idx > prev.me.boss.idx;
    shown.forEach((h, i) => {
        const delay = i * 350;
        // A knocked-out player's message misses the raid boss: no hit on it.
        if (h.raid > 0 && !raidDied) hitEffect(raidSprite, h, h.raid, delay);
        if (st.me && h.user === st.me.id && !mineDied) hitEffect(mineSprite, h, h.ladder, delay);
        // Your own Vorpal: a glint on your gun, if it's in view.
        const gun = $('#slots .icon.gun');
        if (st.me && h.user === st.me.id && h.vorpal && inView(gun)) {
            play('pickups/collect-burst', gun, { delay, px: 1, palette: ramp('#ff9a3c'), must: true });
        }
    });
    // The raid boss dies: fireworks over her K.O. card; the next one turns
    // up with a puff when her minute is over.
    const koPic = $('#cutin [data-ko]');
    if (raidDied && koPic) {
        const k = koPic.offsetWidth / 128 || 1;
        play('explosions/firework-burst', koPic, { anchor: [0.5, 0.6], px: k > 1.5 ? 4 : 2, must: true });
    } else if (raidDied) {
        play('explosions/firework-burst', raidSprite, { anchor: [0.5, 0.6], px: 2, must: true });
        arrival(raidSprite, st.raid, 900);
    }
    if (prev?.threat.arrives && !st.threat.arrives) arrival(raidSprite, st.raid);
    if (mineDied) arrival(mineSprite, st.me.boss);
    // She says something when she hits back (U6): the newest line, for 4 seconds.
    const said = st.events.find((e) => e.id > lastEvent && now - e.at < FRESH_S && TAUNT.test(e.text));
    if (said && !st.threat.arrives) bark($('#raid'), said.text.match(TAUNT)[1]);
    // A raid boss flying into a rage seethes for a few seconds.
    for (const e of st.events.filter((e) => e.id > lastEvent && e.kind === 'rage').slice(0, 1)) {
        const fit = play('status/rage', raidSprite, { anchor: [0.5, 0.95], hold: true, actor: standIn(48, 56) });
        setTimeout(() => fit.stop(), 6000);
    }
    if (knownItems && st.me && !quietLoot) {
        const got = st.me.items.filter((i) => !knownItems.has(i.id));
        if (got.length) {
            lootToast(got); // shown with reduced motion too: the only notice then
            // Out of whichever boss dropped it: the raid boss for its kills, otherwise
            // yours (your own kills, and lucky finds while you hit it). Not for loot
            // that turned up while the tab was away.
            const old = st.hits.length && now - st.hits[0].at > FRESH_S;
            const at = prev && got.some((i) => i.source === prev.raid.name) ? raidSprite : mineSprite;
            const big = got.some((i) => i.kind === 'weapon' && i.rarity >= 6);
            // Mythic and better, or any pet: fireworks first (so they're under the loot), then confetti.
            if (!old && big) play('explosions/firework-burst', at, { anchor: [0.5, 0.2], delay: 700, px: 1.5, must: true });
            if (!old) lootEffect(got.slice(0, 3), at, 450);
            if (!old && (big || got.some((i) => i.kind === 'pet'))) play('ui/confetti', at, { anchor: [0.5, 0.95], delay: 900, px: 2, keep: true, must: true });
        }
    }
}

/** What each section was last drawn from, as JSON. */
const drawn = new Map();

/** changed says whether `data` differs from what section `key` was last drawn from. */
function changed(key, data) {
    const s = JSON.stringify(data);
    if (drawn.get(key) === s) return false;
    drawn.set(key, s);
    return true;
}

/** render redraws the page from `st`, keeping the scroll where it was (the
 * panels are rebuilt by emptying them, which the browser can't anchor to). */
function render(st) {
    const y = scrollY;
    draw(st);
    if (scrollY !== y) scrollTo(scrollX, y);
}

function draw(st) {
    const prev = state;
    state = st;
    const me = st.me;

    const who = $('#who');
    who.replaceChildren();
    if (me) {
        const out = el('button', '', 'Log out');
        out.addEventListener('click', logout);
        who.append(el('strong', '', me.name), el('span', 'coins', `${fmt(me.slopcoin)} slopcoin`), out);
    }

    // Logged out: How to play beside the raid boss (U19); the notice is
    // only for a link that has expired.
    const notice = $('#notice');
    const expired = new URLSearchParams(location.search).get('login') === 'expired';
    notice.hidden = !!me || !expired;
    notice.textContent = 'That link has expired. Ask Evelyn for a new one with /slop.';
    $('#how').hidden = !!me;
    if (!me) drawCastStrip();

    $('#everyone').textContent = `Everyone in ${st.channel}`;
    document.querySelectorAll('[data-channel]').forEach((e) => { e.textContent = st.channel; });
    $('main').classList.toggle('guest', !me);
    const mult = weakMult(me);
    drawBoss($('#raid'), st.raid, mult, `Raid ${fmt(st.raid.idx + 1)}`);
    drawTop(st.raid_top, me?.name);
    if (changed('players', [st.players, me?.id, me?.medkits])) drawPlayers(st.players, me?.id, me?.medkits || 0);
    $('#mine').hidden = !me;
    $('#gear').hidden = !me;
    $('#shop').hidden = !me;
    $('#pot').hidden = !me;
    $('#you').hidden = !me;
    document.querySelectorAll('.jump [data-me]').forEach((a) => { a.hidden = !me; });
    if (me) {
        drawBoss($('#mine'), me.boss, mult, `Boss ${fmt(me.boss.idx + 1)}`);
        const past = me.boss.idx + 1 > st.threat.wall;
        nums($('#mine-num'), `Boss ${fmt(me.boss.idx + 1)} · Wall ${fmt(st.threat.wall)}`);
        $('#mine-num').classList.toggle('past-wall', past);
        term($('#mine-num'), 'wall', past
            ? `You're past the wall (boss ${fmt(st.threat.wall)}): each boss is 20% tougher than the last, and Vorpal kills just the one you're on. Every raid kill moves the wall ${st.threat.wall_per_raid} bosses on.`
            : `Up to the wall (boss ${fmt(st.threat.wall)}) bosses are quick. Every raid kill moves it ${st.threat.wall_per_raid} bosses on.`);
        drawNextStep(me);
        drawLife(me, prev?.me);
        lifeTip(st);
        drawAdrenaline(me);
        drawFinds(me);
        if (changed('jobs', me.jobs)) drawJobs(me);
        // The bag, gear and shop are redrawn only when they change, so a
        // focused button or a click isn't lost to someone else's message.
        if (changed('gear', me.items)) drawGear(me);
        if (changed('shop', [st.shop, me.slopcoin, me.deal_bought])) drawShop(st, me);
        if (changed('pots', st.pots)) drawPots(st);
    }
    // Redrawn only when an auction changes (not as its clock runs), so a bid being typed survives.
    const auctions = (st.exchange || []).map(({ left, ...l }) => l);
    if (changed('exchange', [auctions, st.exchange_news, me?.id, me?.slopcoin])) drawExchange(st, me);
    // A raid kill seen live: her K.O. card shows for a few seconds (U5).
    if (prev && st.raid.idx > prev.raid.idx && st.threat.arrives) {
        const k = st.kills.find((x) => x.kind === 'raid');
        ko = { boss: prev.raid, finisher: k?.finisher || '', outcome: k?.outcome || '', until: Date.now() + KO_MS };
    }
    drawThreat(st);
    drawFeed(st);

    if (lastHit !== null) {
        effects(prev, st);
        youEffects(prev, me, st);
    }
    drawHud(st, prev);
    drawTitle(st, prev);
    markTabs();
    markMore();
    lastHit = st.hits.length ? st.hits[0].id : 0;
    lastEvent = st.events.length ? st.events[0].id : 0;
    if (me) knownItems = new Set(me.items.map((i) => i.id));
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
function drawHud(st, prev) {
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
const SCROLLERS = ['.feed-body', '#shop-list', '.exchange-body'];

/** markMore fades the bottom of a side list while there's more to scroll to,
 * so a cut-off line reads as "more below" rather than a broken card. */
function markMore() {
    for (const s of SCROLLERS) {
        const e = $(s);
        if (e) e.classList.toggle('more', e.scrollHeight - e.scrollTop - e.clientHeight > 2);
    }
}
for (const s of SCROLLERS) $(s)?.addEventListener('scroll', markMore, { passive: true });
addEventListener('resize', markMore);

/**
 * The tab title and icon show the fight (U23): "Rei Kurogane 62% ·
 * Slopmaster" (or "Knocked out · Slopmaster" when you are), a dot while new
 * loot waits unseen, and the raid boss's head as the icon.
 */
let lootDot = false;
function drawTitle(st, prev) {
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

/** act takes an action on the page and shows what happened. */
async function act(path, body, from) {
    // Where it was pressed and what on, noted now: the bag is rebuilt when the answer comes back.
    // (Only bag actions: an Exchange call's id is a listing's, not an item's.)
    const used = /^\/api\/(use|sell)$/.test(path) ? state?.me?.items.find((i) => i.id === body.id) : null;
    const tile = from?.closest('.item');
    // The last of something takes its tile (sometimes its whole bag group)
    // away and the page shrinks under the pin: play those mid-window instead.
    const last = used && (used.kind === 'weapon' || used.kind === 'pet'
        || state.me.items.filter((i) => !i.equipped && i.kind === used.kind && i.thing === used.thing).length <= 1);
    const spot = !tile ? null : last ? { x: innerWidth / 2, y: innerHeight * 0.55 } : pin($('.icon', tile) || tile, [0.5, 1]);
    const r = await fetch(path, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
    });
    const data = await r.json().catch(() => null);
    if (!r.ok) {
        toast(data?.message || 'That didn’t work.', true);
        return;
    }
    const msg = data.message || '';
    toast(msg, /cursed!/i.test(msg));
    // Each effect plays on what it's about if that's in view, otherwise where you pressed.
    const where = (target) => (inView(target) ? target : spot);
    // A "picked up" burst: small on a chip in view, bigger on the tile you pressed.
    const burst = (target, colour, must = true) => {
        const at = where(target);
        play('pickups/collect-burst', at, { px: at === spot ? 2 : 1, palette: ramp(colour), must });
    };
    const life = $('#life'), gear = $('#slots');
    const thing = used?.thing || body.thing;
    // A chest opens after the redraw (below): what came out of it is known now.
    const opened = / held: /.test(msg) && used && spot ? (data.me?.items || []).filter((i) => !knownItems?.has(i.id)) : null;
    if (used?.kind === 'artefact') artefactEffect(thing, where, spot);
    // #slots stays put while render() rebuilds the cards inside it; the weapon is its left half.
    if (/It's cursed!/.test(msg)) play('shadow/curse', where(gear), { anchor: [0.25, 0.8], actor: standIn(40, 40) });
    if (/^The curse lifts/.test(msg)) play('holy/feather-burst', where(gear), { anchor: [0.25, 0.5], px: 1.5 });
    if (thing === 'gold' && /^Your .* is now a /.test(msg)) {
        play('holy/feather-burst', where(gear), { anchor: [0.25, 0.5], px: 1.5, glow: '#ffd166', palette: ['#5c4a12', '#8a6e1c', '#c49a2a', '#e8c24a', '#ffe27a', '#fff6cc'] });
    }
    if (thing === 'medkit') {
        play('holy/heal', where(life), { anchor: [0.5, 0.9], actor: standIn(60, 24) });
    }
    // Spending slopcoin: a "picked up" burst on the row you bought, in slopcoin gold.
    if (/^Bought/.test(msg) && spot) play('pickups/collect-burst', spot, { px: 1.5, palette: ramp('#e8b931') });
    // A chest's contents, a purchase: the effect above says it, effects() mustn't announce them again.
    quietLoot = /^Bought| held: |back in your bag/.test(msg);
    render(data);
    if (opened) openChest(used, opened, last ? spot : null, spot);
    quietLoot = false;
    // After the redraw: the chip that was just filled flashes in the power-up's colour.
    if (/slotted into/.test(msg) && used) {
        const chip = [...document.querySelectorAll('#slots .chip:not(.empty)')].filter((c) => c.textContent === used.name).pop();
        if (chip) {
            chip.classList.add('slotted');
            burst(chip, used.color || '#ffe066');
        }
    }
    // An Upgrade Kit: the new empty slot flashes.
    if (thing === 'upgrade' && /power-up slots\.$/.test(msg)) {
        const slot = [...document.querySelectorAll('#slots .chip.empty')].pop();
        if (slot) {
            slot.classList.add('slotted');
            burst(slot, '#c66cff');
        }
    }
}

/** What each artefact plays when it's used, and on what. */
const ARTEFACT_FX = {
    dd: { text: '2X DAMAGE!' }, td: { text: '3X DAMAGE!' }, qd: { text: 'QUAD DAMAGE!' },
    shield: { colour: '#5fb4ff' }, booster: { colour: '#5fe0d0' }, charm: { colour: '#7cff8a' },
    venom: { colour: '#b07cff' }, vedge: { colour: '#ff7a6a' }, midas: { colour: '#ffd166' }, echo: { colour: '#5fd3ff' },
    focus: { colour: '#ff5a3c' }, deadeye: { text: 'DEADEYE!' },
};
const PURPLE = ['#1a0826', '#3a0f55', '#5e1a8a', '#8a2fc2', '#b85cf0', '#d99cff', '#f2dcff', '#ffffff'];

/** artefactEffect plays an artefact being used. */
function artefactEffect(thing, where, spot) {
    const a = ARTEFACT_FX[thing];
    if (!a) return;
    const life = $('#life');
    // Damage: the announcer over your boss.
    if (a.text) play('ui/level-up', where($('#mine [data-sprite]')), { anchor: [0.5, 0.95], text: a.text, palette: PURPLE, must: true });
    // Shield and Booster wrap your HP bar; with it off screen they're just a
    // burst on the item, not a dome floating over the bag.
    else if (thing === 'shield' && inView(life)) play('holy/divine-shield', life, { anchor: [0.5, 0.9], px: 1, palette: ramp(a.colour), must: true });
    else if (thing === 'booster' && inView(life)) play('holy/blessing', life, { anchor: [0.5, 0.9], px: 1, actor: standIn(60, 24), must: true });
    else play('pickups/collect-burst', spot || life, { px: 2, palette: ramp(a.colour), must: true });
    // The chip for it in the You panel flashes once it's drawn.
    setTimeout(() => $(`#effects .fx-${{ shield: 'shield', booster: 'regen', charm: 'luck', venom: 'venom', vedge: 'vorpal', midas: 'midas', echo: 'echo', focus: 'focus', deadeye: 'deadeye' }[thing]}`)?.classList.add('slotted'), 0);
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

// The help page (#help, #help-<section>) replaces the game; the link in the
// top-right corner goes there and back. The help is fetched once, the first
// time it's opened.
let helpLoaded = false;

async function loadHelp() {
    helpLoaded = true;
    try {
        const r = await fetch('/api/help', { cache: 'no-store' });
        renderHelp(await r.json());
    } catch {
        helpLoaded = false;
        $('#help-body').replaceChildren(el('p', 'card', "Couldn't load the help. Try again in a moment."));
    }
}

function renderHelp(sections) {
    const toc = $('#help-toc');
    const body = $('#help-body');
    toc.replaceChildren();
    body.replaceChildren();
    for (const s of sections) {
        const a = el('a', '', s.title);
        a.href = `#help-${s.id}`;
        const li = el('li');
        li.append(a);
        toc.append(li);

        const card = el('section', 'card help-section');
        card.id = `help-${s.id}`;
        const head = el('div', 'card-head');
        head.append(el('h2', '', s.title));
        card.append(head);
        for (const b of s.blocks) card.append(helpBlock(b));
        // Bosses: where the reader is, from their own state.
        const me = state?.me;
        if (s.id === 'bosses' && me?.ladder_hp) {
            const n = me.boss.idx + 1;
            card.append(el('p', 'help-you', `You're on boss ${n}: ${fmt(me.ladder_hp)} HP before any variant. Boss ${n + 10}: ${fmt(me.ladder10_hp)} HP.`));
        }
        body.append(card);
    }
    showTab();
}

/** A help table cell that is just a number, a percentage, a range or a multiplier. */
const NUM_CELL = /^[−–\-+×x<~]?\d[\d,.]*\s?[%×]?$|^\d+[–-]\d+$|^—$/;

/** markScrolling gives help tables wider than their card a shadow on the right edge. */
function markScrolling() {
    for (const w of document.querySelectorAll('.help-table-wrap')) w.classList.toggle('scrolls', w.scrollWidth > w.clientWidth + 1);
}
addEventListener('resize', markScrolling);

function helpBlock(b) {
    if (b.kind === 'list') {
        const ul = el('ul', 'help-list');
        // "Term: what it means" puts the term in bold.
        for (const i of b.items) {
            const m = i.match(/^([^:]{2,24}): (.*)$/s);
            const li = el('li', '', m ? null : i);
            if (m) li.append(el('strong', '', m[1]), `: ${m[2]}`);
            ul.append(li);
        }
        return ul;
    }
    if (b.kind === 'table') {
        const wrap = el('div', 'help-table-wrap');
        const t = el('table', 'help-table');
        const hr = el('tr');
        for (const c of b.cols) hr.append(el('th', '', c));
        const thead = el('thead');
        thead.append(hr);
        const tbody = el('tbody');
        b.rows.forEach((row, i) => {
            const tr = el('tr');
            row.forEach((cell, j) => {
                // Long text wraps; numbers and names stay on one line.
                const td = el('td', cell.length > 28 ? 'wrap' : NUM_CELL.test(cell) ? 'num' : '', cell);
                if (j === 0 && b.colors?.[i]) td.style.color = b.colors[i];
                tr.append(td);
            });
            tbody.append(tr);
        });
        t.append(thead, tbody);
        wrap.append(t);
        return wrap;
    }
    return el('p', '', b.text);
}

/** The page showing: the game, the Season tab (U14) or Help. */
function view() {
    if (location.hash.startsWith('#help')) return 'help';
    if (location.hash.startsWith('#season')) return 'season';
    if (location.hash.startsWith('#changes')) return 'changes';
    return 'game';
}

function showTab() {
    const v = view();
    // A link to part of the game (#shop, #bag-title...) opens its tab on a phone.
    const part = v === 'game' && TAB_OF[location.hash.slice(1)];
    if (part) {
        setPhoneTab(part, false);
        document.getElementById(location.hash.slice(1))?.scrollIntoView();
    }
    $('.layout').hidden = v !== 'game';
    $('#help').hidden = v !== 'help';
    $('#season').hidden = v !== 'season';
    $('#changes').hidden = v !== 'changes';
    document.querySelectorAll('.views [data-view]').forEach((a) => {
        if (a.dataset.view === v) a.setAttribute('aria-current', 'page');
        else a.removeAttribute('aria-current');
    });
    document.body.dataset.view = v;
    if (state) drawHud(state, null);
    if (v === 'season') loadSeason();
    if (v === 'changes') loadChanges();
    if (v !== 'help') return;
    if (!helpLoaded) {
        loadHelp();
        return;
    }
    markScrolling();
    const target = location.hash.length > 5 ? document.getElementById(location.hash.slice(1)) : null;
    if (target) target.scrollIntoView();
}

/** loadChanges fills the Changes view (the changelog), newest first. */
async function loadChanges() {
    const body = $('#changes-body');
    try {
        const r = await fetch('/api/changes', { cache: 'no-store' });
        if (!r.ok) throw new Error(r.status);
        body.replaceChildren();
        for (const e of await r.json()) {
            const sec = el('section', 'change');
            const when = new Date(`${e.date}T12:00:00Z`).toLocaleDateString('en-GB', { day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC' });
            const h = el('h3', 'change-head');
            h.append(el('span', '', e.title), nums(el('span', 'tag'), when));
            const ul = el('ul', 'help-list');
            for (const i of e.items) ul.append(el('li', '', i));
            sec.append(h, ul);
            body.append(sec);
        }
    } catch {
        body.replaceChildren(el('p', '', "Couldn't load the changes. Try again in a moment."));
    }
}

/* ---- The Season tab (U14) and the bestiary (U8) ---- */

/** The season's cast as the viewer knows them (/api/cast), by name and id. */
let cast = [];
async function loadCast() {
    try {
        const r = await fetch('/api/cast', { cache: 'no-store' });
        if (r.ok) cast = await r.json();
    } catch {
        // the page works without it: no colours in Recent, no cast strip
    }
    if (state) render(state);
}

/** castOf finds a cast member by id, or by a boss's shown name (variant prefix and all). */
function castOf(idOrName) {
    return cast.find((c) => c.id === idOrName)
        || cast.filter((c) => idOrName?.endsWith(c.name)).sort((a, b) => b.name.length - a.name.length)[0];
}

async function loadSeason() {
    try {
        const r = await fetch('/api/season', { cache: 'no-store' });
        if (!r.ok) throw new Error(r.status);
        renderSeason(await r.json());
    } catch {
        $('#season-sum').textContent = "Couldn't load the season. Try again in a moment.";
    }
}

function renderSeason(sv) {
    $('#season-title').textContent = `Season ${sv.season}`;
    const day = sv.started ? Math.floor((Date.now() / 1000 - sv.started) / 86400) + 1 : 0;
    nums($('#season-tag'), day ? `Day ${day}` : '');
    const sum = $('#season-sum');
    sum.replaceChildren();
    const b = (n) => el('b', '', n);
    if (sv.raid_kills) sum.append(b(fmt(sv.raid_kills)), ` raid boss${sv.raid_kills === 1 ? '' : 'es'} killed; the biggest had `, b(short(sv.biggest)), ' hit points (the server\'s score). ');
    else sum.append('No raid boss killed yet. ');
    sum.append('The ladder\'s wall is at boss ', b(fmt(sv.wall)), '.');

    drawBestiary(sv.cast);

    const board = $('#board');
    board.replaceChildren();
    const head = el('tr');
    for (const c of ['Player', 'Ladder boss', 'Raid kills', 'Level']) head.append(el('th', '', c));
    const thead = el('thead');
    thead.append(head);
    const tbody = el('tbody');
    for (const r of sv.board) {
        const tr = el('tr');
        tr.append(el('td', r.me ? 'me' : '', r.name), el('td', 'num', fmt(r.ladder)), el('td', 'num', fmt(r.raid_kills)), el('td', 'num', fmt(r.level)));
        tbody.append(tr);
    }
    board.append(thead, tbody);
    $('#board-card').hidden = !sv.board.length;

    const led = $('#ledger');
    led.replaceChildren();
    const l = sv.ledger;
    $('#ledger-card').hidden = !l;
    if (l) {
        led.className = 'ledger';
        for (const [key, label] of [['raid', 'Raid damage'], ['ladder', 'Your own bosses']]) {
            const all = l.sources.reduce((a, x) => a + x[key], 0);
            if (!all) continue;
            led.append(el('h3', '', label));
            for (const x of [...l.sources].sort((p, q) => q[key] - p[key])) {
                if (!x[key]) continue;
                const row = el('div', 'ledger-row');
                const bar = el('div', `lbar ${key}`);
                const fill = el('i');
                fill.style.width = `${(100 * x[key]) / all}%`;
                bar.append(fill);
                const pct = el('span', 'pct', `${Math.round((100 * x[key]) / all)}%`);
                pct.title = fmt(x[key]);
                row.append(el('span', '', x.name), bar, pct);
                led.append(row);
            }
        }
        const note = el('p', 'ledger-note');
        nums(note, `Messages counted: ${fmt(l.msgs)}. Artefacts used: ${fmt(l.artefacts)}. Slopcoin earned: ${fmt(l.coins_earned)}; spent: ${fmt(l.coins_spent)}. Melted in the pot: ${fmt(l.forge)}.`
            + (l.bought.length ? ` Most bought: ${l.bought.slice(0, 5).map((x) => `${x.name} ×${fmt(x.n)}`).join(', ')}.` : ''));
        led.append(note);
    }

    const aw = $('#awards');
    aw.replaceChildren();
    $('#awards-card').hidden = !sv.awards.length;
    for (const k of sv.awards) {
        const li = el('li');
        const what = el('span', '');
        what.append(bossName(k.boss), ' defeated');
        const list = el('div', 'awards');
        for (const a of k.awards) {
            const one = el('span', 'aw');
            one.append(award(a.award), ` ${a.name}`);
            list.append(one);
        }
        what.append(list);
        li.append(what, el('span', 'n', ago(k.at)));
        aw.append(li);
    }

    const past = $('#past');
    past.replaceChildren();
    $('#past-card').hidden = !sv.past.length;
    for (const ps of sv.past) {
        past.append(nums(el('p', 'past-season'), `Season ${ps.season} ended on ${new Date(ps.ended * 1000).toLocaleDateString('en-GB', { day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC' })}: ${fmt(ps.raids)} raid bosses killed, the biggest ${short(ps.biggest)} hit points.`));
        const wrap = el('div', 'help-table-wrap');
        const t = el('table', 'help-table');
        const hr = el('tr');
        for (const c of ['Player', 'Ladder boss', 'Level', 'Raid damage', 'Raid kills', 'Weapon']) hr.append(el('th', '', c));
        const th = el('thead');
        th.append(hr);
        const tb = el('tbody');
        for (const r of ps.rows) {
            const tr = el('tr');
            tr.append(el('td', '', r.name), el('td', 'num', fmt(r.boss)), el('td', 'num', fmt(r.level)), el('td', 'num', short(r.dealt)), el('td', 'num', fmt(r.raid_kills)), el('td', '', r.weapon));
            tb.append(tr);
        }
        t.append(th, tb);
        wrap.append(t);
        past.append(wrap);
    }
    markScrolling();
}

/** drawCastStrip lines up this season's bosses for How to play: the ones met lit, the rest silhouettes. */
function drawCastStrip() {
    const ul = $('#cast-strip');
    const key = cast.map((c) => `${c.id}${c.met ? 1 : 0}`).join();
    if (ul.dataset.key === key) return;
    ul.dataset.key = key;
    ul.replaceChildren();
    for (const c of cast) {
        const li = el('li', c.met ? '' : 'unmet');
        if (c.colour) li.style.setProperty('--sig', c.colour);
        if (c.sprite) {
            const img = el('img');
            img.src = c.sprite;
            img.alt = c.met ? c.name : 'A boss nobody has met yet';
            li.append(img);
        }
        if (c.met) tip(li, `${c.title ? `${c.title}: ` : ''}${c.name}`);
        ul.append(li);
    }
}

/** bossName is a boss's name in her colour (from the cast), for Recent and the Season tab. */
function bossName(name) {
    const c = castOf(name);
    const e = el('span', 'bname', name);
    if (c?.colour) e.style.setProperty('--sig', c.colour);
    return e;
}

/** drawBestiary fills the Bosses card: one card a boss, unmet ones as silhouettes. */
function drawBestiary(list) {
    const ul = $('#best');
    ul.replaceChildren();
    const met = list.filter((c) => c.met).length;
    nums($('#bestiary-tag'), `${met} of ${list.length} met`);
    for (const c of list) {
        const li = el('li');
        const b = el('button', `bc${c.met ? '' : ' unmet'}`);
        b.type = 'button';
        if (c.colour) b.style.setProperty('--sig', c.colour);
        if (c.sprite) {
            const img = el('img');
            img.src = c.sprite;
            img.alt = '';
            b.append(img);
        }
        if (c.met) {
            b.append(el('div', 'e', c.title || ''), el('div', 'n', c.name));
            const k = el('div', 'k');
            nums(k, [c.kills ? `Killed ${fmt(c.kills)}×` : state?.me ? 'Not killed yet' : '', ...(c.seen || []).filter(Boolean).map((v) => `${v[0].toUpperCase()}${v.slice(1)} seen`)].filter(Boolean).join(' · '));
            b.append(k);
            b.setAttribute('aria-label', `${c.title ? `${c.title}, ` : ''}${c.name}`);
        } else {
            b.append(el('div', 'e', '???'), el('div', 'n', 'Not met yet'));
            if (c.next) b.append(nums(el('div', 'k'), `Boss ${fmt(c.next)} on your ladder`));
            b.setAttribute('aria-label', 'A boss not met yet');
        }
        b.addEventListener('click', () => bossDialog(c));
        li.append(b);
        ul.append(li);
    }
}

/** frame is a boss portrait in her frame, as on the boss cards. */
function frame(src, variant, rank, sig) {
    const f = el('div', `sprite${variant ? ` v-${variant}` : ''}`);
    if (sig) f.style.setProperty('--sig', sig);
    if (rank) f.dataset.rank = rank;
    if (src) f.innerHTML = `<img class="boss-art" src="${src}" alt="" width="128" height="128">`;
    if (variant === 'mega') f.insertAdjacentHTML('beforeend', CROWN);
    return f;
}

/** bossDialog shows a met boss's lore and the variants seen; an unmet one says where she is. */
function bossDialog(c) {
    const d = $('#boss-dialog');
    d.replaceChildren();
    d.style.setProperty('--sig', c.colour || 'var(--accent)');
    const top = el('div', 'bd-top');
    const pic = frame(c.sprite, '', '', c.colour);
    if (!c.met) pic.querySelector('img')?.style.setProperty('filter', 'brightness(0)');
    const text = el('div', '');
    text.append(el('div', 'np-title', c.met ? c.title || '' : '???'), el('div', 'boss-name', c.met ? c.name : 'Not met yet'));
    if (c.met && c.blurb) text.append(el('div', 'blurb', c.blurb));
    if (c.met) text.append(nums(el('div', 'blurb'), c.kills ? `You've killed her ${fmt(c.kills)}×.` : state?.me ? "You haven't killed her yet." : ''));
    top.append(pic, text);
    d.append(top);
    if (c.met) {
        if (c.history) d.append(el('p', 'lore', c.history));
        const seen = (c.seen || []).filter(Boolean);
        if (seen.length) {
            d.append(el('h3', '', 'Variants seen'));
            const row = el('div', 'vrow');
            for (const v of seen) {
                const art = c.art?.[v];
                const f = frame(art || c.sprite, v, v, c.colour);
                if (art) f.classList.add('own-art');
                row.append(f);
            }
            d.append(row);
        }
    } else {
        d.append(el('p', 'lore', c.next ? `You'll meet her at boss ${fmt(c.next)} on your ladder.` : 'Nobody has met her yet.'));
    }
    const close = el('button', 'quiet', 'Close');
    close.addEventListener('click', () => d.close());
    d.append(close);
    d.showModal();
}

/**
 * fitLogo sizes the title art from the picture itself: pixel art shown at a
 * whole multiple (2x for art up to 300 px wide, like the 264 x 127 Season
 * Three title), so a new title of another shape needs no change to the page.
 * CSS still shrinks it to fit a narrow window.
 */
function fitLogo() {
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
fitLogo();

window.addEventListener('hashchange', showTab);
showTab();
loadCast();

// Battery: while the tab is hidden nothing is fetched or redrawn (a chat
// message anywhere in the server would otherwise refetch the whole state);
// coming back fetches once. Looping decorations pause when idle (html.still).
let stale = false;
function live() { return document.visibilityState === 'visible'; }
poll();
setInterval(() => { if (live()) poll(); }, POLL_MS);
document.addEventListener('visibilitychange', () => {
    if (live() && stale) {
        stale = false;
        refresh();
    }
    settle();
});
if ('EventSource' in window) {
    new EventSource('/api/events').onmessage = () => {
        if (live()) refresh();
        else stale = true;
    };
}

/** Five minutes with the window unfocused (or the tab hidden) stills the
    loops, but only on battery: a plugged-in machine (or a desktop, which
    reports itself as charging) keeps them running. Browsers without the
    Battery API (Firefox, Safari) keep the saver, as we can't tell. */
const IDLE_MS = 5 * 60 * 1000;
let idleTimer;
let onBattery = true;
navigator.getBattery?.().then(b => {
    const check = () => { onBattery = !b.charging; settle(); };
    b.addEventListener('chargingchange', check);
    check();
}).catch(() => {});
function settle() {
    clearTimeout(idleTimer);
    const away = onBattery && !(live() && document.hasFocus());
    if (!away) document.documentElement.classList.remove('still');
    else idleTimer = setTimeout(() => document.documentElement.classList.add('still'), IDLE_MS);
}
for (const e of ['pointerdown', 'keydown', 'focus', 'blur']) {
    window.addEventListener(e, settle, { passive: true });
}
settle();
