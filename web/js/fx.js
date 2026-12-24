/**
 * Effects (pixelfx): what plays when something happens (hits, poison, kills,
 * arrivals, new loot, chests, artefacts), and the toasts that say so.
 */
import { act } from './bossanim.js';
import { pin, play, preload, reduced, sprite } from './pfx.js';
import { $, el, fmt, inView, short } from './util.js';
import { knownItems, lastEvent, lastHit, quietLoot } from './state.js';
import { icon, named, spriteOf } from './items.js';
import { fireGun, VORPAL_BLAST } from './gunart.js';
import { vorpalMoment } from './vorpalcut.js';
import { TAUNT } from './feed.js';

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

/**
 * ramp is an 8-colour palette for an effect from one colour: dark shades of
 * it, the colour, then towards white.
 */
export function ramp(c) {
    const rgb = (c.trim().match(/^#?([\da-f]{6})$/i) ? c.trim().replace('#', '') : 'ffe066').match(/../g).map((h) => parseInt(h, 16));
    const mix = (to, p) => `#${rgb.map((v) => Math.round(v + (to - v) * p).toString(16).padStart(2, '0')).join('')}`;
    return [mix(0, 0.88), mix(0, 0.72), mix(0, 0.5), mix(0, 0.25), mix(0, 0), mix(255, 0.35), mix(255, 0.7), '#ffffff'];
}

/**
 * standIn is an invisible body w x h effect pixels with its feet on the
 * origin, for effects that act on a character (stars round the head, a
 * rage, wings unfolding): sized to the bar or sprite they play on.
 */
export function standIn(w, h) {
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
export function youEffects(prev, me, st) {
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
export function openChest(chest, got, at, was) {
    if (!at) {
        const tile = [...document.querySelectorAll('#bag .bag-row')].find((t) => t.dataset.thing === chest.thing && t.offsetParent);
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

/** toast says what just happened: in the You panel's heading when you're
 * logged in (like new loot), otherwise along the bottom of the page. */
let toastTimer = 0;
export function toast(text, bad = false) {
    if ($('#you').offsetParent) { // on show: not logged out, nor on another of a phone's tabs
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

/** SPECIAL names the unique effects in the feed. */
export const SPECIAL = { double: 'double tap', thunder: 'thunderclap', execute: 'execute', echo: 'echo', chain: 'chain crit', megavorpal: 'MEGA VORPAL', evorpal: 'Vorpal from an echo', opener: 'opener', aftershock: 'aftershock', overheat: 'overheated', firststrike: 'first strike' };

/** bark shows a boss's line in a speech bubble beside her portrait for 4 seconds (U6). */
function bark(card, line) {
    const boss = $('.boss', card);
    $('.bark', boss)?.remove();
    const b = el('div', 'bark', line);
    b.setAttribute('role', 'status');
    boss.append(b);
    setTimeout(() => b.remove(), 4000);
}

/**
 * A damage number that doesn't float away (Ed Mode, reduced motion) gets a line
 * of its own: the first free one, or the oldest number's once the picture's full.
 */
const LANE = 26;
function ownLine(sprite, d) {
    const up = [...sprite.querySelectorAll('.dmg')], used = new Set(up.map((x) => x.dataset.lane));
    const lanes = Math.max(1, Math.floor((sprite.clientHeight - 20) / LANE));
    let lane = 0;
    while (lane < lanes && used.has(String(lane))) lane++;
    if (lane === lanes) {
        lane = Number(up[0].dataset.lane);
        up[0].remove();
    }
    d.dataset.lane = lane;
    d.style.top = `${18 + lane * LANE}px`;
    d.style.lineHeight = `${LANE}px`;
}

/** floatDamage puts a damage number over a sprite. */
function floatDamage(sprite, n, kind) {
    const label = { crit: `Crit ${short(n)}`, chain: `Chain crit ${fmt(n)}`, vorpal: 'Vorpal!', megavorpal: 'MEGA VORPAL!', double: `Double ${fmt(n)}`, thunder: `Thunder ${fmt(n)}`, echo: 'Echo' }[kind] || fmt(n);
    const d = el('div', `dmg ${kind}`.trim(), label);
    if (reduced()) ownLine(sprite, d);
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
        act(sprite, 'hurt');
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
export function effects(prev, st) {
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
        // Your gun fires with your message (a voice or poison tick isn't one).
        if (st.me && h.user === st.me.id && h.kind === 'hit') fireGun(h.vorpal ? 'vorpal' : h.crit ? 'crit' : 'fire', delay);
        // Your own Vorpal: a glint on your gun, if it's in view.
        const gun = $('#slots .icon.gun');
        if (st.me && h.user === st.me.id && h.vorpal && inView(gun)) {
            play('pickups/collect-burst', gun, { delay: delay + VORPAL_BLAST, px: 1, palette: ramp('#ff9a3c'), must: true });
        }
    });
    // Your own Vorpal takes over the whole window for a moment.
    const mine = st.me && shown.find((h) => h.user === st.me.id && h.kind === 'hit' && h.vorpal);
    if (mine) vorpalMoment(prev, st, mine);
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
    if (prev?.threat.arrives && !st.threat.arrives) {
        arrival(raidSprite, st.raid);
        act(raidSprite, 'arrive');
    }
    // Your boss falls before the next one drops in (if both have moving pictures).
    if (mineDied) {
        const falls = !reduced() && prev.me.boss.anim && st.me.boss.anim;
        arrival(mineSprite, st.me.boss, falls ? 2800 : 0);
        if (falls) act(mineSprite, 'defeat', { anim: prev.me.boss.anim, then: 'arrive' });
        else act(mineSprite, 'arrive');
    }
    // She hits back, or flies into a rage first.
    const back = !st.threat.arrives && st.events.find((e) => e.id > lastEvent && now - e.at < FRESH_S && (e.kind === 'attack' || e.kind === 'rage'));
    if (back) act(raidSprite, back.kind, back.kind === 'rage' ? { loops: 2, then: 'attack' } : {});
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

/** What each artefact plays when it's used, and on what. */
const ARTEFACT_FX = {
    dd: { text: '2X DAMAGE!' }, td: { text: '3X DAMAGE!' }, qd: { text: 'QUAD DAMAGE!' },
    shield: { colour: '#5fb4ff' }, booster: { colour: '#5fe0d0' }, charm: { colour: '#7cff8a' },
    venom: { colour: '#b07cff' }, vedge: { colour: '#ff7a6a' }, midas: { colour: '#ffd166' }, echo: { colour: '#5fd3ff' },
    focus: { colour: '#ff5a3c' }, deadeye: { text: 'DEADEYE!' },
};
const PURPLE = ['#1a0826', '#3a0f55', '#5e1a8a', '#8a2fc2', '#b85cf0', '#d99cff', '#f2dcff', '#ffffff'];

/** artefactEffect plays an artefact being used. */
export function artefactEffect(thing, where, spot) {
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
