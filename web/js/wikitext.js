/**
 * Drawing the wiki's text: a small Markdown (headings, lists, tables, boxes,
 * links) plus the game's own pieces ({{item medkit}}, {{table shop}},
 * {{price medkit}}). Everything is built as elements and text, never as
 * HTML, so nothing a player types can run or restyle the page.
 */
import { el } from './util.js';
import { icon } from './items.js';
import { tip } from './tips.js';

/** A help table cell that is just a number, a percentage, a range or a multiplier. */
const NUM_CELL = /^[−–\-+×x<~]?\d[\d,.]*\s?[%×]?$|^\d+[–-]\d+$|^—$/;

/** helpBlock draws one of the server's blocks (help.Block): a paragraph, a list or a table. */
export function helpBlock(b) {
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

/** Boxes: what a quoted line can start with, and the box it makes. */
const BOXES = { 'in short': 'wk-short', tip: 'wk-tip', example: 'wk-example', warning: 'wk-warning' };

/** headingId is a heading's address within its page. */
export const headingId = (text) => text.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '') || 'part';

/** itemTag is a thing's picture and name, with what it does on hover. */
function itemTag(id, it, name = true) {
    const e = el('span', 'wk-item');
    const pic = icon({ kind: it.kind, thing: id }, 0.75);
    if (pic) {
        if (!name) pic.alt = it.name;
        e.append(pic);
    }
    if (name) e.append(el('span', '', it.name));
    return tip(e, `${it.name}: ${it.desc}`);
}

/** live is what {{...}} inside a line stands for; as typed if it's nothing we know. */
function live(what, bits) {
    const [, kind, id] = what.trim().match(/^(\S+)\s*(.*)$/) || [];
    if ((kind === 'item' || kind === 'icon') && Object.hasOwn(bits.items, id)) return itemTag(id, bits.items[id], kind === 'item');
    if (Object.hasOwn(bits.values, what.trim())) return document.createTextNode(bits.values[what.trim()]);
    return el('span', 'wk-bad', `{{${what}}}`);
}

/** pageLink links to another page; one that doesn't exist is marked. */
function pageLink(slug, text, ctx) {
    const p = ctx.pages.get(slug);
    const a = el('a', p ? '' : 'wk-missing');
    a.href = `#wiki/${encodeURIComponent(slug)}`;
    if (text) a.append(...inline(text, ctx));
    else a.textContent = p?.title || slug;
    if (p?.summary) tip(a, p.summary);
    if (!p) tip(a, 'There’s no page with this name yet.');
    return a;
}

// Every part has a longest length, so a page of nothing but brackets or stars
// can't tie the browser up looking for their ends.
const INLINE = /\\([\\`*[\]{}|])|(`+)([^\n]{1,400}?)\2|\{\{([^{}\n]{1,120})\}\}|\[\[([^\]|\n]{1,80})(?:\|([^\]\n]{1,160}))?\]\]|\[([^\]\n]{1,300})\]\((https?:\/\/[^\s)]{1,600})\)|\*\*(?=\S)([^\n]{0,1500}?\S)\*\*(?!\*)|\*(?=[^\s*])([^*\n]{0,800}[^*\s])\*/;

/** inline draws the formatting within a line. */
export function inline(text, ctx) {
    const out = [];
    for (let rest = text; rest;) {
        const m = INLINE.exec(rest);
        if (!m) {
            out.push(document.createTextNode(rest));
            break;
        }
        if (m.index) out.push(document.createTextNode(rest.slice(0, m.index)));
        const [all, escaped, , code, bit, slug, label, link, url, bold, italic] = m;
        if (escaped) out.push(document.createTextNode(escaped));
        else if (code) out.push(el('code', '', code));
        else if (bit) out.push(live(bit, ctx.bits));
        else if (slug) out.push(pageLink(slug.trim(), label, ctx));
        else if (url) {
            const a = el('a');
            a.href = url;
            a.rel = 'nofollow noopener noreferrer ugc';
            a.target = '_blank';
            a.append(...inline(link, ctx));
            out.push(a);
        } else {
            const e = el(bold ? 'strong' : 'em');
            e.append(...inline(bold || italic, ctx));
            out.push(e);
        }
        rest = rest.slice(m.index + all.length);
    }
    return out;
}

/** cells splits a table row at its |s, leaving alone those inside links and code. */
function cells(row) {
    const out = [''];
    for (const part of row.trim().replace(/^\||\|$/g, '').match(/`[^`]*`|\[\[[^\]]*\]\]|\\\||\||[^|`[\\]+|./g) || []) {
        if (part === '|') out.push('');
        else out[out.length - 1] += part;
    }
    return out.map((c) => c.trim());
}

function table(rows, ctx) {
    const wrap = el('div', 'help-table-wrap');
    const t = el('table', 'help-table wk-table');
    const line = (row, tag) => {
        const tr = el('tr');
        for (const c of cells(row)) {
            const td = el(tag);
            td.append(...inline(c, ctx));
            tr.append(td);
        }
        return tr;
    };
    const head = el('thead'), body = el('tbody');
    head.append(line(rows[0], 'th'));
    for (const r of rows.slice(2)) body.append(line(r, 'td'));
    t.append(head, body);
    wrap.append(t);
    return wrap;
}

/** cards is a row of things from the game, each with its picture and what it does. */
function cards(ids, ctx) {
    const box = el('div', 'wk-cards');
    for (const id of ids) {
        if (!Object.hasOwn(ctx.bits.items, id)) {
            box.append(el('span', 'wk-bad', id));
            continue;
        }
        const it = ctx.bits.items[id], card = el('div', 'wk-card');
        const pic = icon({ kind: it.kind, thing: id }, 1.5);
        if (pic) card.append(pic);
        const words = el('div');
        words.append(el('b', '', it.name), el('span', '', it.desc));
        card.append(words);
        box.append(card);
    }
    return box;
}

const LIST = /^(\s*)(?:[-*]|(\d+)[.)])\s+(.*)$/;

/** list draws the list starting at line i, with lists inside it by their indent, and says where it ends. */
function list(lines, i, ctx) {
    const first = LIST.exec(lines[i]), depth = first[1].length;
    const box = el(first[2] ? 'ol' : 'ul', 'help-list');
    let li = null;
    for (; i < lines.length; i++) {
        const m = LIST.exec(lines[i]);
        if (!m) {
            // An indented line carries the one above on.
            if (!lines[i].trim() || !/^\s/.test(lines[i])) break;
            li.append(' ', ...inline(lines[i].trim(), ctx));
            continue;
        }
        if (m[1].length < depth) break;
        if (m[1].length > depth + 1) {
            const [inner, end] = list(lines, i, ctx);
            li.append(inner);
            i = end - 1;
            continue;
        }
        if (!!m[2] !== !!first[2]) break; // numbers after bullets: another list
        li = el('li');
        li.append(...inline(m[3], ctx));
        box.append(li);
    }
    return [box, i];
}

/**
 * wikiText draws a page's text. ctx has `bits` (the live pieces) and `pages`
 * (a Map of the pages by slug). It returns the elements and the headings,
 * for the page's contents.
 */
export function wikiText(text, ctx) {
    const lines = text.split('\n'), out = [], heads = [], used = new Set();
    const starts = /^(#{2,3} |> ?|```|\s*(?:[-*]|\d+[.)])\s+|\|)|^-{3,}$|^\{\{(table|cards) [^{}]+\}\}$/;
    for (let i = 0; i < lines.length;) {
        const line = lines[i].trimEnd();
        let m;
        if (!line.trim()) {
            i++;
        } else if (line.startsWith('```')) {
            const code = [];
            for (i++; i < lines.length && !lines[i].startsWith('```'); i++) code.push(lines[i]);
            i++;
            out.push(el('pre', '', code.join('\n')));
        } else if ((m = /^(#{1,3}) +(.+)$/.exec(line))) {
            const small = m[1].length === 3, h = el(small ? 'h4' : 'h3', 'wk-head');
            h.append(...inline(m[2], ctx));
            const base = headingId(h.textContent);
            let id = base;
            for (let n = 2; used.has(id); n++) id = `${base}-${n}`;
            used.add(id);
            h.id = `wk-${id}`;
            heads.push({ id, text: h.textContent, small });
            out.push(h);
            i++;
        } else if (/^-{3,}$/.test(line)) {
            out.push(el('hr'));
            i++;
        } else if ((m = /^\{\{table ([^{}]+)\}\}$/.exec(line))) {
            const b = m[1].trim();
            out.push(Object.hasOwn(ctx.bits.tables, b) ? helpBlock(ctx.bits.tables[b]) : el('p', 'wk-bad', line));
            i++;
        } else if ((m = /^\{\{cards ([^{}]+)\}\}$/.exec(line))) {
            out.push(cards(m[1].trim().split(/[\s,]+/), ctx));
            i++;
        } else if (line.startsWith('>')) {
            const said = [];
            for (; i < lines.length && lines[i].startsWith('>'); i++) said.push(lines[i].replace(/^> ?/, ''));
            const all = said.join(' ').trim(), k = /^([A-Za-z ]+): /.exec(all), kind = k && BOXES[k[1].toLowerCase()];
            const box = el(kind ? 'aside' : 'blockquote', kind ? `wk-box ${kind}` : 'wk-quote');
            if (kind) box.append(el('b', 'wk-label', k[1]));
            const p = el('p');
            p.append(...inline(kind ? all.slice(k[0].length) : all, ctx));
            box.append(p);
            out.push(box);
        } else if (LIST.test(line)) {
            const [box, end] = list(lines, i, ctx);
            out.push(box);
            i = end;
        } else if (line.startsWith('|') && /^\|?[\s:|-]*-[\s:|-]*$/.test(lines[i + 1] || '')) {
            const rows = [];
            for (; i < lines.length && lines[i].startsWith('|'); i++) rows.push(lines[i]);
            out.push(table(rows, ctx));
        } else {
            const said = [line.trim()];
            for (i++; i < lines.length && lines[i].trim() && !starts.test(lines[i]); i++) said.push(lines[i].trim());
            const p = el('p');
            p.append(...inline(said.join(' '), ctx));
            out.push(p);
        }
    }
    return { out, heads };
}
