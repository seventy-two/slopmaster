/** The Help and Changes views, and switching between them and the game. */
import { $, el, fmt, nums } from './util.js';
import { state } from './state.js';
import { TAB_OF, drawHud, setPhoneTab } from './page.js';
import { loadSeason } from './season.js';
import { hideGrid, loadGrid } from './grid.js';

// The help page (#help, #help-<section>) replaces the game; the link in the
// top-right corner goes there and back. The help is fetched once, the first
// time it's opened.
let helpLoaded = false;

async function loadHelp() {
    helpLoaded = true;
    try {
        const r = await fetch('/api/help', { cache: 'no-store' });
        renderHelp(await r.json());
    } catch {
        helpLoaded = false;
        $('#help-body').replaceChildren(el('p', 'card', "Couldn't load the help. Try again in a moment."));
    }
}

function renderHelp(sections) {
    const toc = $('#help-toc');
    const body = $('#help-body');
    toc.replaceChildren();
    body.replaceChildren();
    for (const s of sections) {
        const a = el('a', '', s.title);
        a.href = `#help-${s.id}`;
        const li = el('li');
        li.append(a);
        toc.append(li);

        const card = el('section', 'card help-section');
        card.id = `help-${s.id}`;
        const head = el('div', 'card-head');
        head.append(el('h2', '', s.title));
        card.append(head);
        for (const b of s.blocks) card.append(helpBlock(b));
        // Bosses: where the reader is, from their own state.
        const me = state?.me;
        if (s.id === 'bosses' && me?.ladder_hp) {
            const n = me.boss.idx + 1;
            card.append(el('p', 'help-you', `You're on boss ${n}: ${fmt(me.ladder_hp)} HP before any variant. Boss ${n + 10}: ${fmt(me.ladder10_hp)} HP.`));
        }
        body.append(card);
    }
    showTab();
}

/** A help table cell that is just a number, a percentage, a range or a multiplier. */
const NUM_CELL = /^[−–\-+×x<~]?\d[\d,.]*\s?[%×]?$|^\d+[–-]\d+$|^—$/;

/** markScrolling gives help tables wider than their card a shadow on the right edge. */
export function markScrolling() {
    for (const w of document.querySelectorAll('.help-table-wrap')) w.classList.toggle('scrolls', w.scrollWidth > w.clientWidth + 1);
}
addEventListener('resize', markScrolling);

function helpBlock(b) {
    if (b.kind === 'list') {
        const ul = el('ul', 'help-list');
        // "Term: what it means" puts the term in bold.
        for (const i of b.items) {
            const m = i.match(/^([^:]{2,24}): (.*)$/s);
            const li = el('li', '', m ? null : i);
            if (m) li.append(el('strong', '', m[1]), `: ${m[2]}`);
            ul.append(li);
        }
        return ul;
    }
    if (b.kind === 'table') {
        const wrap = el('div', 'help-table-wrap');
        const t = el('table', 'help-table');
        const hr = el('tr');
        for (const c of b.cols) hr.append(el('th', '', c));
        const thead = el('thead');
        thead.append(hr);
        const tbody = el('tbody');
        b.rows.forEach((row, i) => {
            const tr = el('tr');
            row.forEach((cell, j) => {
                // Long text wraps; numbers and names stay on one line.
                const td = el('td', cell.length > 28 ? 'wrap' : NUM_CELL.test(cell) ? 'num' : '', cell);
                if (j === 0 && b.colors?.[i]) td.style.color = b.colors[i];
                tr.append(td);
            });
            tbody.append(tr);
        });
        t.append(thead, tbody);
        wrap.append(t);
        return wrap;
    }
    return el('p', '', b.text);
}

/** The page showing: the game, the Season tab (U14) or Help. */
export function view() {
    if (location.hash.startsWith('#help')) return 'help';
    if (location.hash.startsWith('#season')) return 'season';
    if (location.hash.startsWith('#grid')) return 'grid';
    if (location.hash.startsWith('#changes')) return 'changes';
    return 'game';
}

export function showTab() {
    const v = view();
    // A link to part of the game (#shop, #bag-title...) opens its tab on a phone.
    const part = v === 'game' && TAB_OF[location.hash.slice(1)];
    if (part) {
        setPhoneTab(part, false);
        document.getElementById(location.hash.slice(1))?.scrollIntoView();
    }
    $('.layout').hidden = v !== 'game';
    $('#help').hidden = v !== 'help';
    $('#season').hidden = v !== 'season';
    $('#changes').hidden = v !== 'changes';
    $('#grid').hidden = v !== 'grid';
    document.querySelectorAll('.views [data-view]').forEach((a) => {
        if (a.dataset.view === v) a.setAttribute('aria-current', 'page');
        else a.removeAttribute('aria-current');
    });
    document.body.dataset.view = v;
    if (state) drawHud(state, null);
    if (v === 'season') loadSeason();
    if (v === 'grid') loadGrid();
    else hideGrid();
    if (v === 'changes') loadChanges();
    if (v !== 'help') return;
    if (!helpLoaded) {
        loadHelp();
        return;
    }
    markScrolling();
    const target = location.hash.length > 5 ? document.getElementById(location.hash.slice(1)) : null;
    if (target) target.scrollIntoView();
}

/** loadChanges fills the Changes view (the changelog), newest first. */
async function loadChanges() {
    const body = $('#changes-body');
    try {
        const r = await fetch('/api/changes', { cache: 'no-store' });
        if (!r.ok) throw new Error(r.status);
        body.replaceChildren();
        for (const e of await r.json()) {
            const sec = el('section', 'change');
            const when = new Date(`${e.date}T12:00:00Z`).toLocaleDateString('en-GB', { day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC' });
            const h = el('h3', 'change-head');
            h.append(el('span', '', e.title), nums(el('span', 'tag'), when));
            const ul = el('ul', 'help-list');
            for (const i of e.items) ul.append(el('li', '', i));
            sec.append(h, ul);
            body.append(sec);
        }
    } catch {
        body.replaceChildren(el('p', '', "Couldn't load the changes. Try again in a moment."));
    }
}
