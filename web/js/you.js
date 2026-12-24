/** The You card: level and HP, adrenaline and artefacts, pet, finds, jobs, next step. */
import { $, ago, confirmTwice, el, fmt, nums, short, timeLeft } from './util.js';
import { ko } from './state.js';
import { act } from './api.js';
import { term, tip } from './tips.js';
import { icon } from './items.js';

/* ---- A "next step" line for new players (U20) ---- */

const TIPS_KEY = 'slop:tips-off';

/**
 * nextStep picks one thing for a new player to do from their state, first
 * match wins, as [lead, name in bold, rest] (or null): open the Welcome
 * Pack, wear a better weapon, wear an unknown gun to identify it, slot a
 * power-up, a Medkit when knocked out, keys for their chests.
 */
function nextStep(me) {
    const bag = me.items.filter((i) => !i.equipped);
    const worn = me.items.find((i) => i.equipped && i.kind === 'weapon');
    const pack = bag.find((i) => i.thing === 'welcome');
    if (pack) return ['You have a ', pack.name, '. Press Open on it in your bag: it has Repair Kits, Medkits and three chests with their keys.'];
    const better = bag.filter((i) => i.kind === 'weapon' && i.dpc && !i.why && (!worn || (i.all_in || i.dpc) > (worn.all_in || worn.dpc || 0)))
        .sort((a, b) => (b.all_in || b.dpc) - (a.all_in || a.dpc))[0];
    if (better) return ['Your ', better.name, ` does more damage than ${worn ? 'the gun you\'re wearing' : 'your bare hands'}. Press Wear on it in your bag.`];
    const unknown = bag.find((i) => i.kind === 'weapon' && !i.dpc && !i.why);
    if (unknown) return ['Your ', unknown.name, " is unidentified. Wear it to find out what it does; if it's cursed, a Repair Kit fixes it."];
    const pu = bag.find((i) => i.kind === 'powerup' && i.action && !i.why);
    if (pu && worn) return ['Slot your ', pu.name, ' into your weapon: press Slot on it in your bag.'];
    if (me.out && me.medkits) return ["You're knocked out. A ", 'Medkit', ' revives you now: press it next to your hit points.'];
    const locked = bag.find((i) => i.kind === 'chest' && /key|crowbar/i.test(i.why || ''));
    if (locked) return ['Your ', locked.name, ` needs a key: ${locked.why.replace(/\.$/, '')}. Keys are 50 slopcoin in the shop.`];
    return null;
}

export function drawNextStep(me) {
    const p = $('#next-step');
    const step = me.raid_kills < 10 && !localStorage.getItem(TIPS_KEY) ? nextStep(me) : null;
    p.hidden = !step;
    if (!step) return;
    const key = step.join('');
    if (p.dataset.key === key) return;
    p.dataset.key = key;
    const hide = el('button', 'quiet', 'Hide tips ✕');
    hide.addEventListener('click', () => {
        localStorage.setItem(TIPS_KEY, '1');
        p.hidden = true;
    });
    p.replaceChildren(el('span', 'ns-label', 'Next step'), el('span', 'ns-text'), hide);
    $('.ns-text', p).append(step[0], el('b', '', step[1]), step[2]);
}

/** drawPet shows the worn pet, small, in the You card. */
export function drawPet(me) {
    const box = $('#you-pet');
    box.replaceChildren(el('h3', '', 'Pet'));
    const pet = me.items.find((i) => i.equipped && i.kind === 'pet');
    box.hidden = !pet; // only shown when you have one
    if (!pet) return;
    // Text on the left, the sprite on the right, against the card's edge.
    const row = el('div', 'pet-row');
    const i = icon(pet, 1.5);
    const text = el('div', 'pet-text');
    const name = tip(el('div', 'pet-name', pet.name), (pet.lines || []).join(' '));
    name.style.color = `var(--r${pet.rarity})`;
    text.append(name);
    if (pet.action) {
        const b = el('button', '', pet.action);
        b.addEventListener('click', () => act('/api/unequip', { slot: 'pet' }));
        text.append(b);
    }
    row.append(text);
    if (i) row.append(i);
    box.append(row);
}

/** drawFinds lists the player's lucky finds in the last 30 minutes, newest first. */
export function drawFinds(me) {
    const finds = me.finds || [];
    $('#finds').hidden = !finds.length;
    const ul = $('#finds-list');
    ul.replaceChildren();
    for (const f of finds) {
        const li = el('li');
        const i = icon(f, 1);
        if (i) li.append(i);
        li.append(el('span', 'name', f.name), el('span', 'n', ago(f.at)));
        ul.append(li);
    }
}

/**
 * drawJobs lists today's three daily jobs (M6) with a bar each: two your
 * own, one everyone fills together, and what each pays.
 */
export function drawJobs(me) {
    const jobs = me.jobs || [];
    $('#jobs').hidden = !jobs.length;
    const isDone = (j) => ((j.group ? j.total : j.have) || 0) >= j.target;
    const n = jobs.filter(isDone).length, count = $('#jobs-count'); // phones: all there is until it's opened
    count.textContent = n === jobs.length ? 'All done' : `${n} of ${jobs.length} done`;
    count.classList.toggle('done', n === jobs.length);
    const ul = $('#jobs-list');
    ul.replaceChildren();
    for (const j of jobs) {
        const have = (j.group ? j.total : j.have) || 0;
        const done = have >= j.target;
        const li = el('li', ['job', j.group ? 'group' : '', done ? 'done' : ''].filter(Boolean).join(' '));
        const top = el('div', 'job-top');
        top.append(el('span', 'job-text', j.text), nums(el('span', 'job-n'), `${fmt(Math.min(have, j.target))}/${fmt(j.target)}`));
        const bar = el('div', 'bar job-bar');
        bar.setAttribute('role', 'meter');
        bar.setAttribute('aria-label', j.text);
        bar.setAttribute('aria-valuemin', '0');
        bar.setAttribute('aria-valuemax', String(j.target));
        bar.setAttribute('aria-valuenow', String(Math.min(have, j.target)));
        const fill = el('span');
        fill.style.width = `${Math.min(100, (100 * have) / j.target)}%`;
        bar.append(fill);
        let pays = j.paid ? `Done: you got ${j.reward.text}` : `Pays ${j.reward.text}`;
        if (j.group && !j.paid) pays += done ? ' to everyone who helped; help once to get yours' : ` to everyone who helps${j.have ? ` (you: ${fmt(j.have)})` : ''}`;
        li.append(top, bar, nums(el('div', 'job-pays'), pays));
        ul.append(li);
    }
}

/**
 * drawKoMedkit is the Medkit button beside your hit points while you're
 * knocked out and have one (22 Dec 2026, the user): one press and you're up.
 */
let koKit = null;
function drawKoMedkit(me) {
    const b = $('#ko-medkit');
    koKit = me.out ? me.items.find((i) => i.thing === 'medkit') : null;
    b.hidden = !koKit;
    if (!koKit) return;
    nums(b, `Use Medkit · ${fmt(me.medkits)}`);
    b.disabled = !!koKit.why;
    tip(b, koKit.why || 'Back up now, at full HP.');
}
$('#ko-medkit').addEventListener('click', (ev) => { if (koKit) act('/api/use', { id: koKit.id }, ev.currentTarget); });

/** drawLife shows the player's level, hit points and experience. */
export function drawLife(me, prev) {
    // Each part on one line: the tag wraps only between parts on phones.
    nums($('#you-level'), [`Level ${me.level}`, `${short(me.dealt)} raid damage`, `${fmt(me.messages)} messages`].map((s) => s.replaceAll(' ', '\u00a0')).join(' · '));
    const life = $('#life');
    life.setAttribute('aria-valuemax', me.max_hp);
    life.setAttribute('aria-valuenow', me.hp);
    life.classList.toggle('low', me.hp / me.max_hp < 0.25);
    $('span', life).style.width = `${(100 * me.hp) / me.max_hp}%`;
    if (prev && me.hp < prev.hp && me.level === prev.level) {
        life.classList.remove('hurt');
        void life.offsetWidth; // restart the animation
        life.classList.add('hurt');
    }
    $('#life-text').textContent = me.out
        ? `0 / ${fmt(me.max_hp)} HP`
        : `${fmt(me.hp)} / ${fmt(me.max_hp)} HP${me.full_in ? ` · full in ${timeLeft(me.full_in)}` : ''}`;
    const ko = $('#ko');
    ko.hidden = !me.out;
    if (me.out) {
        ko.textContent = `Knocked out: your messages only hit your own boss. You're back in ${timeLeft(me.back_in)}, or sooner if you use a Medkit or the raid boss goes.`;
    }
    drawKoMedkit(me);
    const xp = $('#xp');
    const span = me.next_xp - me.level_xp;
    const into = me.xp - me.level_xp;
    xp.setAttribute('aria-valuemax', span);
    xp.setAttribute('aria-valuenow', into);
    $('span', xp).style.width = `${Math.min(100, (100 * into) / span)}%`;
    $('#xp-text').textContent = `${fmt(into)} / ${fmt(span)} XP to level ${me.level + 1}`;
    tip(xp, `XP comes from raid bosses you've hit. The top three by damage get a quarter more, and low levels catch up faster. Each level is +10% damage, +10 HP and a step on the Slop Grid.`).tabIndex = -1;
}

/** lifeTip says what the raid boss's next attack would do to you. */
export function lifeTip(st) {
    const me = st.me, t = st.threat, life = $('#life');
    let text;
    if (me.out) text = 'Knocked out of this raid.';
    else if (!t.next_pct) text = 'The raid boss has no attacks left.';
    else {
        const dmg = t.yours, pct = Math.round((100 * dmg) / me.max_hp);
        text = dmg >= me.hp
            ? `Its next attack (at ${t.next_pct}%) takes ${fmt(dmg)} HP, ${pct}% of your full health: enough to knock you out.`
            : `Its next attack (at ${t.next_pct}%) takes ${fmt(dmg)} HP, ${pct}% of your full health: you'd be left on ${fmt(me.hp - dmg)}.`;
    }
    tip(life, text).tabIndex = -1;
}

export function drawAdrenaline(me) {
    const cap = me.max_adrenaline || 100; // more with Energy
    const a = Math.min(cap, me.adrenaline);
    const bar = $('#adrenaline');
    bar.setAttribute('aria-valuenow', Math.floor(a));
    bar.setAttribute('aria-valuemax', Math.floor(cap));
    $('span', bar).style.width = `${(100 * a) / cap}%`;
    // What's free, and what running artefacts are holding (nothing said when nothing is held).
    const held = Math.floor(cap) - Math.floor(a);
    const at = $('#adrenaline-text');
    at.replaceChildren(`${fmt(Math.floor(a))} / ${fmt(Math.floor(cap))} `, term(el('span', '', 'free'), 'free'), held > 0 ? ` · ${fmt(held)} held` : '');
    const arts = me.items.filter((i) => i.kind === 'artefact');
    const ready = [...new Set(arts.filter((i) => !i.why).map((i) => i.name))];
    const how = 'A running artefact holds some of the bar, and gives it back when it ends.';
    tip(bar, !arts.length ? `${how} You have no artefacts.`
        : ready.length ? `${how} Enough free for: ${ready.join(', ')}.` : `${how} Not enough free for any of your artefacts.`).tabIndex = -1;
    const boost = $('#boost');
    const fx = $('#effects');
    // A × waiting for its second click survives the redraw a message brings.
    if (boost.querySelector('.armed') || fx.querySelector('.armed')) return;
    boost.hidden = me.boost <= 1;
    if (me.boost > 1) {
        nums(boost, `${me.boost}× damage · ${timeLeft(me.boost_left)} left`);
        boost.append(stopButton('damage', `${me.boost}× damage`));
    }
    // The other artefacts running, a chip each, with a × to stop it.
    fx.replaceChildren(...(me.effects || []).map((e) => {
        const c = nums(el('span', `boost fx fx-${e.effect}`), `${e.name} · ${timeLeft(e.left)}`);
        if (e.effect !== 'hourglass') c.append(stopButton(e.effect, e.name));
        return c;
    }));
    if (me.second_wind) {
        fx.append(tip(el('span', `boost fx fx-wind${me.second_wind === 'spent' ? ' spent' : ''}`), me.second_wind === 'ready'
            ? 'Second Wind: the next knockout leaves you on 1 HP.'
            : 'Second Wind is used up. Kill your own boss to get it back.'));
        fx.lastChild.textContent = `Second Wind · ${me.second_wind}`;
    }
}

/**
 * stopButton is a running artefact's ×: it ends it early (asks twice), and
 * what it held of the adrenaline bar is free again, so a gun with a smaller
 * bar can be worn (20 Dec 2026, the user). No refund.
 */
function stopButton(effect, name) {
    const b = el('button', 'fx-stop', '×');
    b.type = 'button';
    b.setAttribute('aria-label', `Stop ${name}`);
    tip(b, `Stop ${name} now. You get its adrenaline back, but not the artefact.`);
    b.addEventListener('click', () => confirmTwice(b, 'Stop?', () => {
        b.classList.remove('armed'); // so the redraw that follows isn't held back
        act('/api/deactivate', { effect }, b);
    }));
    return b;
}
