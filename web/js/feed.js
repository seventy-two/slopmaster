/** Recent: boss events, kills and hits. */
import { $, ago, el, nums, short } from './util.js';
import { SPECIAL } from './fx.js';
import { award, tip } from './tips.js';
import { icon } from './items.js';
import { bossName, cast } from './season.js';

/** A boss's line at the end of an event's text, in quotes (U6). */
export const TAUNT = / "([^"]+)"$/;

/**
 * eventLine reads a boss event for Recent (U15): which boss (from the cast,
 * so her name can be in her colour), the rest of the line with the viewer's
 * own name as "you", her line if she said one, and whether it's about them.
 */
export function eventLine(e, me) {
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

export function drawFeed(st) {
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
