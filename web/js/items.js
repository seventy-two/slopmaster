/** How items look: sprites, names, power-up slots, DPC and the item card. */
import { SELL_CONFIRM_MS, dpcText, el, fmt, nums } from './util.js';
import { state } from './state.js';
import { act } from './api.js';
import { TERMS, term, tip, tipCard } from './tips.js';
import { extractDialog, wornAllIn } from './gear.js';
import { potButtons, sellDialog } from './market.js';

/**
 * spriteOf is an item's pixel sprite (32 x 32, drawn at pixelfx's scale):
 * guns by type, everything else by what it is. Pets have none yet.
 */
export function spriteOf(it, side = false) {
    if (it.sprite) return it.sprite; // pets: served with the bosses
    // Guns are drawn three-quarter on; the side-on set fits the short rows
    // of the Players list and the Exchange (the user, 15 Dec 2026).
    if (it.kind === 'weapon' && it.gun) return `/sprites/${side ? 'guns-side' : 'guns'}/${it.gun.toLowerCase().replace(/ /g, '-')}.png`;
    if (it.thing) return `/sprites/items/${it.thing}.png`;
    return null;
}

/** icon is an item's sprite at `scale` (2 is pixelfx's), or nothing if it has none yet; side picks a gun's side-on sprite. */
export function icon(it, scale = 2, side = false) {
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
export function named(it) {
    return el('span', `r${it.rarity}`, keepLevel(it.name));
}

/** keepLevel joins a weapon's level ("+7", "-3") to the last word of its
 * name with a non-breaking space, so a wrapped name never leaves the level
 * alone on the next line. */
function keepLevel(name) {
    return name.replace(/ ([+\-−]\d+)$/, '\u00a0$1');
}

/** Power-ups in a fixed order, so slot bars line up from player to player. */
const PU_ORDER = ['Damage', 'Super Damage', 'Poison', 'Super Poison', 'Poison+', 'Poison++', 'Vampire',
    'Crit', 'Crit Damage', 'Super Crit', 'Mega Crit', 'Mega Crit Damage',
    'Vorpal', 'Mega Vorpal', 'Lucky', 'Super Lucky', 'Mega Lucky', 'Energy', 'Echo', 'Super Echo', 'Mega Echo',
    'Opener', 'Thorns', 'Second Wind', 'Padding', 'Trophy'];
const puRank = (n) => (PU_ORDER.indexOf(n) + PU_ORDER.length + 1) % (PU_ORDER.length + 1);

/** inOrder is a weapon's power-ups in that order. */
const inOrder = (pus) => [...(pus || [])].sort((a, b) => puRank(a.name) - puRank(b.name));

/** segments is one block per slot, in its power-up's colour; empty ones are dashed. */
function segments(pus, slots) {
    const seg = el('span', 'seg');
    for (const p of pus) {
        const i = el('i');
        i.style.setProperty('--pc', p.color);
        seg.append(i);
    }
    for (let i = pus.length; i < slots; i++) seg.append(el('i', 'empty'));
    return seg;
}

const widths = new Map(); // text widths, forgotten once the fonts are in
let pen = null;
document.fonts?.addEventListener('loadingdone', () => {
    widths.clear();
    pen = null;
    document.querySelectorAll('.pu-lines').forEach(fitLines);
});
/** lineWidth is how wide a power-up's line is on one row, in pixels. */
function lineWidth(name, total) {
    const key = `${name}|${total}`;
    if (widths.has(key)) return widths.get(key);
    if (!pen) {
        const css = getComputedStyle(document.body);
        pen = { ctx: document.createElement('canvas').getContext('2d'), name: `13px ${css.fontFamily}`, total: `600 14px ${css.getPropertyValue('--num-font')}` };
    }
    pen.ctx.font = pen.name;
    let w = pen.ctx.measureText(name).width;
    pen.ctx.font = pen.total;
    w += pen.ctx.measureText(total).width;
    w = Math.ceil(w) + 8 + 2 * 8 + 6; // its square, the gaps and a little over
    widths.set(key, w);
    return w;
}

/** fitLines says how wide its longest line is: two columns only where that fits in half (styles.css). */
function fitLines(ul) {
    ul.style.setProperty('--need', `${Math.max(...[...ul.children].map((li) => lineWidth(li.firstChild.textContent, li.lastChild.textContent)))}px`);
}

/**
 * slotList is a weapon's power-ups as a list (22 Dec 2026, the user's pick):
 * how full it is, a bar with a block per slot, then a line for each kind
 * with how many there are and what they add up to. With a `foldId` (an item
 * in the bag) the lines stay folded away until the heading is pressed.
 */
const slotsOpen = new Set(); // the bag items whose lines are open, kept over redraws
function slotList(powerups, slots, foldId = 0) {
    const pus = inOrder(powerups);
    const box = el('div', 'slot-list');
    const bar = el('div', 'slotbar');
    bar.append(segments(pus, slots));
    box.append(nums(el('div', 'vhead'), `Slots ${pus.length}/${slots}`), bar);
    const kinds = new Map();
    for (const p of pus) kinds.set(p.name, { p, n: (kinds.get(p.name)?.n || 0) + 1 });
    if (!kinds.size) return box;
    const ul = el('ul', 'pu-lines');
    for (const { p, n } of kinds.values()) {
        const li = tip(el('li', 'pu-line'), `${p.name}: ${p.desc}`);
        li.dataset.pu = p.name;
        li.tabIndex = 0;
        li.style.setProperty('--pc', p.color);
        const name = el('span', 'pu-name', p.name);
        if (n > 1) name.append(' ', el('span', 'count', `×${n}`));
        li.append(name, el('span', 'pu-total', p.total));
        ul.append(li);
    }
    fitLines(ul);
    box.append(ul);
    if (foldId) {
        const b = el('button', 'slot-fold');
        b.type = 'button';
        b.append(...box.querySelectorAll('.vhead, .slotbar'));
        const show = () => {
            const open = slotsOpen.has(foldId);
            ul.hidden = !open;
            b.setAttribute('aria-expanded', open);
            tip(b, open ? 'Hide the power-ups' : 'Show the power-ups');
        };
        b.addEventListener('click', () => {
            if (!slotsOpen.delete(foldId)) slotsOpen.add(foldId);
            show();
        });
        show();
        box.prepend(b);
    }
    return box;
}

/**
 * slotBar sums up a player's weapon slots in the scoreboard: the bar and the
 * count, with the full list on hover.
 */
export function slotBar(w) {
    const pus = inOrder(w.powerups);
    const slots = slotsOf(w);
    const bar = el('div', 'slotbar');
    bar.append(segments(pus, slots), el('span', 'n', `${pus.length}/${slots}`));
    return tipCard(bar, () => {
        const box = el('div', 'slot-tip');
        box.append(slotList(pus, slots));
        return box;
    });
}

/** How long a wait is average: a Vorpal or Mega Vorpal gets stronger past it. */
const DRY_FULL = { vorpal: 200, mega: 300 };

/**
 * rageOf is how far past the average wait a dry streak is: 0 there, 1 at two
 * and a half times it (500 for Vorpal). The count's rage and the gun's heat.
 */
const rageOf = (n, full) => Math.min(1, Math.max(0, ((n || 0) / full - 1) / 1.5));

/** heatOf is how hot a worn weapon runs, 0 to 1: the angrier of its two streaks. */
export const heatOf = (it) => Math.max(rageOf(it?.vorpal_dry, DRY_FULL.vorpal), rageOf(it?.mega_dry, DRY_FULL.mega));

/** dryStreaks is a worn weapon's Vorpal and Mega Vorpal counts, whichever it has. */
export function dryStreaks(it) {
    return [
        it.vorpal_dry != null && dryStreak(it.vorpal_dry, it.vorpal_chance, 'Vorpal', DRY_FULL.vorpal),
        it.mega_dry != null && dryStreak(it.mega_dry, it.mega_chance, 'Mega Vorpal', DRY_FULL.mega),
    ].filter(Boolean);
}

/** dryStreak is one count: messages since the last one, and how often a streak gets that long. */
function dryStreak(n, chance, name, full) {
    const odds = Math.pow(1 - chance, n);
    const pct = odds >= 0.1 ? Math.round(odds * 100) : odds >= 0.01 ? (odds * 100).toFixed(1) : '<1';
    const d = el('div', 'vorpal-dry');
    // It grows from the first message, and past the average wait it reddens
    // and shakes, harder and harder (22 Dec 2026, the user).
    const rage = rageOf(n, full);
    d.style.setProperty('--dry', Math.min(1, n / (full * 2.5)).toFixed(3));
    d.style.setProperty('--rage', rage.toFixed(3));
    if (rage > 0) d.classList.add('raging');
    const inner = el('span', 'dry-in');
    inner.append(el('b', '', fmt(n)), ` since last ${name}`);
    d.append(inner);
    return tip(d, (n === 0
        ? `${name} hit on the last message.`
        : `Messages since the last ${name}. It hits 1 message in ${Math.round(1 / chance)}, so ${pct}% of waits get this long.`)
        + (n > full ? ` The next one is ${(n / full).toFixed(1)}× as strong.` : ` After ${full}, the next one gets stronger the longer you wait.`));
}

/** dpc shows a weapon's damage per character, explained on hover. */
export function dpc(n) {
    return term(el('span', 'dpc', `${dpcText(n)} DPC`), 'dpc',
        n >= 10000 ? `${fmt(n)} DPC: ${TERMS.dpc[0].toLowerCase()}` : undefined);
}

/**
 * bigStats is the worn weapon's damage in big figures: DPC and, when it
 * differs, the average. Same size, font and left edge, so they line up.
 * `plain` leaves out their own tips (the compact card has one of its own).
 */
export function bigStats(it, plain = false) {
    const box = el('div', 'big-stats');
    const one = (n, label, key) => {
        const s = el('div', `big-stat${key === 'dpc' ? ' main' : ''}`);
        if (!plain) term(s, key, n >= 10000 ? `${fmt(n)}: ${TERMS[key][0].toLowerCase()}` : undefined);
        s.append(el('b', '', dpcText(n)), el('span', '', label));
        box.append(s);
    };
    one(it.dpc, 'DPC', 'dpc');
    if (it.all_in && Math.abs(it.all_in - it.dpc) >= 0.005) one(it.all_in, 'Average', 'avg');
    return box;
}

/** allIn shows a weapon's all-in figure: DPC with its crits, echoes and poison averaged in. */
export function allIn(n) {
    return term(el('span', 'allin', `Avg ${dpcText(n)}`), 'avg',
        n >= 10000 ? `${fmt(n)}: ${TERMS.avg[0].toLowerCase()}` : undefined);
}

/** versus is a ▲/▼ chip: how a weapon's all-in compares with the one you're wearing. */
export function versus(it) {
    if (it.kind !== 'weapon' || it.equipped || !it.all_in || !wornAllIn) return null;
    const p = it.all_in / wornAllIn - 1;
    const c = Math.abs(p) < 0.005 ? el('span', 'vs-chip same', '= yours')
        : el('span', `vs-chip ${p > 0 ? 'up' : 'down'}`, `${p > 0 ? '▲' : '▼'} ${Math.abs(p) >= 10 ? `${Math.round(p + 1)}×` : `${Math.round(Math.abs(p) * 100)}%`} vs yours`);
    tip(c, 'Its average compared with the weapon you\'re wearing').tabIndex = -1;
    return c;
}

export const KIND_ORDER = [
    ['weapon', 'Weapons'], ['powerup', 'Power-ups'], ['kit', 'Kits'],
    ['chest', 'Chests'], ['key', 'Keys'], ['artefact', 'Artefacts'], ['pet', 'Pets'],
];

/** slotsOf reads a Weapon of Power's slot count from its description. */
export function slotsOf(it) {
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
 * `column` keeps a weapon's text in one block and its slots in another (the
 * worn weapon and the Players list's hover card). `fold` folds its power-ups
 * away behind the slot bar (the bag).
 */
export function itemCard(it, { count = 1, fresh = false, column = false, fold = false } = {}) {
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
    lines.append(...dryStreaks(it));
    box.append(lines);
    const slotted = slots ? slotList(it.powerups, slots, fold ? it.id : 0) : null;
    if (slotted) box.append(slotted);
    if (it.source && !it.equipped && it.kind !== 'artefact') box.append(el('div', 'source', `From ${it.source.replace(/^a (?=[AEIOU])/, 'an ')}${it.from_pot ? ' (can\'t go back in the pot)' : ''}`));
    const buttons = itemActions(it, count);
    if (buttons) box.append(buttons);
    if (column) {
        const main = el('div', 'vmain');
        main.append(...[...box.childNodes].filter((n) => n !== slotted));
        box.append(main);
        if (slotted) {
            box.append(slotted);
            box.classList.add('vs');
        }
    }
    return box;
}

/** itemActions is an item's row of buttons (Wear, Use, Sell, Pot...), or nothing if it has none. */
export function itemActions(it, count = 1) {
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
            const t = tip(el('button', '', 'Try on'), 'See what it is, and keep it on only if its average is better than yours. If it\'s cursed, you\'re stuck with it.');
            t.addEventListener('click', () => act('/api/tryon', { id: it.id }, t));
            row.append(t);
        }
        if (it.sell || it.listable) row.append(sellButton(it));
        potButtons(row, it, count);
        // An artefact's reason shows only on hover, on the button.
        if (it.why && it.kind !== 'artefact') row.append(el('span', 'why', it.why));
        return row;
    }
    if (it.sell || it.listable || (state?.me && it.pot)) {
        const row = el('div', 'item-actions');
        if (it.sell || it.listable) row.append(sellButton(it));
        potButtons(row, it, count);
        return row;
    }
    return null;
}

/**
 * The Sell button waiting for its confirming second press: which item, and
 * until when. Kept outside the button because the bag is redrawn whenever it
 * changes, and a redrawn button has to stay armed.
 */
let sellArmed = null;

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
