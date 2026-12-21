/** How items look: sprites, names, power-up chips, DPC and the item card. */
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
export function slotBar(w) {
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

/** dpc shows a weapon's damage per character, explained on hover. */
export function dpc(n) {
    return term(el('span', 'dpc', `${dpcText(n)} DPC`), 'dpc',
        n >= 10000 ? `${fmt(n)} DPC: ${TERMS.dpc[0].toLowerCase()}` : undefined);
}

/** allIn shows a weapon's all-in figure: DPC with its crits, echoes and poison averaged in. */
export function allIn(n) {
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
 * `column` puts a weapon's power-up slots in a column down the right (the
 * worn weapon; CSS turns it back into a row on narrow screens).
 */
export function itemCard(it, { count = 1, fresh = false, column = false } = {}) {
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
