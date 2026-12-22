/** Your gear: the worn weapon and pet, and the bag with its tabs and folds. */
import { $, confirmTwice, el, fmt, nums, syncLoops } from './util.js';
import { knownItems, state } from './state.js';
import { act } from './api.js';
import { toast } from './fx.js';
import { closePin, pinCard, pinned, tip, tipCard } from './tips.js';
import { heatGun, wearGun } from './gunart.js';
import { KIND_ORDER, bigStats, icon, dryStreaks, heatOf, itemCard, named } from './items.js';
import { drawPet } from './you.js';
import { markTabs } from './page.js';

/** The worn weapon's all-in figure, for the ▲/▼ chips on other weapons. */
export let wornAllIn = 0;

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
    const pot = tip(el('button', 'forge', 'Pot'), 'Put every weapon with no power-ups slotted up to the rarity picked into the weapon pot, identified or not.');
    pot.addEventListener('click', () => {
        const r = Number(pick.value);
        const n = bare.filter((i) => i.pot && i.rarity <= r).length;
        if (!n) return toast(`No weapons for the pot up to ${SELL_UPTO[r]}.`, true);
        confirmTwice(pot, `Pot ${n}?`, () => act('/api/pot/weapons', { id: 0, up_to: r }, pot));
    });
    box.append(sell, pot, pick);
    return box;
}

/** miniItem is a folded bag group's line for an item: its full card on
 * hover, pinned open (with Use and Sell) on a click. */
function miniItem(it, count, card = () => itemCard(it, { count })) {
    const li = tipCard(el('li', 'fold-item'), card);
    li.setAttribute('role', 'button');
    li.setAttribute('aria-expanded', 'false');
    li.addEventListener('click', () => (pinned?.li === li ? closePin() : pinCard(li, card)));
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

/** Whether the worn weapon's card is the compact one, kept between visits. */
const COMPACT_KEY = 'slop:gear-compact';
let compact = localStorage.getItem(COMPACT_KEY) === '1';
$('#gear-size').addEventListener('click', () => {
    compact = !compact;
    localStorage.setItem(COMPACT_KEY, compact ? '1' : '0');
    if (state?.me) drawGear(state.me);
    syncLoops();
});

/** What the worn weapon's card and the bag last showed. */
let wornShown = '', bagShown = '';

/**
 * drawGear draws the worn weapon and the bag, each only when its own items
 * changed. Your messages move only the Vorpal counts, which are written in
 * place, so a message never redraws the cards (and restarts what's moving on
 * them, or closes one you have open).
 */
export function drawGear(me) {
    const weapon = me.items.find((i) => i.equipped && i.kind === 'weapon');
    wornAllIn = weapon?.all_in || 0;
    const worn = JSON.stringify({ ...weapon, vorpal_dry: null, mega_dry: null, had: !!weapon, compact });
    heatGun(weapon?.id, heatOf(weapon));
    if (worn !== wornShown) {
        wornShown = worn;
        drawWorn(weapon);
    } else if (weapon) {
        const fresh = dryStreaks(weapon);
        $('#slots').querySelectorAll('.vorpal-dry').forEach((d, i) => fresh[i] && d.replaceWith(fresh[i]));
    }
    drawPet(me);
    const bag = JSON.stringify([wornAllIn, { ...weapon, vorpal_dry: null, mega_dry: null }, me.items.filter((i) => i !== weapon)]);
    if (bag === bagShown) return;
    bagShown = bag;
    closePin(); // its item may have changed or gone
    drawBag(me);
}

/**
 * compactCard is the worn weapon in one short row: its picture, name and
 * damage. Everything else is on its hover card, or behind Expand.
 */
function compactCard(weapon) {
    const card = el('div', `item r${weapon.rarity} worn slim${weapon.cursed ? ' cursed' : ''}`);
    const name = el('div', 'slim-name');
    name.append(el('div', 'item-name', weapon.name), nums(el('div', 'source'), `${weapon.rarity_name} · Tier ${fmt(weapon.tier)}`));
    card.append(...[icon(weapon), name, weapon.dpc ? bigStats(weapon, true) : null].filter(Boolean));
    card.tabIndex = 0;
    // Looked up when it shows, for the Vorpal count of the moment.
    return tipCard(card, () => {
        const full = itemCard(state.me.items.find((i) => i.id === weapon.id) || weapon, { column: true });
        $('.item-actions', full)?.remove(); // a hover card can't be clicked
        return full;
    });
}

function drawWorn(weapon) {
    const slots = $('#slots');
    slots.replaceChildren();
    const size = $('#gear-size');
    size.hidden = !weapon;
    size.textContent = compact ? 'Expand' : 'Compact';
    size.setAttribute('aria-expanded', !compact);
    if (weapon && compact) {
        slots.append(compactCard(weapon));
        wearGun($('.icon.gun', slots));
        return;
    }
    // The worn weapon, the whole width: its picture on the left, its
    // damage and effects beside it, the slots on the right.
    if (!weapon) {
        const empty = el('div', 'item empty-slot');
        empty.append(el('div', 'slot-name', 'Weapon'), el('div', '', 'Empty: your messages hit at +0. Wear a weapon from your bag.'));
        slots.append(empty);
    } else {
        const card = itemCard(weapon, { column: true });
        const main = $('.vmain', card);
        const art = $('.item-head .icon', card);
        if (art) {
            const side = el('div', 'vart');
            side.append(art);
            card.prepend(side);
        }
        if (weapon.dpc) {
            $('.dpc-sub', main)?.remove();
            $('.dpc-line', main).replaceWith(bigStats(weapon));
        }
        // The button and the Vorpal count go under the slots, where there's room.
        const foot = el('div', 'vfoot');
        foot.append(...[$('.item-actions', main), ...main.querySelectorAll('.vorpal-dry')].filter(Boolean));
        ($('.slot-list', card) || main).append(foot);
        card.classList.add('worn', 'wide');
        slots.append(card);
    }
    wearGun($('.icon.gun', slots));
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
 * tabs start every kind folded but weapons. Folded is short lines only (weapons
 * kept a row of cards, so with a few the button did nothing; 22 Dec 2026).
 */
const FOLD_KEY = { all: 'slop:bag-folded-all', tab: 'slop:bag-open-tab' };
function foldSet(mode) {
    try { return new Set(JSON.parse(localStorage.getItem(FOLD_KEY[mode]) || '[]')); } catch { return new Set(); }
}
/** foldKey is what a section's fold is kept as: in tabs, weapons start open and so note being shut. */
const foldKey = (mode, kind) => (mode === 'tab' && kind === 'weapon' ? 'weapon-shut' : kind);
function isOpen(mode, kind) {
    const has = foldSet(mode).has(foldKey(mode, kind));
    return mode === 'all' || kind === 'weapon' ? !has : has;
}
function flipOpen(mode, kind) {
    const set = foldSet(mode), key = foldKey(mode, kind);
    if (set.has(key)) set.delete(key); else set.add(key);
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
export const unseen = new Set();

/**
 * drawBag fills the bag as tabs (U12): Weapons, Power-ups, Kits, Chests,
 * Keys, Artefacts (and Pets), each with its count and a dot for new loot.
 * One shows at a time. Weapons are cards along the top row and short lines
 * under them; every other tab is short lines, the card on hover or pinned
 * open on a click.
 */
export function drawBag(me) {
    queueMicrotask(syncLoops); // once it's built: the cards' glows carry on
    const bag = $('#bag');
    bag.replaceChildren();
    // Only kinds the bag draws: anything else would be counted but invisible.
    const loose = me.items.filter((i) => !i.equipped && KIND_ORDER.some(([k]) => k === i.kind));
    nums($('#bag-count'), loose.length ? `${fmt(loose.length)} item${loose.length === 1 ? '' : 's'}` : '');
    if (knownItems) for (const i of loose) if (!knownItems.has(i.id)) unseen.add(i.id);
    for (const id of unseen) if (!loose.some((i) => i.id === id)) unseen.delete(id);
    const worn = me.items.find((i) => i.equipped && i.kind === 'weapon');
    if (!loose.length && !worn) {
        bag.append(el('p', 'empty', 'Kill bosses for loot.'));
        markTabs();
        return;
    }
    const kinds = KIND_ORDER.filter(([k]) => loose.some((i) => i.kind === k) || (k === 'weapon' && worn));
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
            bagGroup(bag, kind, these, isOpen('all', kind), worn);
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
    const group = bagGroup(bag, bagTab, loose.filter((i) => i.kind === bagTab).sort(bagOrder), isOpen('tab', bagTab), worn);
    group.setAttribute('role', 'tabpanel');
    markTabs();
}

/**
 * bagGroup draws one kind of thing: folded, a short line each (hover for the
 * card, click to wear or sell); with full, every one a whole card with its
 * buttons, as in Season 2 (20 Dec 2026, players: "three clicks to equip
 * something"). The weapon you have on leads the weapons, marked Equipped
 * (22 Dec 2026, the user), but isn't counted or sold with them.
 */
function bagGroup(bag, kind, these, full = false, worn = null) {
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
        if (kind === 'weapon' && worn) ul.append(wornInBag(worn, true));
        for (const same of groups.values()) {
            const li = el('li');
            li.append(itemCard(same[0], { count: same.length, fresh: fresh(same), fold: true }));
            ul.append(li);
        }
        group.append(ul);
        bag.append(group);
    } else {
        const mini = el('ul', 'bag-mini');
        if (kind === 'weapon' && worn) mini.append(wornInBag(worn, false));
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

/** wornInBag is the equipped weapon at the head of the bag's weapons, as a card or a short line. */
function wornInBag(worn, full) {
    // Its Vorpal counts move with every message: they stay on the main card.
    const card = () => {
        const c = itemCard(worn, { fold: true });
        c.querySelectorAll('.vorpal-dry').forEach((d) => d.remove());
        return c;
    };
    const li = full ? el('li') : miniItem(worn, 1, card);
    if (full) li.append(card());
    li.classList.add('in-hand');
    ($('.item-name', li) || li).append(el('span', 'on-tag', 'Equipped'));
    return li;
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

/** extractDialog asks which power-up an Extractor takes out of the worn weapon. */
export function extractDialog(it) {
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
