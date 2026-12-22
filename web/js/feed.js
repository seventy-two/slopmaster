/**
 * Recent, one thing a tab: News (boss events and kills in one list, newest
 * first), Chat (who's been hitting, and how hard) and You (your own timeline).
 */
import { $, el, fmt, nums, short } from './util.js';
import { state } from './state.js';
import { SPECIAL } from './fx.js';
import { award, tip } from './tips.js';
import { icon } from './items.js';
import { bossName, cast } from './season.js';
import { markMore } from './page.js';

/** A boss's line at the end of an event's text, in quotes (U6). */
export const TAUNT = / "([^"]+)"$/;

/** when is a short age for the right-hand column ("now", "5m", "3h", "2d"), the full time on hover. */
function when(unix) {
    const m = Math.max(0, Date.now() / 1000 - unix) / 60;
    const e = nums(el('time', 'n'), m < 1 ? 'now' : m < 60 ? `${Math.floor(m)}m` : m < 1440 ? `${Math.floor(m / 60)}h` : `${Math.floor(m / 1440)}d`);
    e.title = new Date(unix * 1000).toLocaleString('en-GB', { weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
    return e;
}

const esc = (t) => t.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');

/** named says whether a list of names ("Hyp, slamm and dk") has this one. */
const named = (list, name) => !!name && list.split(/, | and /).includes(name);

/** asYou puts "you" for the viewer's own name. */
const asYou = (text, me) => (me ? text.replace(new RegExp(`(^|[\\s,(])${esc(me.name)}(?=[\\s,.:)']|$)`, 'g'), '$1you') : text);

/** cap starts a line with a capital ("You revived slamm"). */
const cap = (t) => t.charAt(0).toUpperCase() + t.slice(1);

/**
 * attackParts reads an attack's short form ("40%: 280 HP off 3 players (Hyp
 * and dk blocked) (Evelyn held on)"), or null for one it doesn't know.
 */
function attackParts(e) {
    const all = (e.short || '').match(/^(\d+)%: (.+) blocked it$/);
    if (all) return { at: all[1], hp: '', off: '', blocked: all[2], held: '' };
    const m = (e.short || '').match(/^(\d+)%: (\d+%?) HP off (.+?)(?: \((.+?) blocked\))?(?: \((.+?) held on\))?$/);
    return m && { at: m[1], hp: m[2], off: m[3], blocked: m[4] || '', held: m[5] || '' };
}

/**
 * eventLine reads a boss event: which boss (from the cast, so her name can
 * be in her colour), the rest of the line, her line if she said one, and
 * whether it hurt the viewer (`mine`: not if their Shield took it).
 */
export function eventLine(e, me) {
    let text = e.text.replace(/\uFE0F/g, '');
    const said = text.match(TAUNT)?.[1] || '';
    text = text.replace(TAUNT, '');
    const icon = text.match(/^(\p{Extended_Pictographic}\s*)/u)?.[1] || '';
    text = text.slice(icon.length);
    // The longest cast name the line starts with (variants carry a prefix: "Mega-Yuki").
    const c = cast.filter((x) => new RegExp(`^(\\w+-)?${esc(x.name)}\\b`).test(text))
        .sort((a, b) => b.name.length - a.name.length)[0];
    let boss = '';
    if (c) {
        boss = text.slice(0, text.indexOf(c.name) + c.name.length);
        text = text.slice(boss.length);
    } else if (e.short) {
        text = e.short.replace(/\uFE0F/g, '').slice(icon.length); // an older line: its short form
    }
    const a = e.kind === 'attack' ? attackParts(e) : null;
    let mine = false;
    if (me && e.kind !== 'revive' && e.kind !== 'sphere') {
        const about = e.mine || asYou(text, me) !== text;
        const safe = a ? named(a.blocked, me.name) : /Shield takes it/.test(e.text);
        mine = about && !safe;
    }
    return { boss, rest: asYou(text, me), said, mine, attack: a };
}

/** MARKS are the signs down the left of News, so kinds can be told apart at a glance. */
const MARKS = {
    attack: ['⚔', 'Boss attack'], knockout: ['☠', 'Knocked out'], rage: ['‼', 'Rage'], revive: ['✚', 'Revived'], sphere: ['◆', 'Key Sphere'],
    raid: ['★', 'Raid boss'], ladder: ['▲', 'Own boss'],
};

/** row is one line of News: a mark, what happened (more lines under it) and when. */
function row(kind, at, ...what) {
    const li = el('li', `row k-${kind}`);
    const [sign, name] = MARKS[kind] || ['•', ''];
    const mark = el('span', 'mark', `${sign}\uFE0E`);
    mark.setAttribute('role', 'img');
    mark.setAttribute('aria-label', name);
    mark.title = name;
    const body = el('div', 'body');
    body.append(...what);
    li.append(mark, body, when(at));
    return li;
}

/** What has been opened in Recent, so a redraw (every message) leaves it open. */
const opened = new Set();

/** fold is a line that opens to show more. */
function fold(key, summary, ...more) {
    const d = el('details', 'fold');
    d.open = opened.has(key);
    d.addEventListener('toggle', () => {
        if (d.open) opened.add(key); else opened.delete(key);
        markMore();
    });
    d.append(nums(el('summary'), summary), ...more);
    return d;
}

/** attackText is what one attack did: "280 HP off 2 players · you blocked · slamm held on". */
function attackText(a, me) {
    return [a.hp && `${/%/.test(a.hp) ? a.hp : fmt(+a.hp)} HP off ${asYou(a.off, me)}`, a.blocked && `${asYou(a.blocked, me)} blocked`, a.held && `${asYou(a.held, me)} held on`]
        .filter(Boolean).join(' · ');
}

/** eventRow draws a boss event, or a boss's attacks so far in one line. */
function eventRow(run, me) {
    const e = run[0], l = eventLine(e, me);
    const boss = l.boss ? bossName(l.boss) : '';
    let li;
    if (e.kind === 'attack' && l.attack) {
        const one = run.length === 1;
        const bits = [];
        if (one) bits.push(nums(el('div', 'sub'), attackText(l.attack, me)));
        else {
            const each = run.map((x) => {
                const a = attackParts(x);
                const d = nums(el('div', 'ev-one'), a ? `At ${a.at}%: ${attackText(a, me)}` : x.short || x.text);
                if (eventLine(x, me).mine) d.classList.add('hurt');
                return d;
            });
            bits.push(fold(`attack:${l.boss}`, `Last: ${attackText(l.attack, me)}`, ...each));
        }
        li = row('attack', e.at, boss || 'The boss', nums(el('span'), one ? ` hit back at ${l.attack.at}%` : ` hit back ${run.length} times`), ...bits);
    } else if ((e.kind === 'revive' || e.kind === 'sphere') && e.short) {
        li = row(e.kind, e.at, cap(asYou(e.short.replace(/^\P{L}+/u, ''), me)));
    } else {
        li = row(e.kind, e.at, boss, l.boss ? l.rest : cap(l.rest.trim()));
        if (l.said) $('.body', li).append(el('div', 'said', `“${l.said}”`));
    }
    if (run.some((x) => eventLine(x, me).mine)) li.classList.add('hurt');
    return li;
}

/** notableDrops lists the drops worth telling everyone about, or nothing. */
function notableDrops(drops, withNames, me) {
    const notable = drops.filter((d) => d.notable);
    if (!notable.length) return [];
    const box = el('div', 'drops');
    notable.forEach((d, i) => {
        if (i) box.append(' · ');
        if (withNames) box.append(`${d.name === me?.name ? 'You' : d.name}: `);
        box.append(el('span', `drop-name r${d.rarity}`, d.item));
    });
    return [box];
}

/** raidRow is the end of a raid boss: how it ended, who finished it, awards. */
function raidRow(k, me) {
    const pct = `${Math.floor((k.done || 0) * 100)}%`;
    const how = k.outcome === 'escaped' ? ` got away (${pct} done)` : k.outcome === 'wounded' ? ` got away wounded (${pct} done)` : ' defeated';
    const what = [bossName(k.boss), nums(el('b'), how)];
    if (k.finisher) what.push(el('div', 'sub', `${k.finisher === me?.name ? 'You' : k.finisher} landed the last hit`));
    if (k.awards?.length) {
        const list = k.awards.map((a) => {
            const one = el('div', 'aw');
            one.append(award(a.award), ` ${a.name === me?.name ? 'you' : a.name}`);
            return one;
        });
        const won = k.awards.filter((a) => a.name === me?.name).map((a) => a.award);
        what.push(fold(`awards:${k.id}`, won.length ? `You won ${won.join(', ')}` : `${k.awards.length} award${k.awards.length === 1 ? '' : 's'}`, ...list));
    }
    return row('raid', k.at, ...what, ...notableDrops(k.drops, true, me));
}

/** ladderRow is one player's own bosses since the last raid boss, newest named. */
function ladderRow(run, me) {
    const k = run[0], mine = k.user === me?.name;
    const what = [mine ? el('b', '', 'You') : k.user];
    if (run.length > 1) what.push(nums(el('span'), ` beat ${run.length} bosses, up to `));
    else what.push(' beat ');
    what.push(bossName(k.boss), nums(el('span', 'sub'), ` (${fmt(k.boss_idx + 1)})`));
    return row('ladder', k.at, ...what, ...notableDrops(run.flatMap((x) => x.drops), false, me));
}

const NEWS_ROWS = 30;

/** drawNews merges boss events and kills into one list, newest first. */
function drawNews(st) {
    // Each list holds only so many: stop where the shorter one runs out, so
    // there's never a stretch with kills but no attacks or the other way round.
    const from = Math.max(...[[st.events, 30], [st.kills, 60]].map(([l, n]) => (l.length >= n ? l[l.length - 1].at : 0)));
    const all = [...st.kills.map((k) => ({ k, at: k.at })), ...st.events.map((e) => ({ e, at: e.at }))]
        .filter((x) => x.at >= from).sort((a, b) => b.at - a.at);
    // Within one raid fight, a boss's attacks are one line and so are each
    // player's own kills; a raid boss's end starts afresh.
    const rows = [];
    let open = new Map();
    for (const x of all) {
        if (x.k?.kind === 'raid') open = new Map();
        const key = x.k?.kind === 'ladder' ? `ladder:${x.k.user}` : x.e?.kind === 'attack' ? 'attack' : '';
        if (key && open.has(key)) {
            open.get(key).run.push(x.k || x.e);
            continue;
        }
        const r = { kind: x.k?.kind || 'event', run: [x.k || x.e] };
        if (key) open.set(key, r);
        rows.push(r);
    }
    const draw = { raid: (r) => raidRow(r.run[0], st.me), ladder: (r) => ladderRow(r.run, st.me), event: (r) => eventRow(r.run, st.me) };
    const out = rows.slice(0, NEWS_ROWS).map((r) => draw[r.kind](r));
    $('#news').replaceChildren(...(out.length ? out : [el('li', 'empty', 'Nothing yet: boss attacks and kills show up here.')]));
}

/** drawChat is the last hits by player: what they did, the most recently active first. */
function drawChat(st) {
    const hits = $('#hits');
    $('#hits-note').hidden = !st.hits.length;
    if (!st.hits.length) {
        hits.replaceChildren(el('li', 'empty', `No hits yet. Say something in ${st.channel}.`));
        return;
    }
    nums($('#hits-note'), `The last ${st.hits.length} hits, added up by player`);
    const byUser = new Map();
    for (const h of st.hits) { // newest first
        let g = byUser.get(h.user);
        if (!g) byUser.set(h.user, g = { id: h.user, name: h.name, raid: 0, own: 0, n: {}, special: {}, crits: 0, vorpal: 0, found: [], at: h.at });
        for (const sp of h.special || []) g.special[sp] = (g.special[sp] || 0) + 1;
        g.raid += h.raid;
        g.own += h.ladder;
        g.n[h.kind] = (g.n[h.kind] || 0) + 1;
        if (h.crit) g.crits++;
        if (h.vorpal) g.vorpal++;
        if (h.found) g.found.push(h.found);
    }
    hits.replaceChildren(...[...byUser.values()].slice(0, 12).map((g) => {
        const li = el('li', 'chat');
        const name = el('span', 'cname', g.id === st.me?.id ? 'You' : g.name);
        if (g.id === st.me?.id) name.classList.add('me');
        const dmg = nums(el('span', 'raid'), `${short(g.raid)} raid`);
        dmg.title = `${fmt(g.raid)} on the raid boss, ${fmt(g.own)} on their own bosses`;
        if (!g.raid) dmg.classList.add('none');
        // What the hits were, then what went off, each apart from the next.
        const bits = [];
        const bit = (cls, text) => bits.push(nums(el('span', cls), text));
        const times = (n, what) => (n > 1 ? `${n}× ${what}` : what);
        if (g.n.hit) bit('', `${g.n.hit} message${g.n.hit === 1 ? '' : 's'}`);
        if (g.n.voice) bit('', `${g.n.voice} min in voice`);
        if (g.n.poison) bit('poison-tag', `${g.n.poison} poison`);
        if (g.n.thorns) bit('special-tag', times(g.n.thorns, 'thorns'));
        if (g.crits) bit('crit-tag', `${g.crits} crit${g.crits === 1 ? '' : 's'}`);
        if (g.vorpal) bit('vorpal-tag', times(g.vorpal, 'vorpal'));
        for (const [sp, n] of Object.entries(g.special)) {
            if (sp !== 'overheat') bit('special-tag', times(n, SPECIAL[sp] || sp));
        }
        if (g.special.overheat) bit('hot-tag', 'overheated');
        const what = el('span', 'what');
        bits.forEach((b, i) => what.append(i ? ' · ' : '', b));
        if (g.found.length) what.append(el('span', 'found', `Found ${g.found.join(', ')}`));
        li.append(name, dmg, what, when(g.at));
        return li;
    }));
}

const FEED_TAB_KEY = 'slop:feed-tab';
const STEP = 100; // entries a page
let line = null;  // the player's timeline, as last fetched
let want = STEP;  // how many entries to ask for
let asked = '';   // what it was last fetched for (see drawYou)

/** drawTabs shows News, Chat or You (logged in only), as last picked, and says which. */
function drawTabs(st) {
    const tabs = $('#feed-tabs');
    if (!tabs.dataset.ready) {
        tabs.dataset.ready = '1';
        for (const b of tabs.children) {
            b.addEventListener('click', () => {
                localStorage.setItem(FEED_TAB_KEY, b.dataset.feed);
                $('.feed-body').scrollTop = 0;
                drawFeed(state);
                markMore();
            });
        }
        $('#timeline-more').addEventListener('click', () => {
            want += STEP;
            drawYou(state);
        });
    }
    let tab = localStorage.getItem(FEED_TAB_KEY);
    if (!['news', 'chat', 'you'].includes(tab) || (tab === 'you' && !st.me)) tab = 'news';
    for (const b of tabs.children) {
        const on = b.dataset.feed === tab;
        if (b.dataset.feed === 'you') b.hidden = !st.me;
        b.classList.toggle('on', on);
        b.setAttribute('aria-selected', String(on));
        $(`#feed-${b.dataset.feed}`).hidden = !on;
    }
    return tab;
}

/** drawYou draws the timeline, and fetches it again if something of yours may have changed. */
async function drawYou(st) {
    const me = st.me;
    if (line?.id !== me.id) line = null;
    drawTimeline(me);
    const key = JSON.stringify([me.id, want, st.hits.find((h) => h.user === me.id)?.id, st.events[0]?.id,
        st.kills[0]?.id, st.exchange_news?.[0]?.id, me.items.map((i) => i.id)]);
    if (key === asked) return;
    asked = key;
    try {
        const r = await fetch(`/api/timeline?n=${want}`, { cache: 'no-store' });
        if (!r.ok) throw new Error(r.status);
        const got = await r.json();
        if (asked !== key) return; // a newer fetch is on its way
        line = { id: me.id, ...got };
        drawTimeline(me);
        markMore();
    } catch {
        if (asked === key) asked = ''; // try again at the next redraw
    }
}

function drawTimeline(me) {
    const ul = $('#timeline');
    // Finds one after another share a line: they're frequent and one item each.
    const entries = [];
    for (const e of line?.entries || []) {
        const last = entries[entries.length - 1];
        if (FINDS.has(e.source) && !e.kill && last?.finds) last.drops.push(...e.drops);
        else entries.push(FINDS.has(e.source) && !e.kill ? { ...e, finds: true, drops: [...e.drops] } : e);
    }
    const rows = entries.map((e) => timelineRow(e, me));
    ul.replaceChildren(...(rows.length ? rows : [el('li', 'empty', line ? 'Nothing yet. Say something in the channel.' : 'Loading…')]));
    $('#timeline-more').hidden = !line?.more;
}

/** FINDS are drops from chatting; SOURCES heads a few others; the rest are "From <source>". */
const FINDS = new Set(['a lucky find', 'a surge of energy']);
const SOURCES = { 'the shop': 'Bought from the shop' };

/** timelineRow draws one entry of the You tab. */
function timelineRow(e, me) {
    const k = e.kill, h = e.hour;
    if (h) {
        // Raid damage, an hour at a time, in the reader's own time: a heading
        // over what else happened in that hour.
        const li = el('li', 'tl-hour');
        const hm = (t) => new Date(t * 1000).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' });
        const now = Date.now() / 1000 < h.from + 3600;
        const today = new Date(h.from * 1000).toDateString() === new Date().toDateString();
        const day = today ? '' : `${new Date(h.from * 1000).toLocaleDateString('en-GB', { weekday: 'short' })} `;
        const bits = [];
        if (h.msgs) bits.push(`${fmt(h.msgs)} message${h.msgs === 1 ? '' : 's'}`);
        if (h.crits) bits.push(`${fmt(h.crits)} crit${h.crits === 1 ? '' : 's'}`);
        li.append(nums(el('span', 'hr'), now ? 'This hour' : `${day}${hm(h.from)}–${hm(h.from + 3600)}`),
            nums(el('b'), `${short(h.raid)} raid damage`), nums(el('span', 'sub'), bits.join(' · ')));
        return li;
    }
    const li = el('li');
    const what = el('div', 'body');
    if (e.event) {
        what.append(cap(asYou(e.event.text.replace(/^\P{L}+/u, ''), me)));
    } else if (k?.kind === 'raid') {
        what.append('Raid loot from ', bossName(k.boss));
    } else if (k) {
        what.append('Beat ', bossName(k.boss), nums(el('span', 'sub'), ` (${fmt(k.num)})`));
    } else if (!e.finds) {
        what.append(SOURCES[e.source] || `From ${e.source.replace(/^a (?=[AEIOU])/, 'an ')}`);
    }
    if (e.drops?.length) {
        const drops = el(e.finds ? 'span' : 'div', 'drops');
        if (e.finds) what.append('Found ');
        e.drops.forEach((d, i) => {
            if (i) drops.append(' · ');
            const gear = d.kind === 'weapon' || d.kind === 'pet';
            drops.append(el('span', gear ? `drop-name r${d.rarity}` : 'drop-thing', `${d.n > 1 ? `${d.n}× ` : ''}${d.item}`));
        });
        what.append(drops);
    }
    li.append(what, when(e.at));
    return li;
}

/** drawFeed draws Recent: only the tab that's open. */
export function drawFeed(st) {
    const tab = drawTabs(st);
    if (tab === 'you') drawYou(st);
    else if (tab === 'chat') drawChat(st);
    else drawNews(st);
}
