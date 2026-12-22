/** Boss cards: the raid boss and your own, and the raid's top hitters. */
import { sprite } from './pfx.js';
import { bossSVG } from './sprite.js';
import { $, el, fmt, nums, short } from './util.js';
import { term, tip, tipCard } from './tips.js';

const prevBoss = new WeakMap(); // card -> boss name shown, to animate a new arrival

/** A pixel crown for Mega bosses (12 x 6). */
export const CROWN = '<svg class="crown" viewBox="0 0 12 6" aria-hidden="true">'
    + '<path fill="#f5c542" d="M0 2h1v1h1v-1h1v1h1v-2h1v-1h2v1h1v2h1v-1h1v1h1v-1h1v4h-12z"/>'
    + '<path fill="#e65a5a" d="M5 3h2v1h-2z"/></svg>';

/**
 * weakMult is how much a weakness multiplies your hits: triple with the
 * Weakspot unique on your worn weapon, otherwise double.
 */
export function weakMult(me) {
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
export function drawBoss(card, b, mult, rank) {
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

/**
 * drawSources lists where the damage on your own boss came from (Your boss,
 * where the card has the room): this boss, with a bar for its share, and today.
 */
export function drawSources(sources) {
    const all = sources.reduce((a, x) => a + x.boss, 0);
    $('#mine-dmg').hidden = !sources.length;
    $('#mine-dmg-list').replaceChildren(...sources.map((x) => {
        const li = el('li', `src-${x.source}`);
        const pct = all ? (100 * x.boss) / all : 0;
        li.style.setProperty('--share', `${pct}%`);
        const boss = el('span', x.boss ? 'n' : 'n none', x.boss ? short(x.boss) : '–');
        if (x.boss) boss.title = `${fmt(x.boss)}, ${pct < 1 ? 'under 1' : Math.round(pct)}% of it`;
        const today = el('span', 'n today', x.today ? short(x.today) : '–');
        if (x.today) today.title = fmt(x.today);
        li.append(el('span', 'name', x.name), boss, today);
        return li;
    }));
}

/** raidSources is a hitter's hover card: their damage on this raid boss by where it came from. */
function raidSources(t) {
    const card = el('div', 'src-tip');
    const head = el('div', 'src-head');
    head.append(el('b', '', t.name), el('span', 'n', short(t.dmg)));
    const ul = el('ul');
    for (const x of t.sources) {
        const li = el('li', `src-${x.source}`), pct = (100 * x.n) / t.dmg;
        li.style.setProperty('--share', `${pct}%`);
        li.append(el('span', 'name', x.name), el('span', 'n', short(x.n)), el('span', 'n today', pct < 1 ? '<1%' : `${Math.round(pct)}%`));
        ul.append(li);
    }
    card.append(head, ul);
    return card;
}

/** drawTop lists who has done most to the raid boss; each has a breakdown on hover. */
export function drawTop(top, meName) {
    const ol = $('#raid-top');
    if (!top.length) {
        ol.replaceChildren(el('li', 'empty', 'Nobody has hit it yet.'));
        return;
    }
    // Each player keeps their row, so a new message doesn't shut an open breakdown.
    const rows = new Map([...ol.children].map((li) => [li.dataset.name, li]));
    const now = top.map((t) => {
        const li = rows.get(t.name) || el('li');
        li.dataset.name = t.name;
        li.classList.toggle('me', t.name === meName);
        li.replaceChildren(el('span', '', t.name), el('span', 'n', short(t.dmg)));
        tipCard(li, () => raidSources(t));
        return li;
    });
    if (now.length !== ol.children.length || now.some((li, i) => ol.children[i] !== li)) ol.replaceChildren(...now);
}
