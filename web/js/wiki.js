/**
 * The Wiki tab (23 Dec 2026, the user's ask): pages about the game that any
 * logged-in player can change. #wiki is the front page, #wiki/<slug> a page,
 * #wiki/<slug>/<heading> a part of it, and #wiki/<slug>/~edit and ~history
 * the editor and the old versions. #wiki/~new starts a page.
 *
 * It draws only when you go somewhere in it, never when the game updates, so
 * nothing moves while you read or write.
 */
import { $, ago, confirmTwice, el, nums } from './util.js';
import { icon } from './items.js';
import { hideTip } from './tips.js';
import { wikiText } from './wikitext.js';

let wiki = null;      // what /api/wiki last said
let pages = new Map();
let fetched = 0;
let shown = '';       // the address drawn, without the part of the page
const FRESH_MS = 60000;

const main = () => $('#wiki-page');
const go = (path) => {
    if (location.hash === `#wiki${path}`) openWiki();
    else location.hash = `#wiki${path}`;
};
const to = (slug, rest = '') => `#wiki/${encodeURIComponent(slug)}${rest}`;
const draftKey = (slug) => `slop:wiki-draft:${slug || '~new'}`;

async function load(force) {
    if (!force && wiki && Date.now() - fetched < FRESH_MS) return;
    const r = await fetch('/api/wiki', { cache: 'no-store' });
    if (!r.ok) throw new Error(r.status);
    wiki = await r.json();
    pages = new Map(wiki.pages.filter((p) => !p.gone).map((p) => [p.slug, p]));
    fetched = Date.now();
    drawList();
}

async function post(path, body) {
    const r = await fetch(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
    const data = await r.json().catch(() => null);
    if (r.ok) return data;
    throw new Error(data?.message || (r.status === 401 ? 'You’ve been logged out. Ask Evelyn for a new link with /slop. Your writing is kept in this browser.' : 'That didn’t work. Try again in a moment.'));
}

function button(text, does, cls = '') {
    const b = el('button', cls, text);
    b.type = 'button';
    b.addEventListener('click', () => does(b));
    return b;
}
function link(href, text, cls = '') {
    const a = el('a', cls, text);
    a.href = href;
    return a;
}
const picture = (id, scale) => (id ? icon({ kind: 'kit', thing: id }, scale) : null);
const draw = (body) => wikiText(body, { bits: wiki.bits, pages });

let turn = 0;
/** openWiki draws whatever the address asks for. */
export async function openWiki() {
    const mine = ++turn;
    const [slug = '', part = ''] = location.hash.split('/').slice(1).map((s) => {
        try { return decodeURIComponent(s); } catch { return s; }
    });
    const doing = part.startsWith('~') ? part : '';
    const address = `${slug}/${doing}`;
    const moved = address !== shown;
    try {
        await load(false);
    } catch {
        if (mine === turn && !wiki) main().replaceChildren(el('p', '', 'Couldn’t load the wiki. Try again in a moment.'));
        if (!wiki) return;
    }
    if (mine !== turn) return;
    hideTip();
    // Going to another part of the page you're on only scrolls. The editor is left as it is.
    if (moved || !doing) {
        shown = address;
        unfold(false);
        if (slug === '~new') edit(null);
        else if (!slug) front();
        else if (doing === '~edit') edit(slug);
        else if (doing === '~history') history(slug);
        else read(slug);
        drawList();
    }
    const at = !doing && part && document.getElementById(`wk-${part}`);
    if (at) at.scrollIntoView();
    else if (moved) $('#wiki').scrollIntoView();
}

/* ---- The list of pages ---- */

const search = $('#wiki-search'), fold = $('#wiki-fold');
function unfold(on) {
    $('.wiki-index').classList.toggle('open', on);
    fold.setAttribute('aria-expanded', String(on));
}
fold.addEventListener('click', () => unfold(fold.getAttribute('aria-expanded') !== 'true'));
search.addEventListener('input', () => {
    if (wiki) drawList();
    unfold(true);
});
search.addEventListener('keydown', (ev) => {
    const first = $('#wiki-list a');
    if (ev.key === 'Enter' && search.value.trim() && first) first.click();
});

/** found says how well a page matches the words, best first: title, summary, then text; 0 if any word is missing. */
function found(p, words) {
    const title = p.title.toLowerCase(), all = `${title} ${p.summary} ${p.body}`.toLowerCase();
    if (!words.every((w) => all.includes(w))) return 0;
    return 1 + words.filter((w) => title.includes(w)).length * 4 + words.filter((w) => p.summary.toLowerCase().includes(w)).length;
}

/** snippet is where the text first says a word, without its formatting. */
function snippet(p, word) {
    const text = p.body.replace(/\{\{(item|icon|price) (\S+?)\}\}/g, (_, k, id) => (k === 'price' ? '' : wiki.bits.items[id]?.name || ''))
        .replace(/\{\{([^}]*)\}\}/g, (_, k) => wiki.bits.values[k] || '').replace(/\[\[([^\]|]*\|)?([^\]]*)\]\]/g, '$2').replace(/[#*`>|]+/g, ' ').replace(/\s+/g, ' ');
    const i = text.toLowerCase().indexOf(word);
    if (i < 0) return p.summary;
    const from = i > 30 ? text.indexOf(' ', i - 30) + 1 : 0, to = text.indexOf(' ', i + 60);
    return `${from ? '…' : ''}${text.slice(Math.min(from, i), to < 0 ? undefined : to)}${to < 0 ? '' : '…'}`;
}

function drawList() {
    const box = $('#wiki-list'), words = search.value.toLowerCase().split(/\s+/).filter(Boolean);
    box.replaceChildren();
    const here = shown.split('/')[0];
    const line = (p, sub) => {
        const li = el('li'), a = link(to(p.slug), p.title);
        if (p.slug === here) a.setAttribute('aria-current', 'page');
        li.append(a);
        if (sub) li.append(el('span', 'wk-sub', sub));
        return li;
    };
    if (words.length) {
        const hits = [...pages.values()].map((p) => [found(p, words), p]).filter(([n]) => n).sort((a, b) => b[0] - a[0]);
        const ul = el('ul', 'wk-hits');
        for (const [, p] of hits) ul.append(line(p, snippet(p, words[0])));
        box.append(hits.length ? ul : el('p', 'wk-sub', 'Nothing found. If you know the answer, why not write it?'));
        return;
    }
    for (const g of wiki.groups) {
        const of = [...pages.values()].filter((p) => p.group === g);
        if (!of.length) continue;
        const ul = el('ul');
        ul.append(...of.map((p) => line(p)));
        box.append(el('h3', '', g), ul);
    }
    if (wiki.can_edit) box.append(link('#wiki/~new', 'New page', 'wk-new'));
}

/* ---- Reading ---- */

function front() {
    const box = main();
    box.replaceChildren();
    const head = el('div', 'wk-title');
    const words = el('div');
    words.append(el('h1', '', 'The Slopmaster Wiki'), el('p', 'wk-sum', 'How the game really works, with tips and the sums behind them. Written with the players, so if something’s missing, add it.'));
    head.append(words);
    box.append(head);
    for (const g of wiki.groups) {
        const of = [...pages.values()].filter((p) => p.group === g);
        if (!of.length && !(wiki.can_edit && g === wiki.groups.at(-1))) continue;
        const grid = el('div', 'wk-front');
        for (const p of of) {
            const a = link(to(p.slug), '');
            const pic = picture(p.icon, 1.25), t = el('span', 'wk-words');
            t.append(el('b', '', p.title), el('span', '', p.summary));
            a.append(...(pic ? [pic] : []), t);
            grid.append(a);
        }
        if (g === wiki.groups.at(-1) && wiki.can_edit) {
            const a = link('#wiki/~new', '', 'wk-add'), t = el('span', 'wk-words');
            t.append(el('b', '', '+ Write a page'), el('span', '', 'A build you like, a trick you’ve found, anything.'));
            a.append(t);
            grid.append(a);
        }
        box.append(el('h2', 'wk-group', g), grid);
    }
    if (wiki.recent.length) {
        const ul = el('ul', 'wk-edits');
        for (const e of wiki.recent.slice(0, 10)) ul.append(editLine(e, true));
        box.append(el('h2', 'wk-group', 'Recent changes'), ul);
    }
    if (!wiki.can_edit) box.append(el('p', 'wk-sub', 'To edit, log in: type /slop in Discord and Evelyn sends you a link.'));
}

/** editLine is a change: who, what and when. */
function editLine(e, named) {
    const li = el('li'), what = e.gone ? 'deleted' : e.new ? 'wrote' : 'changed';
    li.append(el('b', '', e.by || 'Somebody'), ` ${what} `, named ? link(to(e.slug, '/~history'), e.title) : 'it');
    if (e.note) li.append(el('span', 'wk-note', `“${e.note}”`));
    li.append(nums(el('span', 'wk-when'), ago(e.at)));
    return li;
}

function titleRow(p, title) {
    const head = el('div', 'wk-title'), pic = picture(p?.icon, 1.75), words = el('div');
    if (pic) head.append(pic);
    words.append(el('h1', '', title));
    head.append(words);
    return [head, words];
}

function read(slug) {
    const p = pages.get(slug), box = main();
    box.replaceChildren();
    if (!p) {
        const gone = wiki.pages.find((x) => x.slug === slug) || wiki.recent.find((x) => x.slug === slug);
        const [head] = titleRow(null, gone ? gone.title : 'No such page');
        const row = el('p', 'wk-tools');
        row.append(link('#wiki', 'All pages', 'wk-btn'));
        if (gone) row.append(link(to(slug, '/~history'), 'History', 'wk-btn'));
        if (wiki.can_edit) row.append(link('#wiki/~new', 'Write a page', 'wk-btn'));
        box.append(head, el('p', '', gone ? 'Somebody deleted this page. Its history can bring it back.' : 'Nobody has written this one yet.'), row);
        return;
    }
    const [head, words] = titleRow(p, p.title);
    if (p.summary) words.append(el('p', 'wk-sum', p.summary));
    const tools = el('div', 'wk-tools');
    if (wiki.can_edit) tools.append(link(to(slug, '/~edit'), 'Edit', 'wk-btn'));
    tools.append(link(to(slug, '/~history'), 'History', 'wk-btn'));
    head.append(tools);
    const { out, heads } = draw(p.body);
    const text = el('div', 'wk-text');
    text.append(...out);
    box.append(head);
    const big = heads.filter((h) => !h.small);
    if (big.length > 2) {
        const nav = el('nav', 'wk-toc');
        nav.setAttribute('aria-label', 'On this page');
        nav.append(el('b', '', 'On this page'), ...big.map((h) => link(to(slug, `/${h.id}`), h.text)));
        const cols = el('div', 'wk-cols');
        cols.append(nav, text);
        box.append(cols);
    } else box.append(text);
    // On to the next page, and who last had a hand in this one.
    const foot = el('div', 'wk-foot');
    const all = wiki.groups.flatMap((g) => [...pages.values()].filter((x) => x.group === g)), i = all.indexOf(p);
    foot.append(nums(el('span', 'wk-by'), p.version ? `Last changed by ${p.by || 'somebody'}, ${ago(p.at)}` : 'Came with the game'));
    if (all[i + 1]) foot.append(link(to(all[i + 1].slug), `Next: ${all[i + 1].title}`));
    box.append(foot);
    scrollShadows(box);
}

/** scrollShadows marks tables too wide for the page, as Help does. */
function scrollShadows(box) {
    for (const w of box.querySelectorAll('.help-table-wrap')) w.classList.toggle('scrolls', w.scrollWidth > w.clientWidth + 1);
}

/* ---- History ---- */

/** history lists a page's versions; pressing one shows what it changed. */
async function history(slug) {
    const box = main(), mine = turn;
    box.replaceChildren(el('p', 'wk-sub', 'Loading…'));
    let edits;
    try {
        const r = await fetch(`/api/wiki/history?slug=${encodeURIComponent(slug)}`, { cache: 'no-store' });
        edits = r.ok ? await r.json() : [];
    } catch {
        edits = null;
    }
    if (mine !== turn) return;
    if (!edits?.length) {
        box.replaceChildren(el('p', '', edits ? 'There’s no page with this name.' : 'Couldn’t load the history. Try again in a moment.'));
        return;
    }
    const p = pages.get(slug), [head, words] = titleRow(p, `History of ${edits[0].title}`);
    words.append(el('p', 'wk-sum', 'Every version is kept. Press one to see what changed in it.'));
    const tools = el('div', 'wk-tools');
    tools.append(link(to(slug), p ? 'Back to the page' : 'Back', 'wk-btn'));
    head.append(tools);
    const ul = el('ul', 'wk-versions');
    edits.forEach((e, i) => {
        const li = el('li'), b = button('', () => toggle(li, b, slug, e, i === 0 && !!p));
        b.setAttribute('aria-expanded', 'false');
        const line = el('span', 'wk-line');
        if (e.version) line.append(el('b', '', e.by || 'Somebody'), ` ${e.gone ? 'deleted the page' : e.new ? 'wrote the page' : 'changed it'}`);
        else line.append(el('b', '', e.note));
        if (e.version && e.note) line.append(el('span', 'wk-note', `“${e.note}”`));
        b.append(line, nums(el('span', 'wk-when'), i === 0 && p ? `now${e.at ? ` · ${ago(e.at)}` : ''}` : e.at ? ago(e.at) : ''));
        li.append(b);
        ul.append(li);
    });
    box.replaceChildren(head, ul);
}

async function toggle(li, b, slug, e, now) {
    const open = li.querySelector('.wk-diff');
    if (open) {
        open.remove();
        b.setAttribute('aria-expanded', 'false');
        return;
    }
    if (b.disabled) return;
    b.disabled = true;
    const box = el('div', 'wk-diff');
    try {
        const r = await fetch(`/api/wiki/version?slug=${encodeURIComponent(slug)}&version=${e.version}`, { cache: 'no-store' });
        if (!r.ok) throw new Error(r.status);
        const { page, before } = await r.json();
        const row = el('p', 'wk-tools');
        if (wiki.can_edit && !now && !e.gone) {
            row.append(button('Put this back', (x) => confirmTwice(x, 'Sure?', () => putBack(slug, page, e, box))));
        }
        const parts = [];
        for (const [name, k] of [['Title', 'title'], ['Summary', 'summary'], ['Listed under', 'group']]) {
            if (before && before[k] !== page[k]) parts.push(el('p', 'wk-sub', `${name}: ${before[k] || '(none)'} → ${page[k] || '(none)'}`));
        }
        box.append(row, ...parts, e.gone ? el('p', 'wk-sub', 'The page was deleted here.') : diff(before && !before.gone ? before.body : '', page.body));
    } catch {
        box.append(el('p', '', 'Couldn’t load that version.'));
    }
    b.disabled = false;
    b.setAttribute('aria-expanded', 'true');
    li.append(box);
}

async function putBack(slug, page, e, box) {
    try {
        await post('/api/wiki/save', { ...page, slug, base: await newest(slug), note: e.version ? `Put back ${e.by || 'an old'}${e.by ? '’s' : ''} version` : 'Put back the page that came with the game' });
        await load(true);
        go(`/${encodeURIComponent(slug)}`);
    } catch (err) {
        box.prepend(el('p', 'wk-bad', err.message));
    }
}

/** newest is a page's newest version, deleted or not. */
async function newest(slug) {
    const r = await fetch(`/api/wiki/history?slug=${encodeURIComponent(slug)}`, { cache: 'no-store' });
    return (await r.json())[0]?.version || 0;
}

/** diff shows what changed between two texts, line by line, with a little of what's round it. */
function diff(a, b) {
    const x = a ? a.split('\n') : [], y = b.split('\n');
    let s = 0, e = 0;
    while (s < x.length && s < y.length && x[s] === y[s]) s++;
    while (e < x.length - s && e < y.length - s && x[x.length - 1 - e] === y[y.length - 1 - e]) e++;
    const p = x.slice(s, x.length - e), q = y.slice(s, y.length - e);
    const rows = x.slice(0, s).map((l) => [' ', l]);
    if (p.length * q.length > 4e6) { // too much to compare: all of the old, then all of the new
        rows.push(...p.map((l) => ['-', l]), ...q.map((l) => ['+', l]));
    } else {
        // The longest run of lines both have, from the bottom up.
        const w = q.length + 1, best = new Uint16Array((p.length + 1) * w);
        for (let i = p.length - 1; i >= 0; i--) {
            for (let j = q.length - 1; j >= 0; j--) best[i * w + j] = p[i] === q[j] ? best[(i + 1) * w + j + 1] + 1 : Math.max(best[(i + 1) * w + j], best[i * w + j + 1]);
        }
        let i = 0, j = 0;
        while (i < p.length || j < q.length) {
            if (i < p.length && j < q.length && p[i] === q[j]) {
                rows.push([' ', p[i++]]);
                j++;
            } else if (i < p.length && (j === q.length || best[(i + 1) * w + j] >= best[i * w + j + 1])) rows.push(['-', p[i++]]);
            else rows.push(['+', q[j++]]);
        }
    }
    rows.push(...x.slice(x.length - e).map((l) => [' ', l]));
    const box = el('div', 'wk-lines'), near = (n) => rows.slice(Math.max(0, n - 2), n + 3).some((r) => r[0] !== ' ');
    let gap = false;
    rows.forEach((r, n) => {
        if (near(n)) {
            const d = el('div', r[0] === '+' ? 'add' : r[0] === '-' ? 'del' : '');
            if (r[0] !== ' ') d.append(el('span', 'wk-sign', r[0] === '+' ? '+ ' : '− '));
            d.append(r[1] || '\u00a0');
            box.append(d);
            gap = false;
        } else if (!gap) {
            box.append(el('div', 'gap', '…'));
            gap = true;
        }
    });
    if (!rows.some((r) => r[0] !== ' ')) box.replaceChildren(el('div', 'gap', 'The text is the same.'));
    return box;
}

/* ---- Writing ---- */

const storage = {
    get(k) { try { return JSON.parse(localStorage.getItem(k)); } catch { return null; } },
    set(k, v) { try { localStorage.setItem(k, JSON.stringify(v)); } catch { /* full or off: no draft */ } },
    drop(k) { try { localStorage.removeItem(k); } catch { /* off */ } },
};

const LIMITS = { title: 60, summary: 160, note: 120, body: 20000 };

function field(label, input) {
    const l = el('label', 'wk-field');
    l.append(el('span', '', label), input);
    return l;
}

/** edit is the editor, for a page or (null) a new one. What's typed is kept in the browser until it's saved. */
function edit(slug) {
    const p = slug && pages.get(slug), box = main();
    box.replaceChildren();
    if (!wiki.can_edit || (slug && !p)) {
        box.append(el('p', '', wiki.can_edit ? 'There’s no page with this name.' : 'Log in to edit: type /slop in Discord and Evelyn sends you a link.'), link('#wiki', 'All pages', 'wk-btn'));
        return;
    }
    const was = p || { title: '', summary: '', group: wiki.groups.at(-1), icon: '', body: '', version: 0 };
    const key = draftKey(slug), draft = storage.get(key);
    let base = draft?.base ?? was.version;
    const from = draft || was;

    const input = (k, ph) => {
        const e = el('input');
        e.value = from[k] || '';
        e.maxLength = LIMITS[k];
        e.placeholder = ph;
        return e;
    };
    const title = input('title', 'What’s it about?'), summary = input('summary', 'One line for the list of pages'), note = input('note', 'Optional');
    const group = el('select');
    for (const g of wiki.groups) group.append(new Option(g, g, false, g === from.group));
    const pic = el('select');
    pic.append(new Option('No picture', ''));
    for (const [id, it] of Object.entries(wiki.bits.items).sort((a, b) => a[1].name.localeCompare(b[1].name))) pic.append(new Option(it.name, id, false, id === from.icon));
    const area = el('textarea');
    area.value = from.body;
    area.maxLength = LIMITS.body;
    area.spellcheck = true;
    area.setAttribute('aria-label', 'The page');
    area.placeholder = '> In short: Start with the answer.\n\nThen explain it.';

    const status = el('p', 'wk-status');
    status.setAttribute('role', 'status');
    const say = (text, bad = false) => {
        status.textContent = text;
        status.classList.toggle('bad', bad);
    };
    const now = () => ({ title: title.value, summary: summary.value, group: group.value, icon: pic.value, body: area.value });
    const same = () => Object.entries(now()).every(([k, v]) => v === (was[k] || ''));

    const preview = el('div', 'wk-text wk-preview');
    const redraw = () => {
        const { out } = draw(area.value);
        preview.replaceChildren(...(out.length ? out : [el('p', 'wk-sub', 'Your page shows here as you write.')]));
        scrollShadows(preview);
    };
    let timer = 0;
    const typed = () => {
        if (same() && !note.value) storage.drop(key);
        else storage.set(key, { ...now(), note: note.value, base });
        clearTimeout(timer);
        timer = setTimeout(redraw, 200);
    };

    const form = el('form', 'wk-editor');
    form.addEventListener('input', typed);

    // The toolbar wraps what's selected, or puts something in at the cursor.
    const put = (before, after = '', sample = '') => {
        const { selectionStart: s, selectionEnd: e } = area, inner = area.value.slice(s, e) || sample;
        area.focus();
        area.setRangeText(before + inner + after, s, e, 'end');
        area.setSelectionRange(s + before.length, s + before.length + inner.length);
        typed();
    };
    const line = (start, sample) => {
        const s = area.value.lastIndexOf('\n', area.selectionStart - 1) + 1;
        if (area.selectionStart === area.selectionEnd && area.selectionStart !== s) put(`\n${start}`, '', sample);
        else put(start, '', sample);
    };
    const bar = el('div', 'wk-bar');
    bar.append(
        button('Bold', () => put('**', '**', 'bold')), button('Italic', () => put('*', '*', 'italic')),
        button('Heading', () => line('## ', 'Heading')), button('List', () => line('- ', 'First thing')),
        button('Tip box', () => line('> Tip: ', 'Something useful.')), button('Table', () => put('\n| One | Two |\n| --- | --- |\n| ', ' | More |\n', 'Something')),
    );
    const chooser = (first, options, does) => {
        const s = el('select');
        s.setAttribute('aria-label', first);
        s.append(new Option(first, ''), ...options.map(([t, v]) => new Option(t, v)));
        s.addEventListener('input', (ev) => ev.stopPropagation());
        s.addEventListener('change', () => {
            if (s.value) does(s.value);
            s.value = '';
        });
        return s;
    };
    bar.append(
        chooser('Link a page', [...pages.values()].map((x) => [x.title, x.slug]), (v) => put(`[[${v}]]`)),
        chooser('Add an item', Object.entries(wiki.bits.items).map(([id, it]) => [it.name, id]).sort((a, b) => a[0].localeCompare(b[0])), (v) => put(`{{item ${v}}}`)),
        chooser('Add a table', Object.keys(wiki.bits.tables).sort().map((t) => [t, t]), (v) => put(`\n{{table ${v}}}\n`)),
    );

    const save = el('button', 'primary', 'Save');
    save.type = 'submit';
    const back = p ? to(slug) : '#wiki';
    const row = el('div', 'wk-tools');
    row.append(save, button(draft ? 'Throw away my draft' : 'Cancel', (b) => {
        const leave = () => {
            storage.drop(key);
            location.hash = back;
        };
        if (same()) leave();
        else confirmTwice(b, 'Throw it away?', leave);
    }));
    if (p && !p.ready_made) {
        row.append(button('Delete page', (b) => confirmTwice(b, 'Sure?', async () => {
            try {
                await post('/api/wiki/delete', { slug, base });
                storage.drop(key);
                await load(true);
                location.hash = '#wiki';
            } catch (err) {
                say(err.message, true);
            }
        }), 'wk-del'));
    }
    form.addEventListener('submit', async (ev) => {
        ev.preventDefault();
        save.disabled = true;
        say('Saving…');
        try {
            const { slug: at } = await post('/api/wiki/save', { ...now(), slug: slug || '', base, note: note.value });
            storage.drop(key);
            clearTimeout(timer);
            await load(true).catch(() => { fetched = 0; });
            go(`/${encodeURIComponent(at)}`);
        } catch (err) {
            save.disabled = false;
            say(err.message, true);
            // Somebody else saved first: what's typed stays, and the next Save goes over theirs.
            if (slug) {
                const latest = await newest(slug).catch(() => base);
                if (latest !== base) {
                    base = latest;
                    storage.set(key, { ...now(), note: note.value, base });
                    const a = link(to(slug, '/~history'), 'See what they changed');
                    a.target = '_blank';
                    status.append(' ', a);
                }
            }
        }
    });

    const top = el('div', 'wk-fields');
    top.append(field('Title', title), field('Listed under', group), field('Picture', pic), field('In one line', summary));
    const tabs = el('div', 'wk-tabs');
    const both = el('div', 'wk-both');
    const views = ['Write', 'Preview'].map((name) => button(name, () => {
        both.dataset.view = name.toLowerCase();
        for (const v of views) v.setAttribute('aria-pressed', String(v.textContent === name));
        if (name === 'Preview') redraw();
    }));
    views.forEach((v, i) => v.setAttribute('aria-pressed', String(!i)));
    both.dataset.view = 'write';
    tabs.append(...views);
    const left = el('div', 'wk-write');
    left.append(bar, area);
    both.append(left, preview);
    const last = el('div', 'wk-last');
    last.append(field('What did you change?', note), row);
    form.append(top, tabs, both, last, status, cheats(put));
    const [head] = titleRow(null, p ? `Editing ${p.title}` : 'A new page');
    box.append(head, form);
    if (draft) say('This is the draft you left in this browser.');
    redraw();
    (p ? area : title).focus({ preventScroll: true });
    if (p) area.setSelectionRange(0, 0);
}

/** cheats is the live numbers a page can use, under the editor: press one to put it in. */
function cheats(put) {
    const d = el('details', 'wk-cheats');
    d.append(el('summary', '', 'Numbers from the game'));
    d.addEventListener('toggle', () => {
        if (!d.open || d.children.length > 1) return;
        const box = el('div', 'wk-values');
        const row = (k, v) => {
            const b = button('', () => put(`{{${k}}}`));
            b.append(el('span', '', k), el('b', '', v));
            return b;
        };
        const plain = Object.entries(wiki.bits.values).filter(([k]) => !/^(price|sells|points) /.test(k)).sort();
        box.append(...plain.map(([k, v]) => row(k, v)));
        const p = el('p', 'wk-sub', 'Press one to put it in. They change by themselves when the game does. For anything in the shop or your bag, there’s also {{price medkit}}, {{sells medkit}} and {{points damage}}. How to format a page: ');
        p.append(link(to('editing'), 'Writing for the wiki'));
        p.lastChild.target = '_blank';
        d.append(p, box);
    });
    return d;
}
