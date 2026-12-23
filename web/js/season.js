/** The Season tab (U14) and the bestiary (U8): the season's numbers and its cast. */
import { animate } from './bossanim.js';
import { $, ago, el, fmt, nums, short } from './util.js';
import { state } from './state.js';
import { award, tip } from './tips.js';
import { CROWN, backdrop, setScene } from './bosses.js';
import { markScrolling } from './help.js';
import { render } from './app.js';

/* ---- The Season tab (U14) and the bestiary (U8) ---- */

/** The season's cast as the viewer knows them (/api/cast), by name and id. */
export let cast = [];
export async function loadCast() {
    try {
        const r = await fetch('/api/cast', { cache: 'no-store' });
        if (r.ok) cast = await r.json();
    } catch {
        // the page works without it: no colours in Recent, no cast strip
    }
    if (state) render(state);
}

/** castOf finds a cast member by id, or by a boss's shown name (variant prefix and all). */
export function castOf(idOrName) {
    return cast.find((c) => c.id === idOrName)
        || cast.filter((c) => idOrName?.endsWith(c.name)).sort((a, b) => b.name.length - a.name.length)[0];
}

export async function loadSeason() {
    try {
        const r = await fetch('/api/season', { cache: 'no-store' });
        if (!r.ok) throw new Error(r.status);
        renderSeason(await r.json());
    } catch {
        $('#season-sum').textContent = "Couldn't load the season. Try again in a moment.";
    }
}

function renderSeason(sv) {
    $('#season-title').textContent = `Season ${sv.season}`;
    const day = sv.started ? Math.floor((Date.now() / 1000 - sv.started) / 86400) + 1 : 0;
    nums($('#season-tag'), day ? `Day ${day}` : '');
    const sum = $('#season-sum');
    sum.replaceChildren();
    const b = (n) => el('b', '', n);
    if (sv.raid_kills) sum.append(b(fmt(sv.raid_kills)), ` raid boss${sv.raid_kills === 1 ? '' : 'es'} fought; the biggest had `, b(short(sv.biggest)), ' hit points. That\'s the server\'s score. ');
    else sum.append('No raid boss fought yet. ');
    sum.append('The wall is at boss ', b(fmt(sv.wall)), '.');

    drawBestiary(sv.cast);

    const board = $('#board');
    board.replaceChildren();
    const head = el('tr');
    for (const c of ['Player', 'Ladder boss', 'Raids', 'Level']) head.append(el('th', '', c));
    const thead = el('thead');
    thead.append(head);
    const tbody = el('tbody');
    for (const r of sv.board) {
        const tr = el('tr');
        tr.append(el('td', r.me ? 'me' : '', r.name), el('td', 'num', fmt(r.ladder)), el('td', 'num', fmt(r.raid_kills)), el('td', 'num', fmt(r.level)));
        tbody.append(tr);
    }
    board.append(thead, tbody);
    $('#board-card').hidden = !sv.board.length;

    drawVorpals(sv);

    const led = $('#ledger');
    led.replaceChildren();
    const l = sv.ledger;
    $('#ledger-card').hidden = !l;
    if (l) {
        led.className = 'ledger';
        for (const [key, label] of [['raid', 'Raid damage'], ['ladder', 'Your own bosses']]) {
            const all = l.sources.reduce((a, x) => a + x[key], 0);
            if (!all) continue;
            led.append(el('h3', '', label));
            for (const x of [...l.sources].sort((p, q) => q[key] - p[key])) {
                if (!x[key]) continue;
                const row = el('div', 'ledger-row');
                const bar = el('div', `lbar ${key}`);
                const fill = el('i');
                fill.style.width = `${(100 * x[key]) / all}%`;
                bar.append(fill);
                const pct = el('span', 'pct', `${Math.round((100 * x[key]) / all)}%`);
                pct.title = fmt(x[key]);
                row.append(el('span', '', x.name), bar, pct);
                led.append(row);
            }
        }
        const note = el('p', 'ledger-note');
        nums(note, `${sv.season === 3 ? 'Until 22 December 2026, Thunderclap was counted with Vorpal. ' : ''}Messages counted: ${fmt(l.msgs)}. Artefacts used: ${fmt(l.artefacts)}. Slopcoin earned: ${fmt(l.coins_earned)}; spent: ${fmt(l.coins_spent)}. Melted in the pot: ${fmt(l.forge)}.`
            + (l.bought.length ? ` Most bought: ${l.bought.slice(0, 5).map((x) => `${x.name} ×${fmt(x.n)}`).join(', ')}.` : ''));
        led.append(note);
    }

    const aw = $('#awards');
    aw.replaceChildren();
    $('#awards-card').hidden = !sv.awards.length;
    for (const k of sv.awards) {
        const li = el('li');
        const what = el('span', '');
        what.append(bossName(k.boss));
        const list = el('div', 'awards');
        for (const a of k.awards) {
            const one = el('span', 'aw');
            one.append(award(a.award), ` ${a.name}`);
            if (list.childNodes.length) list.append(' · ');
            list.append(one);
        }
        what.append(list);
        li.append(what, el('span', 'n', ago(k.at)));
        aw.append(li);
    }

    const past = $('#past');
    past.replaceChildren();
    $('#past-card').hidden = !sv.past.length;
    for (const ps of sv.past) {
        past.append(nums(el('p', 'past-season'), `Season ${ps.season} ended on ${new Date(ps.ended * 1000).toLocaleDateString('en-GB', { day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC' })}: ${fmt(ps.raids)} raid bosses fought, the biggest ${short(ps.biggest)} hit points.`));
        const wrap = el('div', 'help-table-wrap');
        const t = el('table', 'help-table');
        const hr = el('tr');
        for (const c of ['Player', 'Ladder boss', 'Level', 'Raid damage', 'Raids', 'Weapon']) hr.append(el('th', '', c));
        const th = el('thead');
        th.append(hr);
        const tb = el('tbody');
        for (const r of ps.rows) {
            const tr = el('tr');
            tr.append(el('td', '', r.name), el('td', 'num', fmt(r.boss)), el('td', 'num', fmt(r.level)), el('td', 'num', short(r.dealt)), el('td', 'num', fmt(r.raid_kills)), el('td', '', r.weapon));
            tb.append(tr);
        }
        t.append(th, tb);
        wrap.append(t);
        past.append(wrap);
    }
    markScrolling();
}

/** drawVorpals shows how often Vorpal and Mega Vorpal were rolled for and hit, and the longest dry streaks. */
function drawVorpals(sv) {
    const box = $('#vorpals');
    box.replaceChildren();
    for (const [label, rows] of [['Vorpal', sv.vorpals.vorpal], ['Mega Vorpal', sv.vorpals.mega]]) {
        if (!rows.length) continue;
        const part = el('div', 'vorpal-part');
        const sum = (key) => rows.reduce((n, r) => n + r[key], 0);
        const rolls = sum('rolls'), hits = sum('hits');
        const driest = rows.reduce((a, r) => (r.best > a.best ? r : a));
        const rate = (r, h) => (h ? `1 in ${fmt(Math.round(r / h))}` : '–');
        const stats = el('dl', 'vorpal-stats');
        for (const [name, value, sub] of [['Rolls', fmt(rolls), ''], ['Hits', fmt(hits), hits ? rate(rolls, hits) : 'none yet'], ['Longest dry', fmt(driest.best), driest.best ? driest.name : '']]) {
            const d = el('div');
            d.append(el('dt', '', name), el('dd', '', value), el('dd', 'sub', sub));
            stats.append(d);
        }
        const table = el('table', 'help-table');
        const head = el('tr');
        for (const c of ['Player', 'Rolls', 'Hits', 'Rate', 'Longest dry']) head.append(el('th', '', c));
        const thead = el('thead');
        thead.append(head);
        const tbody = el('tbody');
        for (const r of rows) {
            const tr = el('tr');
            const best = el('td', 'num', fmt(r.best));
            if (r.best && r.best === r.dry) best.append(el('span', 'now', ' now'));
            tr.append(el('td', r.me ? 'me' : '', r.name), el('td', 'num', fmt(r.rolls)), el('td', 'num', fmt(r.hits)), el('td', 'num', rate(r.rolls, r.hits)), best);
            tbody.append(tr);
        }
        table.append(thead, tbody);
        const wrap = el('div', 'help-table-wrap');
        wrap.append(table);
        part.append(el('h3', '', label), stats, wrap);
        box.append(part);
    }
    $('#vorpal-card').hidden = !box.children.length;
    // Season 3 was two days old when counting started.
    nums($('#vorpal-note'), `A roll is a message sent with it slotted (or with Vorpal Edge running). A Vorpal from an echo counts as a hit, but echoes aren't counted as rolls.${sv.season === 3 ? ' Rolls and hits are counted from 22 December 2026.' : ''}`);
}

/** drawCastStrip lines up this season's bosses for How to play: the ones met lit, the rest silhouettes. */
export function drawCastStrip() {
    const ul = $('#cast-strip');
    const key = cast.map((c) => `${c.id}${c.met ? 1 : 0}`).join();
    if (ul.dataset.key === key) return;
    ul.dataset.key = key;
    ul.replaceChildren();
    for (const c of cast) {
        const li = el('li', c.met ? '' : 'unmet');
        if (c.colour) li.style.setProperty('--sig', c.colour);
        if (c.sprite) {
            const img = el('img');
            img.src = c.sprite;
            img.alt = c.met ? c.name : 'A boss nobody has met yet';
            li.append(img);
        }
        if (c.met) tip(li, `${c.title ? `${c.title}: ` : ''}${c.name}`);
        ul.append(li);
    }
}

/** bossName is a boss's name in her colour (from the cast), for Recent and the Season tab. */
export function bossName(name) {
    const c = castOf(name);
    const e = el('span', 'bname', name);
    if (c?.colour) e.style.setProperty('--sig', c.colour);
    return e;
}

/** drawBestiary fills the Bosses card: one card a boss, unmet ones as silhouettes. */
function drawBestiary(list) {
    const ul = $('#best');
    ul.replaceChildren();
    const met = list.filter((c) => c.met).length;
    nums($('#bestiary-tag'), `${met} of ${list.length} met`);
    for (const c of list) {
        const li = el('li');
        const b = el('button', `bc${c.met ? '' : ' unmet'}`);
        b.type = 'button';
        if (c.colour) b.style.setProperty('--sig', c.colour);
        if (c.sprite) {
            const img = el('img');
            img.src = c.sprite;
            img.alt = '';
            b.append(img);
        }
        if (c.met) {
            b.append(el('div', 'e', c.title || ''), el('div', 'n', c.name));
            const k = el('div', 'k');
            nums(k, [c.kills ? `Killed ${fmt(c.kills)}×` : state?.me ? 'Not killed yet' : '', ...(c.seen || []).filter(Boolean).map((v) => `${v[0].toUpperCase()}${v.slice(1)} seen`)].filter(Boolean).join(' · '));
            b.append(k);
            b.setAttribute('aria-label', `${c.title ? `${c.title}, ` : ''}${c.name}`);
        } else {
            b.append(el('div', 'e', '???'), el('div', 'n', 'Not met yet'));
            if (c.next) b.append(nums(el('div', 'k'), `Boss ${fmt(c.next)} on your ladder`));
            b.setAttribute('aria-label', 'A boss not met yet');
        }
        b.addEventListener('click', () => bossDialog(c));
        li.append(b);
        ul.append(li);
    }
}

/** frame is a boss portrait in her frame, as on the boss cards. */
function frame(src, variant, rank, sig) {
    const f = el('div', `sprite${variant ? ` v-${variant}` : ''}`);
    if (sig) f.style.setProperty('--sig', sig);
    if (rank) f.dataset.rank = rank;
    if (src) f.innerHTML = `<img class="boss-art" src="${src}" alt="" width="128" height="128">`;
    if (variant === 'mega') f.insertAdjacentHTML('beforeend', CROWN);
    return f;
}

/** bossDialog shows a met boss's lore and the variants seen; an unmet one says where she is. */
function bossDialog(c) {
    const d = $('#boss-dialog');
    d.replaceChildren();
    d.style.setProperty('--sig', c.colour || 'var(--accent)');
    const top = el('div', 'bd-top');
    const pic = frame(c.sprite, '', '', c.colour);
    if (c.met) setScene(pic, c.scene);
    if (!c.met) pic.querySelector('img')?.style.setProperty('filter', 'brightness(0)');
    const text = el('div', '');
    text.append(el('div', 'np-title', c.met ? c.title || '' : '???'), el('div', 'boss-name', c.met ? c.name : 'Not met yet'));
    if (c.met && c.blurb) text.append(el('div', 'blurb', c.blurb));
    if (c.met) text.append(nums(el('div', 'blurb'), c.kills ? `You've killed her ${fmt(c.kills)}×.` : state?.me ? "You haven't killed her yet." : ''));
    top.append(pic, text);
    d.append(top);
    if (c.met) {
        if (c.history) d.append(el('p', 'lore', c.history));
        const seen = (c.seen || []).filter(Boolean);
        if (seen.length) {
            d.append(el('h3', '', 'Variants seen'));
            const row = el('div', 'vrow');
            for (const v of seen) {
                const art = c.art?.[v];
                const f = frame(art || c.sprite, v, v, c.colour);
                if (art) f.classList.add('own-art');
                const bg = backdrop(v, [...c.name].reduce((n, l) => n + l.charCodeAt(0), 0) + row.children.length); // a mix of them across the cast
                if (bg) f.classList.add(bg.trim());
                row.append(f);
            }
            d.append(row);
        }
    } else {
        d.append(el('p', 'lore', c.next ? `You'll meet her at boss ${fmt(c.next)} on your ladder.` : 'Nobody has met her yet.'));
    }
    const close = el('button', 'quiet', 'Close');
    close.addEventListener('click', () => d.close());
    d.append(close);
    d.showModal();
    if (c.met) animate(pic, c.anim);
}
