/** The Players bar: a scoreboard, two lines each, everything else on hover. */
import { $, confirmTwice, el, fmt, nums, short } from './util.js';
import { act } from './api.js';
import { tip, tipCard } from './tips.js';
import { icon, itemCard, named } from './items.js';

/**
 * drawPlayers fills the scoreboard: rank, gun, name and total damage, then
 * level, hit points, running artefacts and average damage. Each player keeps
 * their row, so a message doesn't shut an open card.
 */
export function drawPlayers(players, meId, medkits = 0) {
    const ol = $('#players');
    if (!players.length) {
        ol.replaceChildren(el('li', 'empty', 'Nobody has played yet.'));
        return;
    }
    const was = new Map([...ol.children].map((li) => [li.dataset.id, li]));
    const rows = players.map((p, i) => {
        const li = was.get(p.id) || el('li');
        li.dataset.id = p.id;
        fillRow(li, p, i + 1, meId, medkits);
        return li;
    });
    if (rows.length !== ol.children.length || rows.some((li, i) => ol.children[i] !== li)) ol.replaceChildren(...rows);
}

function fillRow(li, p, rank, meId, medkits) {
    li.className = `${p.id === meId ? 'me' : ''}${p.out ? ' out' : ''}`;
    const gun = el('span', 'pr-gun');
    const pic = p.weapon && icon(p.weapon, 2, true);
    if (pic) gun.append(pic);
    const name = el('span', 'pname', p.name);
    if (p.bot) name.append(el('span', 'bot-tag', 'BOT'));
    const line = el('span', 'pr-line');
    line.append(nums(el('span', 'plevel'), `Lv ${p.level}`));
    if (p.out) {
        line.append(el('span', 'pko', 'KO'));
        if (medkits && meId && p.id !== meId) line.append(reviveButton(p));
    } else {
        const bar = el('span', `mini${p.hp / p.max_hp < 0.25 ? ' low' : ''}`);
        const fill = el('span');
        fill.style.width = `${(100 * p.hp) / p.max_hp}%`;
        bar.append(fill);
        line.append(bar);
    }
    if (p.artefacts?.length) {
        const run = el('span', 'pr-arts');
        for (const a of p.artefacts) run.append(artPic(a));
        line.append(run);
    }
    const w = p.weapon;
    li.replaceChildren(el('span', 'pr-rank', rank), gun, name, el('span', 'dealt', short(p.dealt)), line,
        el('span', 'pr-avg', w?.dpc ? `avg ${short(w.all_in || w.dpc)}` : w ? '' : 'no gun'));
    tipCard(li, () => playerCard(p));
}

function artPic(a) {
    const img = el('img');
    img.src = `/sprites/items/${a.thing}.png`;
    img.alt = a.name;
    return img;
}

/** playerCard is a row's hover card: their numbers, artefacts, pet, boss and gun. */
function playerCard(p) {
    const box = el('div', 'pcard');
    const head = el('div', 'src-head');
    head.append(el('b', '', p.name), el('span', 'n', `${fmt(p.dealt)} damage`));
    box.append(head);
    const line = (label, what) => {
        const d = el('div', 'pc-line');
        d.append(el('span', '', label), what);
        box.append(d);
    };
    line('Hit points', el('span', 'n', p.out ? 'Knocked out' : `${fmt(p.hp)} / ${fmt(p.max_hp)}`));
    for (const a of p.artefacts || []) {
        const ends = new Date(a.until * 1000).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
        const what = el('span', 'pc-art');
        what.append(artPic(a), a.name);
        line(`Until ${ends}`, what);
    }
    if (p.pet) line('Pet', named(p.pet));
    if (p.joined) line('Fighting', el('span', '', `${p.boss} (${fmt(p.boss_num)})`));
    else if (!p.bot) line('Autopilot', el('span', '', 'until they open the page'));
    if (p.bot) line('Bot', el('span', '', 'plays on autopilot'));
    if (p.weapon) box.append(itemCard(p.weapon, { column: true }));
    return box;
}

/** reviveButton uses one of your Medkits on a knocked-out friend. */
function reviveButton(p) {
    const b = tip(el('button', 'revive', 'Medkit'), `Use one of your Medkits to get ${p.name} back up at full HP`);
    b.addEventListener('click', () => confirmTwice(b, 'Use one?', () => act('/api/revive', { user: p.id }, b)));
    return b;
}
