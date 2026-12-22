/** The raid card's extras: the next attack, a new boss's arrival, the K.O. card. */
import { act, animate } from './bossanim.js';
import { bossSVG } from './sprite.js';
import { $, clock, el, fmt, nums, timeLeft } from './util.js';
import { ko, state } from './state.js';
import { refresh } from './api.js';
import { term, tip } from './tips.js';
import { raidRule, setFacts, setNodes, setScene, backdrop } from './bosses.js';

/** The new raid boss's arrival countdown (T6), ticking each second as
 * `show(seconds left)`; the state is fetched again when she's here. */
let arrivalTimer = 0;
/** The page's clock behind the server's, in seconds (threat.at is the server's now). */
let skew = 0;
/** What the running arrival clock writes to, so a redraw can re-arm it. */
let arrivalShow = null;
let arrivalKick = 0;
/**
 * arrivalClock counts down to a raid boss's arrival on the server's clock,
 * then fetches. If the fetch still says she's on her way (the page's clock
 * ran ahead), the redraw re-arms it, and it asks again every two seconds
 * rather than freezing (20 Dec 2026: a countdown stuck at 0:18).
 */
function arrivalClock(at, show) {
    clearInterval(arrivalTimer);
    arrivalShow = show;
    const tick = () => {
        const left = Math.ceil(at - (Date.now() / 1000 + skew));
        if (left <= 0) {
            show(0);
            clearInterval(arrivalTimer);
            const wait = Math.max(0, 2000 - (Date.now() - arrivalKick));
            setTimeout(() => { arrivalKick = Date.now(); refresh(); }, wait);
            return;
        }
        show(left);
    };
    tick();
    arrivalTimer = setInterval(tick, 1000);
}
export const KO_MS = 5000;
let koTimer = 0;

/**
 * drawCutin fills the raid card in the minute between raid bosses (U5):
 * the dead boss under a K.O. stamp for a few seconds, then the new one's
 * cut-in, which slides in once and holds until she arrives.
 */
function drawCutin(st) {
    const box = $('#cutin');
    const t = st.threat;
    if (t.at) skew = t.at - Date.now() / 1000;
    if (!t.arrives) {
        clearTimeout(koTimer);
        box.hidden = true;
        box.replaceChildren();
        delete box.dataset.shown;
        return;
    }
    box.hidden = false;
    if (ko && Date.now() < ko.until) {
        if (box.dataset.shown === `ko-${ko.boss.idx}`) {
            if (arrivalShow) arrivalClock(t.arrives, arrivalShow);
            return;
        }
        clearTimeout(koTimer);
        box.dataset.shown = `ko-${ko.boss.idx}`;
        box.className = 'cutin';
        box.style.setProperty('--sig', ko.boss.colour || 'var(--accent)');
        const panel = el('div', 'ko-panel');
        const v = ko.boss.variant, pic = el('div', `sprite${v ? ` v-${v} own-art${backdrop(v, ko.boss.idx)}` : ''}`);
        setScene(pic, ko.boss.scene);
        pic.dataset.rank = `Raid ${fmt(ko.boss.idx + 1)}`;
        pic.dataset.ko = '';
        pic.innerHTML = ko.boss.sprite ? `<img class="boss-art" src="${ko.boss.sprite}" alt="" width="128" height="128">` : `<div class="boss-art">${bossSVG()}</div>`;
        const text = el('div', 'ko-text');
        const sub = el('div', 'ko-sub');
        const left = el('span', 'num');
        sub.append(ko.finisher ? `Finished by ${ko.finisher} · ` : '', 'next boss in ', left);
        // One that got away (R2) says so, without the K.O. stamp.
        const fled = ko.outcome === 'escaped' || ko.outcome === 'wounded';
        const what = ko.outcome === 'escaped' ? 'got away' : ko.outcome === 'wounded' ? 'got away wounded' : 'defeated';
        text.append(nums(el('div', 'ko-what'), `Raid ${fmt(ko.boss.idx + 1)} ${what}`), el('div', 'ko-name', ko.boss.name), sub);
        panel.append(pic, el('div', 'stamp', fled ? 'FLED' : 'K.O.'), text);
        box.replaceChildren(panel);
        animate(pic, ko.boss.anim);
        if (!fled) act(pic, 'defeat', { hold: true });
        arrivalClock(t.arrives, (n) => { left.textContent = clock(n); });
        koTimer = setTimeout(() => drawCutin(state), ko.until - Date.now());
        return;
    }
    const b = st.raid;
    if (box.dataset.shown === `in-${b.idx}`) {
        if (arrivalShow) arrivalClock(t.arrives, arrivalShow);
        return;
    }
    // It slides in once: not again when the page redraws or reloads mid-minute.
    const slide = box.dataset.shown !== undefined || Date.now() / 1000 - (t.arrives - 60) < 8;
    box.dataset.shown = `in-${b.idx}`;
    box.className = `cutin${slide ? ' slide' : ''}`;
    box.style.setProperty('--sig', b.colour || 'var(--accent)');
    const band = el('div', 'band');
    const parts = [band];
    if (b.sprite) {
        const img = el('img', 'big');
        img.src = b.sprite;
        img.alt = '';
        parts.push(img);
    }
    const txt = el('div', 'txt');
    const when = el('div', 'incoming');
    txt.append(when, el('div', 'nm', b.name));
    if (b.title) txt.append(el('div', 'ep', b.title));
    if (b.blurb) txt.append(el('div', 'fl', b.blurb));
    parts.push(txt);
    if (b.mutator_name) {
        const m = el('div', 'mods');
        const c = el('span', `m mut mut-${b.mutator}`, b.mutator_name);
        term(c, 'mutator', `${b.mutator_name}: ${b.mutator_desc}`);
        m.append(c);
        parts.push(m);
    }
    box.replaceChildren(...parts);
    arrivalClock(t.arrives, (n) => nums(when, `Incoming · Raid ${fmt(b.idx + 1)} · ${clock(n)}`));
}

/** drawThreat fills the raid card's boxes (its next attack, its clock, its rule) and the chips under them. */
export function drawThreat(st, mult) {
    const t = st.threat;
    $('#raid').classList.toggle('arriving', !!t.arrives);
    drawCutin(st);
    // A minute between raid bosses: the kill has its moment, and damage in
    // that minute doesn't count. The cut-in covers the card meanwhile.
    if (t.arrives) return;
    clearInterval(arrivalTimer);
    // Its clock runs on chat time (R1): it carries on for up to ten minutes
    // after the last message from a person, then waits for the next one.
    const real = Date.now() / 1000;
    const paused = !!t.clock_stops && real >= t.clock_stops;
    const now = t.clock_stops ? Math.min(real, Math.max(t.clock_stops, t.at)) : real;
    const from = Math.round(4 - (t.tire_to - t.tire_from) / 3600);
    const life = {
        about: `This raid boss starts tiring after ${from} hours of chat, losing HP evenly until it has none at 4 hours. Its clock runs only while people chat: a quiet spell counts ten minutes at most${paused ? ', and it has stopped until the next message' : ''}. The damage already on it counts.`,
    };
    if (now < t.tire_from) {
        life.big = timeLeft(Math.ceil(t.tire_from - now));
        life.small = paused ? 'until it tires (paused)' : 'of chat until it tires';
    } else if (now < t.tire_to) {
        life.big = `${Math.round((100 * (now - t.tire_from)) / (t.tire_to - t.tire_from))}% gone`;
        life.small = 'tiring';
        life.cls = 'bad';
    } else {
        life.big = 'Worn out';
        life.small = 'the next hit kills it';
        life.cls = 'bad';
    }
    const attack = t.next_pct
        ? { big: t.hp ? `${fmt(t.hp)} HP` : `${t.share}% HP`, small: `hits back at ${t.next_pct}%`, cls: 'bad', about: `When it's down to ${t.next_pct}% (the lit mark on its bar) it hits everyone who has hurt it for ${t.hp
            ? `${fmt(t.hp)} hit points. It fights at level ${fmt(t.level)}, the average of everyone who fought the last one, weighted by damage. Lower levels take less.${st.me ? ` You'd take ${fmt(t.yours)}.` : ''}`
            : `${t.share}% of their HP.`}` }
        : { big: 'None', small: 'no more attacks', about: 'It has no attacks left.' };
    setFacts($('#raid'), [attack, life, raidRule(st.raid, mult)]);
    const parts = [];
    if (t.rage) parts.push(tip(el('span', 'm rage', 'Can rage'), 'It can fly into a rage at one player, which knocks them out.'));
    // Overheat (R4): your share of the cap this window, and when it cools
    // once you've hit it.
    const heat = st.me?.heat;
    if (heat && heat.dealt > 0 && heat.cools > real) {
        const full = heat.dealt >= heat.cap;
        const h = nums(el('span', full ? 'm heat hot' : 'm heat'),
            full ? `Overheated: cools in ${timeLeft(Math.ceil(heat.cools - real))}` : `Heat ${Math.min(99, Math.floor(100 * heat.dealt / heat.cap))}%`);
        tip(h, `Overheat: you can take at most a tenth of a raid boss's hit points (${fmt(heat.cap)} on this one) in any ten minutes. Past that your messages still hit your own boss but not the raid boss until your gun cools. Vorpal, Mega Vorpal and Thunderclap cut through.`);
        parts.push(h);
    }
    if (t.rally.length) {
        const r = nums(el('span', 'm rally'), st.me
            ? `Rally +${Math.round(t.rally_bonus * 100)}%`
            : `${t.rally.length} rallying`);
        tip(r, `Rally: each other player who has hit this boss, isn't knocked out and has chatted in the last hour adds 10% to your raid damage, up to 50%, and the extra counts as their damage. Now: ${t.rally.join(', ')}.`);
        parts.push(r);
    }
    setNodes($('#threat'), parts);
    // One mark on its bar: where it next hits back.
    const bar = $('#raid [data-bar]');
    const mark = $('.mark', bar) || bar.appendChild(el('i', 'mark'));
    mark.hidden = !t.next_pct;
    bar.classList.toggle('flip', t.next_pct >= 70); // what's left moves out of the mark's way
    mark.style.left = `${t.next_pct}%`;
}
