/** Your gear: the worn weapon and pet, and the bag. */
import { $, confirmTwice, dpcText, el, fmt, nums, syncLoops } from './util.js';
import { knownItems, state } from './state.js';
import { act } from './api.js';
import { toast } from './fx.js';
import { closePin, hideTip, pinCard, pinned, tip, tipCard } from './tips.js';
import { heatGun, wearGun } from './gunart.js';
import { KIND_ORDER, bigStats, dryStreaks, heatOf, icon, itemActions, itemCard, named, versus } from './items.js';
import { drawPet } from './you.js';
import { markTabs, phone } from './page.js';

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
        const all = tip(el('button', 'sell', `Sell all · ${bare.length}`), 'Sell every weapon in your bag, except ones with power-ups in.');
        all.addEventListener('click', () => confirmTwice(all, `Sell ${bare.length}?`, () => act('/api/sellbare', {}, all)));
        box.append(all);
    }
    if (unknown.length) {
        const tryAll = tip(el('button', '', `Try on all · ${unknown.length}`), 'Try each unidentified weapon and keep the best one on. Stops if one is cursed.');
        tryAll.addEventListener('click', () => act('/api/tryon', { id: 0 }, tryAll));
        box.append(tryAll);
    }
    if (!bare.length) return box;
    const pick = el('select');
    pick.setAttribute('aria-label', 'Sell or pot weapons up to this rarity');
    const upto = Number(localStorage.getItem(UPTO_KEY) ?? 1);
    SELL_UPTO.forEach((n, r) => {
        const o = el('option', '', `up to ${n}`);
        o.value = r;
        o.selected = r === upto;
        pick.append(o);
    });
    pick.addEventListener('change', () => localStorage.setItem(UPTO_KEY, pick.value));
    const sell = tip(el('button', 'sell', 'Sell'), 'Sell every weapon in your bag up to the rarity you pick, even unidentified ones. Ones with power-ups in stay.');
    sell.addEventListener('click', () => {
        const r = Number(pick.value);
        const n = bare.filter((i) => i.rarity <= r).length;
        if (!n) return toast(`You have no weapons up to ${SELL_UPTO[r]} without power-ups in.`, true);
        confirmTwice(sell, `Sell ${n}?`, () => act('/api/sellunknown', { up_to: r }, sell));
    });
    const pot = tip(el('button', 'forge', 'Pot'), 'Put every weapon in your bag up to the rarity you pick into the weapon pot, even unidentified ones. Ones with power-ups in stay.');
    pot.addEventListener('click', () => {
        const r = Number(pick.value);
        const n = bare.filter((i) => i.pot && i.rarity <= r).length;
        if (!n) return toast(`You have no weapons up to ${SELL_UPTO[r]} for the pot.`, true);
        confirmTwice(pot, `Pot ${n}?`, () => act('/api/pot/weapons', { id: 0, up_to: r }, pot));
    });
    box.append(sell, pot, pick);
    return box;
}

/** Whether the worn weapon's card is the compact one, kept between visits. */
const COMPACT_KEY = 'slop:gear-compact';
// Compact on a phone unless you've picked.
let compact = (localStorage.getItem(COMPACT_KEY) ?? (matchMedia('(max-width: 699px)').matches ? '1' : '0')) === '1';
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
    if (pinned && $('#gear').contains(pinned.li)) closePin(); // its item may have changed or gone; a shop card stays
    drawBag(me);
}

/** How many tiers behind the worn gun is before a Gold Kit is suggested. */
const BEHIND = 10;

/**
 * drawRetune says, over a worn gun well behind the ladder, that a Gold
 * Upgrade Kit raises its tier, with a button to use one (or buy one).
 */
export function drawRetune(st) {
    const p = $('#retune'), me = st.me;
    const gun = me.items.find((i) => i.equipped && i.kind === 'weapon');
    const kits = me.items.filter((i) => i.thing === 'gold' && !i.why);
    const t = gun?.retune;
    const sold = st.shop.find((s) => s.thing === 'gold' && !s.deal);
    const show = !!t && t.boss - gun.tier >= BEHIND && !!(kits.length || sold);
    p.hidden = !show;
    if (!show) return;
    const poor = !kits.length && me.slopcoin < sold.price;
    const key = JSON.stringify([gun.id, gun.tier, t, kits[0]?.id, kits.length, poor]);
    if (p.dataset.key === key) return;
    p.dataset.key = key;
    const text = nums(el('span', 'ns-text'), `Your gun is tier ${fmt(gun.tier)} and you're on boss ${fmt(t.boss)}. A Gold Upgrade Kit takes it to tier ${fmt(t.to)}: ${fmt(t.gain)}% more damage.`);
    const b = nums(el('button'), kits.length ? `Use one (${fmt(kits.length)})` : `Buy one: ${fmt(sold.price)}`);
    b.disabled = poor;
    if (poor) b.title = `Costs ${fmt(sold.price)} slopcoin`;
    b.addEventListener('click', () => (kits.length ? act('/api/use', { id: kits[0].id }, b) : act('/api/buy', { thing: 'gold' }, b)));
    p.replaceChildren(el('span', 'ns-label', 'Gun falling behind'), text, b);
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
        empty.append(el('div', 'slot-name', 'Weapon'), el('div', '', 'Nothing here, so you\'re punching. Wear a weapon from your bag.'));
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

/** The bag sections folded away, kept between visits. */
const SHUT_KEY = 'slop:bag-shut';
let shut;
try { shut = new Set(JSON.parse(localStorage.getItem(SHUT_KEY) || '[]')); } catch { shut = new Set(); }

/** New loot not yet looked at, by item id: a count on the phone's Bag tab. */
export const unseen = new Set();

/**
 * drawBag fills the bag (22 Dec 2026, the user's pick of four, "Gun rack"):
 * the weapons as a table to compare them in, the one you have on first, then
 * everything else as short lists. Every row has all its buttons, so nothing
 * takes more than a click. A weapon opens out for its details, anything else's
 * name opens its card. Each section folds.
 */
export function drawBag(me) {
    queueMicrotask(syncLoops); // once it's built: the cards' glows carry on
    const bag = $('#bag');
    // Only kinds the bag draws: anything else would be counted but invisible.
    const loose = me.items.filter((i) => !i.equipped && KIND_ORDER.some(([k]) => k === i.kind));
    const worn = me.items.find((i) => i.equipped && i.kind === 'weapon');
    nums($('#bag-count'), loose.length ? `${fmt(loose.length)} item${loose.length === 1 ? '' : 's'}` : '');
    if (knownItems) for (const i of loose) if (!knownItems.has(i.id)) unseen.add(i.id);
    for (const id of unseen) if (!loose.some((i) => i.id === id)) unseen.delete(id);
    if (!phone() || document.body.dataset.tab === 'bag') unseen.clear(); // it's all on show
    bag.replaceChildren();
    if (!loose.length) bag.append(el('p', 'empty', 'Nothing yet. Kill bosses for loot.'));
    const guns = loose.filter((i) => i.kind === 'weapon').sort(bagOrder);
    if (guns.length || worn) {
        const sec = section('weapon', 'Weapons', guns.length);
        if (!shut.has('weapon')) {
            sec.append(weaponTools(guns));
            const ul = el('ul', 'rack');
            if (guns.length) {
                const head = el('li', 'rack-head');
                head.setAttribute('aria-hidden', 'true');
                head.append(...['Weapon', 'DPC', 'Average', 'Against yours', ''].map((t) => el('span', '', t)));
                ul.append(head);
            }
            if (worn) ul.append(gunRow(worn));
            ul.append(...guns.map(gunRow));
            sec.append(ul);
        }
        bag.append(sec);
    }
    const lists = el('div', 'bag-lists');
    for (const [kind, label] of KIND_ORDER) {
        const these = loose.filter((i) => i.kind === kind).sort(bagOrder);
        if (kind === 'weapon' || !these.length) continue;
        const sec = section(kind, label, these.length);
        if (!shut.has(kind)) {
            const stacks = stack(these);
            // One reason for the lot (a gun with full slots) is said once.
            const why = stacks[0][0].why;
            if (why && kind === 'powerup' && stacks.every(([i]) => i.why === why)) sec.append(el('p', 'bag-why', why));
            const ul = el('ul', 'bag-rows');
            ul.append(...stacks.map(stackRow));
            sec.append(ul);
        }
        lists.append(sec);
    }
    if (lists.children.length) bag.append(lists);
    markTabs();
}

/** section is one kind's part of the bag: a heading that folds it, with how many there are. */
function section(kind, label, n) {
    const sec = el('section', 'bag-sec');
    const h = el('h3', 'bag-kind');
    const b = el('button', 'bag-fold');
    b.type = 'button';
    b.append(label, ' ', nums(el('span', 'num'), fmt(n)));
    b.setAttribute('aria-expanded', String(!shut.has(kind)));
    b.addEventListener('click', () => {
        if (!shut.delete(kind)) shut.add(kind);
        localStorage.setItem(SHUT_KEY, JSON.stringify([...shut]));
        closePin();
        drawBag(state.me);
        $(`#bag .bag-fold[data-kind="${kind}"]`)?.focus({ preventScroll: true });
    });
    b.dataset.kind = kind;
    h.append(b);
    sec.append(h);
    return sec;
}

/** stack groups things that are the same (pets are each their own). */
function stack(these) {
    const groups = new Map();
    for (const it of these) {
        const key = it.kind === 'pet' ? `#${it.id}` : it.thing;
        if (!groups.has(key)) groups.set(key, []);
        groups.get(key).push(it);
    }
    return [...groups.values()];
}

/** isNew says whether any of these arrived since the last look. */
const isNew = (these) => knownItems && these.some((i) => !knownItems.has(i.id));

/** opensCard makes a row's name show its whole card: on hover, or pinned open by a click. */
function opensCard(who, card) {
    tipCard(who, card);
    who.setAttribute('role', 'button');
    who.setAttribute('aria-expanded', 'false');
    who.addEventListener('click', () => (pinned?.li === who ? closePin() : pinCard(who, card)));
    who.addEventListener('keydown', (ev) => {
        if (ev.key === 'Enter' || ev.key === ' ') { ev.preventDefault(); who.click(); }
    });
    return who;
}

/** rowButtons is an item's buttons for its row; a reason it can't be used stays on the button and the card. */
function rowButtons(it, count) {
    const row = itemActions(it, count) || el('div', 'item-actions');
    $('.why', row)?.remove();
    const b = $('button', row), brief = { 'Slot in': 'Slot', Activate: 'Use' }[b?.textContent];
    if (brief) b.textContent = brief; // so names fit beside three buttons
    return row;
}

/** The weapons opened out in the rack, by item id: they stay open over redraws. */
const opened = new Set();

/**
 * opensOut makes a click on a weapon's row (not its buttons) open its details
 * under it, for as many weapons as you like. Closed, hovering its name shows
 * the card; a touch screen has no hover, so there it only opens out.
 */
function opensOut(li, who, it, card) {
    const more = el('div', 'row-more');
    const show = () => {
        const open = opened.has(it.id);
        who.setAttribute('aria-expanded', String(open));
        li.classList.toggle('open', open);
        if (open) {
            const c = card();
            // The worn one's Vorpal counts are on its own card, kept up to date there.
            c.querySelectorAll('.vorpal-dry').forEach((d) => d.remove());
const does = el('div', 'row-does');
            does.append(...[...c.children].filter((n) => n.matches('.lines, .lines ~ .source')));
            more.replaceChildren(does, ...c.querySelectorAll('.slot-list'));
            li.append(more);
        } else more.remove();
        if (open || !matchMedia('(hover: hover)').matches) delete who.dataset.tip;
        else tipCard(who, card);
    };
    who.tabIndex = 0;
    who.setAttribute('role', 'button');
    const flip = () => {
        if (!opened.delete(it.id)) opened.add(it.id);
        hideTip();
        show();
        queueMicrotask(syncLoops);
    };
    li.addEventListener('click', (ev) => {
        if (!ev.target.closest('button, .row-more') && !getSelection().toString()) flip();
    });
    who.addEventListener('keydown', (ev) => {
        if (ev.key === 'Enter' || ev.key === ' ') { ev.preventDefault(); flip(); }
    });
    show();
}

/** gunRow is a weapon's line in the rack. */
function gunRow(it) {
    const li = el('li', `rack-row r${it.rarity}${it.equipped ? ' in-hand' : ''}${it.cursed ? ' cursed' : ''}`);
    if (!it.equipped && isNew([it])) li.classList.add('new');
    const who = el('div', 'row-who');
    const text = el('div', 'row-text');
    const name = named(it);
    name.classList.add('row-name');
    text.append(name);
    const sub = nums(el('div', 'row-sub'), [it.name.startsWith(it.rarity_name) ? '' : it.rarity_name, it.tier ? `Tier ${fmt(it.tier)}` : ''].filter(Boolean).join(' · '));
    if (it.cursed) sub.append(el('span', 'cursed-tag', ' · Cursed'));
    if (it.equipped) sub.append(el('span', 'on-tag', 'Equipped'));
    text.append(sub);
    who.append(...[icon(it), text].filter(Boolean));
    li.append(who);
    if (it.dpc) {
        const figure = (n, label) => {
            const d = el('div', 'row-fig', dpcText(n));
            d.dataset.label = label;
            return d;
        };
        const vs = el('div', 'row-vs');
        vs.append(it.equipped ? el('span', 'muted', 'Yours') : versus(it) || '');
        li.append(figure(it.dpc, 'DPC'), figure(it.all_in || it.dpc, 'avg'), vs);
    } else {
        li.append(tip(el('div', 'row-unknown', 'Not tried yet'), 'Wear it to find out what it is. It might be cursed.'));
    }
    li.append(rowButtons(it, 1));
    opensOut(li, who, it, () => {
        // As it is now: the worn one's Vorpal counts move with every message.
        const now = state.me.items.find((i) => i.id === it.id) || it;
        return itemCard(now);
    });
    return li;
}

/** stackRow is a line for one kind of thing: its picture, name, how many, and its buttons. */
function stackRow(same) {
    const [it] = same;
    const li = el('li', 'bag-row');
    li.dataset.thing = it.thing || '';
    if (isNew(same)) li.classList.add('new');
    const who = opensCard(el('div', 'row-who'), () => itemCard(it, { count: same.length }));
    const name = it.kind === 'pet' ? named(it) : el('span', '', it.name);
    name.classList.add('row-name');
    if (it.kind === 'powerup') name.style.color = `color-mix(in srgb, ${it.color}, var(--ink) var(--pc-ink))`;
    who.append(...[icon(it, 1), name].filter(Boolean));
    if (same.length > 1) who.append(el('span', 'count', `×${fmt(same.length)}`));
    li.append(who, rowButtons(it, same.length));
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
