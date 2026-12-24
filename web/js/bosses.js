/** Boss cards: the raid boss and your own, and the raid's top hitters. */
import { animate } from './bossanim.js';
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
 * Weakspot unique on your worn weapon, otherwise double (always double while
 * Analyser runs).
 */
export function weakMult(me) {
    if (me?.effects?.some((e) => e.effect === 'analyse')) return 2;
    const w = me?.items.find((i) => i.equipped && i.kind === 'weapon');
    return w?.lines.some((l) => l.startsWith('★ Weakspot')) ? 3 : 2;
}

/**
 * TRAITS is the strip down a boss card's right edge, always in this order:
 * the trait, its name, its icon and what a weakness or resistance changes.
 */
const TRAITS = [
    ['poison', 'Poison', 'poison', 'poison damage'],
    ['crit', 'Crits', 'crit', 'the extra damage from crits'],
    ['echo', 'Echoes', 'echop', 'echoes'],
    ['vorpal', 'Vorpal', 'vorpal', 'your chance of a Vorpal'],
];

/**
 * backdrop is the class for which of a variant's four backdrops (bg-1 to
 * bg-4) a boss stands in: her number says, so everyone sees the same one and
 * it stays put for the whole fight. A normal boss has her own scene instead.
 */
export const backdrop = (variant, n) => (variant ? ` bg-${(n % 4) + 1}` : '');

/** setScene puts a boss's own backdrop behind her; without one (and for variants, which have theirs) it's plain. */
export function setScene(sprite, scene) {
    sprite.classList.toggle('scene', !!scene);
    if (scene) sprite.style.setProperty('--scene', `url("${scene}")`);
    else sprite.style.removeProperty('--scene');
}

/** drawBoss fills a boss card: her portrait, name and bar. */
export function drawBoss(card, b) {
    const sprite = $('[data-sprite]', card);
    const key = `${b.name}|${b.sprite || ''}|${b.variant || ''}|${b.variant ? b.idx % 4 : ''}`;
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
        sprite.className = `sprite${b.variant ? ` v-${b.variant}` : ''}${backdrop(b.variant, b.idx || 0)}${ownArt ? ' own-art' : ''}`;
        setScene(sprite, b.scene);
        if (prevBoss.get(card) && prevBoss.get(card) !== b.name && !b.anim) sprite.classList.add('arrive');
        prevBoss.set(card, b.name);
        animate(sprite, b.anim);
    }
    const name = $('[data-name]', card);
    name.textContent = b.name;
    // Her title, the joke and the lore are on hover over the name or picture.
    const about = [b.title, b.blurb, b.history].filter(Boolean).join('\n\n');
    name.className = `boss-name${b.variant ? ` vn-${b.variant}` : ''}${about ? ' has-history' : ''}`;
    for (const e of [name, sprite]) {
        if (about) tip(e, about);
        else { delete e.dataset.tip; e.removeAttribute('tabindex'); }
    }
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
    hp.textContent = `${short(left)} left`;
    hp.title = `${fmt(left)} / ${fmt(b.hp)} HP`;
}

/** setNodes swaps e's children for `nodes`, unless they'd read the same: a hover isn't lost to a message. */
export function setNodes(e, nodes) {
    const now = nodes.map((n) => n.outerHTML).join('');
    if (e.dataset.was === now) return;
    e.dataset.was = now;
    e.replaceChildren(...nodes);
}

/**
 * setFacts fills a card's boxes, each { big, small, about, cls, term }.
 * A box keeps its element, so a message doesn't shut its hover.
 */
export function setFacts(card, facts) {
    const row = $('[data-facts]', card);
    facts.forEach((f, i) => {
        const box = row.children[i] || row.appendChild(el('div'));
        const key = JSON.stringify(f);
        if (box.dataset.was === key) return;
        box.dataset.was = key;
        box.className = f.cls || '';
        box.replaceChildren(el('b', '', f.big), f.small);
        delete box.dataset.help;
        if (f.term) term(box, f.term, f.about);
        else tip(box, f.about);
        box.tabIndex = 0;
    });
    while (row.children.length > facts.length) row.lastChild.remove();
}

/**
 * drawTraits fills the strip: green for what she's weak to, red for what she
 * resists (crossed out when the raid's rule turns it off), faded for normal.
 */
export function drawTraits(card, b, mult) {
    const box = $('[data-traits]', card);
    TRAITS.forEach(([trait, name, icon, what], i) => {
        const off = b.mutator === 'instagib' && (trait === 'poison' || trait === 'echo');
        const [cls, n, about] = off ? ['bad off', '✕', `does nothing to this boss (${b.mutator_name})`]
            : b.weak?.includes(trait) ? ['good', `×${mult}`, `she's weak to it. ${what[0].toUpperCase()}${what.slice(1)} ×${mult}${mult === 3 ? ', thanks to Weakspot' : ' (×3 with Weakspot)'}`]
                : b.resist?.includes(trait) ? ['bad', '×½', `she resists it. ${what[0].toUpperCase()}${what.slice(1)} ×½. Opportunist ignores it`]
                    : ['', '×1', 'normal against this boss'];
        // A Vorpal hits both bosses at once, so its chance counts both.
        const both = trait === 'vorpal' ? ' A Vorpal hits both bosses, so its chance counts them both.' : '';
        let e = box.children[i];
        if (!e) {
            e = box.appendChild(el('div'));
            const pic = el('img');
            pic.src = `/sprites/items/${icon}.png`;
            pic.alt = '';
            e.append(pic, el('b'));
            e.setAttribute('role', 'img');
        }
        e.className = cls;
        e.lastChild.textContent = n;
        const text = `${name}: ${about}.${both}`;
        if (e.dataset.tip !== text) tip(e, text).setAttribute('aria-label', text);
    });
}

/** drawMineFacts fills your boss's boxes: how far you are from the wall, and where it is. */
export function drawMineFacts(b, threat) {
    const past = b.idx + 1 - threat.wall;
    const about = past > 0
        ? `You're past the wall (boss ${fmt(threat.wall)}). Each boss here is an extra 20% tougher, and Vorpal kills one, not two. Every raid boss killed moves the wall on ${threat.wall_per_raid}.`
        : `Bosses are quick up to boss ${fmt(threat.wall)}, and get much tougher after it. Every raid boss killed moves the wall on ${threat.wall_per_raid}.`;
    setFacts($('#mine'), [
        past > 0 ? { big: `+${fmt(past)}`, small: 'past the wall', cls: 'past' }
            : past < 0 ? { big: fmt(-past), small: 'to go to the wall' } : { big: 'Here', small: 'this boss is the wall' },
        { big: `Boss ${fmt(threat.wall)}`, small: 'where the wall is' },
    ].map((f) => ({ ...f, about, term: 'wall' })));
}

/**
 * drawStack splits a bar between `parts` ({ key, name, n, cls }), biggest
 * first: the name on a wide enough part, its number on a wider one. Each part
 * keeps its element, so a message doesn't shut an open breakdown.
 */
function drawStack(box, parts, none, each) {
    const all = parts.reduce((a, x) => a + x.n, 0);
    if (!all) {
        box.replaceChildren(el('span', 'none', none));
        return;
    }
    const was = new Map([...box.children].map((e) => [e.dataset.key, e]));
    const now = parts.map((x) => {
        const e = was.get(x.key) || el('div');
        e.dataset.key = x.key;
        e.className = x.cls;
        e.style.setProperty('--v', x.n / all);
        const kids = [];
        if (x.n / all > 0.1) kids.push(el('span', '', x.name));
        if (x.n / all > 0.28) kids.push(el('span', 'n', short(x.n)));
        e.replaceChildren(...kids);
        each?.(e, x);
        return e;
    });
    if (now.length !== box.children.length || now.some((e, i) => box.children[i] !== e)) box.replaceChildren(...now);
}

/** srcTip is a breakdown's hover card: a line a source, with its share under it. */
function srcTip(name, total, rows, heads) {
    const card = el('div', 'src-tip');
    const head = el('div', 'src-head');
    head.append(el('b', '', name), el('span', 'n', total));
    const ul = el('ul');
    if (heads) {
        const li = el('li', 'heads');
        li.append(el('span'), ...heads.map((h) => el('span', '', h)));
        ul.append(li);
    }
    for (const r of rows) {
        const li = el('li', `src-${r.source}`);
        li.style.setProperty('--share', `${r.pct}%`);
        li.append(el('span', 'name', r.name), el('span', 'n', r.n), el('span', 'n today', r.last));
        ul.append(li);
    }
    card.append(head, ul);
    return card;
}

/** drawSources splits the damage on your own boss by where it came from; today's is on hover. */
export function drawSources(sources) {
    const bar = $('#mine-dmg');
    const all = sources.reduce((a, x) => a + x.boss, 0);
    const parts = sources.filter((x) => x.boss).sort((a, b) => b.boss - a.boss);
    drawStack(bar, parts.map((x) => ({ key: x.source, name: x.name, n: x.boss, cls: `src-${x.source}` })), 'Nothing yet');
    $('#mine [data-yours]').textContent = all ? short(all) : '';
    if (!sources.length) {
        delete bar.dataset.tip;
        bar.removeAttribute('tabindex');
        return;
    }
    tipCard(bar, () => srcTip('Your damage', short(all), sources.map((x) => ({
        source: x.source, name: x.name, pct: all ? (100 * x.boss) / all : 0,
        n: x.boss ? short(x.boss) : '–', last: x.today ? short(x.today) : '–',
    })), ['This boss', 'Today']));
}

/** drawTop splits the raid boss's damage between who did it; each has a breakdown on hover. */
export function drawTop(top, meName) {
    const mine = top.find((t) => t.name === meName);
    $('#raid [data-yours]').textContent = mine?.dmg ? `you ${short(mine.dmg)}` : '';
    drawStack($('#raid-top'), top.map((t) => ({ key: t.name, name: t.name, n: t.dmg, cls: t.name === meName ? 'me' : '', t })), 'Nobody has hit it yet', (e, { t }) => {
        e.setAttribute('aria-label', `${t.name}: ${short(t.dmg)}`);
        tipCard(e, () => srcTip(t.name, short(t.dmg), t.sources.map((x) => {
            const pct = (100 * x.n) / t.dmg;
            return { source: x.source, name: x.name, pct, n: short(x.n), last: pct < 1 ? '<1%' : `${Math.round(pct)}%` };
        })));
    });
}
