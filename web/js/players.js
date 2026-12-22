/** The Players bar: everyone, their gear and their damage. */
import { $, confirmTwice, el, fmt, nums, short } from './util.js';
import { act } from './api.js';
import { tip, tipCard } from './tips.js';
import { allIn, dpc, icon, itemCard, named, slotBar, slotsOf } from './items.js';

/** drawPlayers fills the side bar: everyone, their gear and their damage. */
export function drawPlayers(players, meId, medkits = 0) {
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
        // The artefacts they have running, a small picture each.
        if (p.artefacts?.length) {
            const row = el('div', 'parts');
            for (const a of p.artefacts) {
                const ends = new Date(a.until * 1000).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
                const pic = el('span', 'part');
                const img = el('img');
                img.src = `/sprites/items/${a.thing}.png`;
                img.alt = a.name;
                pic.append(img);
                tip(pic, `${a.name} running, until ${ends}`).tabIndex = -1;
                row.append(pic);
            }
            li.append(row);
        }
        // Which boss they're on only once they've opened their page.
        const status = p.joined ? `On ${p.boss} (${fmt(p.boss_num)})` : '';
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
