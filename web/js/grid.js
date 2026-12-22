/**
 * The Slop Grid (Season 3): one shared board, walked a step a level. Someone
 * new is asked for a class first; the board shows once they have one. The
 * server owns the rules (game/grid.go); the routes here only preview them.
 */
import { reduced } from './pfx.js';
import { $, confirmTwice, el, fmt, live, nums } from './util.js';
import { refresh } from './api.js';
import { view } from './help.js';

/** The board (/api/grid/board): nodes, paths and what each thing is. */
let B = null;
let N = [], E = [], adj = [], stats = {}, abilities = {}, classes = {}, odds = {};
/** The viewer's own board (null logged out), what they own, and everyone else's pieces. */
let me = null, own = new Set(), pieces = [];
/** What the page last knew of the viewer's grid, to notice a new level or sphere. */
let loaded = '';
let picked = null;      // the class chosen in the picker
let sel = null;         // the node pressed
let hover = null;       // the node pointed at
let ways = null;        // the cheapest routes from your piece
let V = { x: 0, y: 0, z: 0.5 };
let placed = false;     // whether the view has been put somewhere yet
let note = '';          // what the last action said

/** Colours by kind: artefacts, damage, crits, poison, health, loot, the centre. */
const COL = ['#a07bff', '#f0523f', '#f560b8', '#55b84a', '#4b93ee', '#ecbd35', '#fff4fb'];
const KINDS = ['Artefacts', 'Damage', 'Crits and echoes', 'Poison', 'Health', 'Loot'];
const TAU = Math.PI * 2;
const SIZE = { stat: 16, bead: 7, lock: 17, ability: 20, start: 19 };

/** Symbols on a 24 x 24 grid: the path, and whether it's a line rather than a shape. */
const SYMBOL = {
    damage: ['M11 1h2l1.400 12H18v2.400h-4.400V21h-3.200v-5.600H6V13h3.600z'],
    ability: ['M12 1.500l2.600 7.900 7.900 2.600-7.900 2.600L12 22.500l-2.600-7.900L1.500 12l7.900-2.600z'],
    crit: ['M12 2v6M12 16v6M2 12h6M16 12h6M12 6.500a5.500 5.500 0 1 0 0 11 5.500 5.500 0 0 0 0-11z', 1],
    echo: ['M12 18.400v.200M7.800 14a6 6 0 0 1 8.400 0M4 9.600a11.400 11.400 0 0 1 16 0', 1],
    poison: ['M12 2.500c4 6 6.500 8.400 6.500 12.500a6.500 6.500 0 0 1-13 0c0-4.100 2.500-6.500 6.500-12.500z'],
    hp: ['M12 21C4 14.500 2.800 11.200 2.800 8.400a4.700 4.700 0 0 1 9.200-1.500 4.700 4.700 0 0 1 9.200 1.500c0 2.800-1.200 6.100-9.200 12.600z'],
    guard: ['M12 1.800l8.200 3v6.200c0 5.200-3.200 9.200-8.200 11.200-5-2-8.200-6-8.200-11.200V4.800z'],
    regen: ['M9 3h6v6h6v6h-6v6H9v-6H3V9h6z'],
    luck: ['M12 1.800l3.100 7 7.500.700-5.700 5 1.700 7.500L12 18l-6.600 4 1.700-7.500-5.700-5 7.500-.700z'],
    coins: ['M12 2.500a9.500 9.500 0 1 0 0 19 9.500 9.500 0 0 0 0-19zm0 4.200a5.300 5.300 0 1 1 0 10.600 5.300 5.300 0 0 1 0-10.600z'],
    bar: ['M14.500 1L4.500 13.500h6L9 23l10.500-13h-6.200z'],
    time: ['M6 2h12v3.200L13.600 12l4.400 6.800V22H6v-3.200l4.400-6.800L6 5.200z'],
    lock: ['M7 10V7.500a5 5 0 0 1 10 0V10h1.500v11h-13V10zm2.600 0h4.800V7.500a2.400 2.400 0 0 0-4.800 0z'],
};
SYMBOL.critdmg = SYMBOL.ability;

const seeded = (s) => () => (s = (s * 16807) % 2147483647) / 2147483647;
const hex = (h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16));
/** mix blends two #rrggbb colours, t of the way to the second. */
function mix(a, b, t) {
    const [p, q] = [hex(a), hex(b)];
    return `#${p.map((v, i) => Math.round(v + (q[i] - v) * t).toString(16).padStart(2, '0')).join('')}`;
}

/* ---- Loading ---- */

const sigOf = (g) => (g ? `${g.class}:${g.steps}:${g.keys}` : '');

/** loadGrid fetches the board (once) and where everyone is, and shows the picker or the board. */
export async function loadGrid() {
    try {
        const [b, g] = await Promise.all([
            B || fetch('/api/grid/board').then((r) => r.json()),
            fetch('/api/grid', { cache: 'no-store' }).then((r) => { if (!r.ok) throw new Error(r.status); return r.json(); }),
        ]);
        if (!B) setBoard(b);
        me = g.me;
        pieces = g.pieces;
        own = new Set(me?.nodes || []);
        loaded = sigOf(me);
        ways = me?.class ? routes(me.pos) : null;
    } catch {
        $('#grid-card').hidden = false;
        $('#grid-pick').hidden = true;
        note = "Couldn't load the grid. Try again in a moment.";
        drawInfo();
        return;
    }
    show();
}

/** gridNudge counts unspent steps on the Grid link, and reloads an open grid when a level or Key Sphere arrives. */
export function gridNudge(m) {
    const badge = $('#grid-badge');
    const n = m?.grid?.steps || 0;
    badge.hidden = !n;
    badge.textContent = n ? fmt(n) : '';
    if (m && view() === 'grid' && loaded && loaded !== sigOf(m.grid)) loadGrid();
}

/** hideGrid is leaving the view: the petals stop. */
export function hideGrid() { stopPetals(); }

function setBoard(d) {
    B = d.board;
    N = B.nodes;
    E = B.edges.map((e) => ({ ...e, p: e.p || [[N[e.a].x, N[e.a].y], [N[e.b].x, N[e.b].y]] }));
    adj = N.map(() => []);
    for (const e of E) {
        adj[e.a].push([e.b, e]);
        adj[e.b].push([e.a, e]);
    }
    odds = { mega: Math.round(100 * d.mega_sphere), done: Math.round(100 * d.sphere_share), reset: d.reset_price };
    for (const s of d.stats) stats[s.id] = s;
    for (const a of d.abilities) abilities[a.id] = a;
    for (const c of d.classes) classes[c.id] = c;
}

function show() {
    if (view() !== 'grid') return;
    // Logged in with no class yet: the question comes first, the board after.
    const asking = !!me && !me.class;
    $('#grid-pick').hidden = !asking;
    $('#grid-card').hidden = asking;
    if (asking) {
        placed = false;
        stopPetals();
        drawPicker();
        return;
    }
    if (!placed) {
        placed = true;
        if (me) findMe();
        else wholeBoard();
    }
    $('#grid-me').hidden = !me;
    drawSide();
    drawInfo();
    draw();
    startPetals();
}
document.fonts?.ready.then(() => { if (B && view() === 'grid' && !$('#grid-card').hidden) draw(); });

/** send does a grid action, then redraws the grid and the rest of the page. */
let sending = false;
async function send(what, body) {
    if (sending) return;
    sending = true;
    try {
        const r = await fetch(`/api/grid/${what}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
        const d = await r.json().catch(() => null);
        note = d?.message || (r.ok ? '' : 'That didn’t work.');
        if (r.ok) {
            sel = null;
            await loadGrid();
            refresh();
        } else if (!$('#grid-pick').hidden) $('#grid-pick-note').textContent = note;
        else drawInfo();
    } catch {
        note = 'That didn’t work. Try again in a moment.';
        drawInfo();
    } finally {
        sending = false;
    }
}

/* ---- Picking a class ---- */

function drawPicker() {
    const box = $('#grid-classes');
    const go = $('#grid-start');
    box.replaceChildren();
    for (const c of Object.values(classes)) {
        const b = el('button', 'grid-class');
        b.type = 'button';
        b.style.setProperty('--c', COL[c.kind]);
        b.setAttribute('aria-pressed', String(picked === c.id));
        const from = N.findIndex((n) => n.k === 'start' && n.id === c.id);
        const w = routes(from, new Set());
        const near = N.map((n, i) => [n, w.dist[i]]).filter(([n, d]) => n.k === 'ability' && !abilities[n.id].big && abilities[n.id].kind === c.kind && Number.isFinite(d))
            .sort((p, q) => p[1] - q[1]).slice(0, 3).map(([n, d]) => `${abilities[n.id].name} (${Math.floor(d / 10000)})`);
        const big = Object.values(abilities).find((a) => a.big && a.kind === c.kind);
        const text = el('span', 'gc-text');
        text.append(el('b', '', c.name), el('span', 'gc-what', c.text));
        const facts = el('span', 'gc-facts');
        facts.append(nums(el('span'), `Steps away: ${near.join(', ')}`), nums(el('span'), `Behind a lock: ${big.name}. ${big.text}.`));
        const art = blossom(COL[c.kind], { 0: 'time', 1: 'damage', 2: 'crit', 3: 'poison', 4: 'guard', 5: 'coins' }[c.kind], 19, true);
        const pic = el('canvas', 'gc-art');
        pic.width = art.width;
        pic.height = art.height;
        pic.getContext('2d').drawImage(art, 0, 0);
        b.append(pic, text, facts);
        b.addEventListener('click', () => {
            picked = c.id;
            for (const o of box.children) o.setAttribute('aria-pressed', String(o === b));
            ready();
        });
        box.append(b);
    }
    const ready = () => {
        go.disabled = !picked;
        go.textContent = picked ? `Start as a ${classes[picked].name}` : 'Pick a class';
    };
    ready();
    go.onclick = () => send('pick', { class: picked });
}

/* ---- Routes: the same rule as game.GridWays ---- */

const cost = (i, owned = own) => (owned.has(i) || !(N[i].k === 'stat' || N[i].k === 'ability') ? 0 : 1);

/** routes is the cheapest way from a node to every other: a step a new node, never through a closed lock. */
function routes(from, owned = own) {
    const dist = new Array(N.length).fill(Infinity), prev = new Array(N.length).fill(-1), done = new Array(N.length).fill(false);
    dist[from] = 0;
    for (;;) {
        let u = -1;
        for (let i = 0; i < N.length; i++) if (!done[i] && dist[i] < Infinity && (u < 0 || dist[i] < dist[u])) u = i;
        if (u < 0) return { from, dist, prev };
        done[u] = true;
        if (u !== from && N[u].k === 'lock' && !owned.has(u)) continue;
        for (const [v] of adj[u]) {
            const d = dist[u] + 1 + cost(v, owned) * 10000;
            if (d < dist[v]) {
                dist[v] = d;
                prev[v] = u;
            }
        }
    }
}

/** wayTo is the nodes from your piece to a node and the steps they cost, or null. */
function wayTo(i) {
    if (!ways || !Number.isFinite(ways.dist[i])) return null;
    const path = [i];
    while (path[0] !== ways.from) path.unshift(ways.prev[path[0]]);
    return { path, steps: Math.floor(ways.dist[i] / 10000) };
}

/* ---- The panel ---- */

const amount = (v, unit) => `${v > 0 ? '+' : '−'}${+Math.abs(v).toFixed(1)}${unit}`;
const worth = (n) => stats[n.id].per * (n.big ? 2 : 1);

/** describe is a node's name, what it does and its colour. */
function describe(n) {
    if (n.k === 'ability') return [abilities[n.id].name, abilities[n.id].text, COL[abilities[n.id].kind]];
    if (n.k === 'stat') return [stats[n.id].name, `${amount(worth(n), stats[n.id].unit)} ${stats[n.id].name.replace(/^(?!HP)./, (c) => c.toLowerCase())}`, COL[stats[n.id].kind]];
    if (n.k === 'lock') return ['Lock', 'Opens with a Key Sphere, and stays open.', '#ecbd35'];
    if (n.k === 'start') return [classes[n.id].name, 'A starting point.', COL[classes[n.id].kind]];
    return ['Bud', 'Free to walk over.', '#ffb3d6'];
}

function drawInfo() {
    const box = $('#grid-info');
    box.replaceChildren();
    const i = hover ?? sel;
    if (i == null) {
        if (note) box.append(el('div', '', note));
        else if (!B) return;
        else box.append(el('div', 'dim', me ? 'Press a node to see the way there.' : 'Log in with /slop in Discord to pick a class and walk the grid.'));
        return;
    }
    const n = N[i];
    const [name, text, colour] = describe(n);
    const b = el('b', '', name);
    b.style.setProperty('--c', colour);
    box.append(b, nums(el('div'), text));
    const here = pieces.filter((p) => p.pos === i).map((p) => p.name);
    if (here.length) box.append(el('div', 'dim', `Here now: ${here.join(', ')}`));
    if (!me) return;
    const w = wayTo(i);
    const lock = n.k === 'lock' && !own.has(i);
    let why = '';
    if (me.pos === i) why = 'You are here.';
    else if (!w) why = 'Behind a lock.';
    else if (lock && !me.keys) why = 'You need a Key Sphere, from a Mega, Mecha, Nuclear or Void raid boss.';
    else if (w.steps > me.steps) why = `${fmt(w.steps)} steps away. You have ${fmt(me.steps)}.`;
    if (why) {
        box.append(nums(el('div', 'dim'), why));
        return;
    }
    const price = [w.steps ? `${fmt(w.steps)} step${w.steps === 1 ? '' : 's'}` : '', lock ? '1 Key Sphere' : ''].filter(Boolean).join(' and ') || 'free';
    if (sel !== i) {
        box.append(nums(el('div', 'dim'), own.has(i) ? 'Yours. Free to walk back to.' : `${price}. Press it to see the way.`));
        return;
    }
    const go = el('button');
    go.type = 'button';
    nums(go, `${lock ? 'Open it' : 'Walk here'}: ${price}`);
    go.addEventListener('click', () => send('walk', { to: i }));
    box.append(go);
}

function drawSide() {
    const top = $('#grid-nums');
    top.replaceChildren();
    const side = $('#grid-side');
    side.replaceChildren();
    if (me) {
        const taken = N.filter((n, i) => own.has(i) && (n.k === 'stat' || n.k === 'ability')).length;
        for (const [v, what, cls] of [[me.steps, me.steps === 1 ? 'step left' : 'steps left', ''], [me.keys, me.keys === 1 ? 'Key Sphere' : 'Key Spheres', 'k'], [taken, 'nodes', '']]) {
            const d = el('div', cls);
            d.append(el('b', '', fmt(v)), what);
            top.append(d);
        }
        side.append(nums(el('p', 'grid-note'), `One step a level: you're level ${fmt(me.level)}. Key Spheres open the locks. Mecha, Nuclear and Void raid bosses give one to everyone who hit them, as long as at least ${odds.done}% of the boss was done. Megas give you a ${odds.mega}% chance.`));
        side.append(el('h3', '', `What you have, ${classes[me.class].name}`));
        const list = el('ul', 'grid-tot');
        const sum = {};
        for (const i of own) {
            const n = N[i];
            if (n.k === 'ability') {
                const li = el('li', 'ab');
                li.append(el('b', '', abilities[n.id].name), nums(el('span'), abilities[n.id].text));
                list.append(li);
            } else if (n.k === 'stat') sum[n.id] = (sum[n.id] || 0) + worth(n);
        }
        for (const s of Object.values(stats)) {
            if (!sum[s.id]) continue;
            const li = el('li');
            li.append(el('span', '', s.name), el('b', 'num', amount(sum[s.id], s.unit)));
            list.append(li);
        }
        if (!list.children.length) list.append(el('li', 'none', 'Nothing yet. Press a node on the board.'));
        side.append(list);
    }
    side.append(el('h3', '', 'Who’s where'));
    const who = el('ul', 'grid-who');
    for (const p of [...pieces].sort((a, b) => b.taken - a.taken)) {
        const b = el('button');
        b.type = 'button';
        b.style.setProperty('--c', COL[classes[p.class].kind]);
        b.append(el('span', '', p.name), nums(el('span', 'dim'), `${classes[p.class].name} · ${fmt(p.taken)}`));
        b.addEventListener('click', () => centre(p.pos, Math.max(V.z, 0.8)));
        const li = el('li');
        li.append(b);
        who.append(li);
    }
    if (!pieces.length) who.append(el('li', 'none', me ? 'Nobody else yet.' : 'Nobody yet.'));
    side.append(who, el('h3', '', 'Colours'));
    const key = el('ul', 'grid-key');
    KINDS.forEach((k, i) => {
        const li = el('li', '', k);
        li.style.setProperty('--c', COL[i]);
        key.append(li);
    });
    side.append(key);
    if (me) {
        const b = el('button', 'grid-reset', 'Reset my grid');
        b.type = 'button';
        const price = me.reset_price ? `${fmt(me.reset_price)} slopcoin` : 'free this time';
        b.addEventListener('click', () => confirmTwice(b, `Sure? ${price}`, () => {
            picked = null;
            send('reset', {});
        }));
        side.append(b, nums(el('p', 'grid-note'), `Gives back every step and Key Sphere, and you pick a class again. ${me.reset_price ? `Costs ${price}.` : `Your first is free, then ${fmt(odds.reset)} slopcoin.`}`));
    }
}

/* ---- Drawing: a cherry tree at night ---- */

const cv = $('#grid-canvas'), bd = $('#grid-board'), x = cv.getContext('2d');
const sprites = new Map();

/** blossom is a node's picture: a glossy bud on the branch, open in full flower once owned. */
function blossom(colour, symbol, r, open, gold = false) {
    const key = [colour, symbol, r, open, gold].join();
    if (sprites.has(key)) return sprites.get(key);
    const Z = 3, S = Math.ceil((r * 1.9 + 12) * 2);
    const c = document.createElement('canvas');
    c.width = c.height = S * Z;
    c.size = S;
    const g = c.getContext('2d');
    g.scale(Z, Z);
    g.translate(S / 2, S / 2);
    const disc = (rad) => { g.beginPath(); g.arc(0, 0, rad, 0, TAU); };
    if (open) {
        const halo = g.createRadialGradient(0, 0, r, 0, 0, r * 1.9 + 10);
        halo.addColorStop(0, '#ff9fd2cc');
        halo.addColorStop(1, '#ff9fd200');
        g.fillStyle = halo;
        disc(r * 1.9 + 10);
        g.fill();
        // Five notched petals round the bud, pink with a little of its colour.
        const petal = new Path2D(`M0 0C${-r * 0.95} ${-r * 0.55} ${-r * 0.8} ${-r * 1.85} ${-r * 0.22} ${-r * 1.82}L0 ${-r * 1.55}L${r * 0.22} ${-r * 1.82}C${r * 0.8} ${-r * 1.85} ${r * 0.95} ${-r * 0.55} 0 0Z`);
        for (let i = 0; i < 5; i++) {
            g.save();
            g.rotate((i * TAU) / 5);
            const f = g.createLinearGradient(0, -r * 0.7, 0, -r * 1.85);
            f.addColorStop(0, mix(colour, '#ff7dbd', 0.45));
            f.addColorStop(1, mix(colour, '#fff2f9', 0.82));
            g.fillStyle = f;
            g.strokeStyle = '#b13a7a';
            g.lineWidth = 1.1;
            g.fill(petal);
            g.stroke(petal);
            g.restore();
        }
    } else {
        g.fillStyle = '#0008';
        g.beginPath();
        g.arc(1, 3, r + 1.5, 0, TAU);
        g.fill();
    }
    if (gold) {
        g.strokeStyle = '#ffd866';
        g.lineWidth = 2.5;
        disc(r + (open ? 1 : 4.5));
        g.stroke();
    }
    const k = open ? 0.86 : 1, base = open ? colour : mix(colour, '#2a1030', 0.3);
    const body = g.createRadialGradient(-r * 0.3, -r * 0.35, r * 0.1, 0, 0, r * k);
    body.addColorStop(0, mix(base, '#ffffff', open ? 0.5 : 0.3));
    body.addColorStop(0.45, base);
    body.addColorStop(1, mix(base, '#1a0618', 0.6));
    g.fillStyle = body;
    disc(r * k);
    g.fill();
    g.strokeStyle = open ? '#fff' : mix(base, '#1a0618', 0.7);
    g.lineWidth = open ? 2 : 1.4;
    g.stroke();
    if (symbol) {
        const [d, line] = SYMBOL[symbol], p = new Path2D(d), s = (r * k * 1.22) / 24;
        g.save();
        g.scale(s, s);
        g.translate(-12, -12);
        g.lineCap = g.lineJoin = 'round';
        if (line) {
            for (const [col, w] of [['#0007', 5.4], ['#fff', 3]]) {
                g.strokeStyle = col;
                g.lineWidth = w;
                g.stroke(p);
            }
        } else {
            g.strokeStyle = '#0006';
            g.lineWidth = 2.4;
            g.stroke(p);
            g.fillStyle = '#fff';
            g.fill(p, 'evenodd');
        }
        g.restore();
    }
    const shine = g.createLinearGradient(0, -r, 0, 0);
    shine.addColorStop(0, '#ffffffa8');
    shine.addColorStop(1, '#ffffff08');
    g.fillStyle = shine;
    g.beginPath();
    g.ellipse(0, -r * k * 0.52, r * k * 0.62, r * k * 0.33, 0, 0, TAU);
    g.fill();
    sprites.set(key, c);
    return c;
}

/** picture is a node's sprite and radius. */
function picture(n, open) {
    if (n.k === 'bead') return [blossom('#d987b0', null, SIZE.bead, open), SIZE.bead];
    if (n.k === 'lock') return [blossom('#4a3a48', 'lock', SIZE.lock, open), SIZE.lock];
    if (n.k === 'start') return [blossom('#f6e6f0', null, SIZE.start, open), SIZE.start];
    if (n.k === 'ability') {
        const a = abilities[n.id], r = a.big ? 25 : SIZE.ability;
        return [blossom(mix(COL[a.kind], '#ffffff', 0.12), a.big ? 'luck' : 'ability', r, open, !!a.big), r];
    }
    return [blossom(COL[stats[n.id].kind], n.id, SIZE.stat, open), SIZE.stat];
}

/**
 * The night behind the board. The sky (a gradient) and the stars (a repeating
 * tile) fill the window whatever its shape; the moon and the blossom under
 * the clusters are a picture painted once, EDGE wider than the board all round
 * so nothing on it is cut off.
 */
let night = null, sky = null, stars = null;
const EDGE = 160;
/** Twigs and their buds along the branches, as paths. */
let twigs = null, buds = null;
function paintNight() {
    const c = document.createElement('canvas'), W = B.w, H = B.h, rnd = seeded(77);
    c.width = W / 2 + EDGE;
    c.height = H / 2 + EDGE;
    const g = c.getContext('2d');
    g.scale(0.5, 0.5);
    g.translate(EDGE, EDGE);
    sky = x.createLinearGradient(0, 0, W * 0.2, H);
    sky.addColorStop(0, '#120a26');
    sky.addColorStop(0.45, '#2a1240');
    sky.addColorStop(1, '#6b2756');
    const tile = document.createElement('canvas'), T = 1400;
    tile.width = tile.height = T;
    const s = tile.getContext('2d');
    for (let i = 0; i < 230; i++) {
        const z = 1 + rnd() * 2.2;
        s.fillStyle = `rgba(255, 232, 246, ${0.1 + rnd() * 0.45})`;
        s.fillRect(rnd() * (T - 4), rnd() * (T - 4), z, z);
    }
    stars = x.createPattern(tile, 'repeat');
    let f;
    const m = N.find((n) => n.id === 'slopageddon'), R = 232;
    f = g.createRadialGradient(m.x, m.y, R * 0.9, m.x, m.y, R * 2.6);
    f.addColorStop(0, '#ffdcf05c');
    f.addColorStop(1, '#ffdcf000');
    g.fillStyle = f;
    g.fillRect(0, 0, W, H);
    f = g.createRadialGradient(m.x - 60, m.y - 70, 20, m.x, m.y, R);
    f.addColorStop(0, '#cdb2cf');
    f.addColorStop(1, '#8e6d9c');
    g.fillStyle = f;
    g.beginPath();
    g.arc(m.x, m.y, R, 0, TAU);
    g.fill();
    g.save();
    g.clip();
    for (const [a, b, r] of [[-90, -110, 46], [70, -60, 30], [100, 90, 54], [-60, 70, 38], [-150, 20, 26], [10, 160, 30]]) {
        g.fillStyle = '#7a5a8a55';
        g.beginPath();
        g.arc(m.x + a, m.y + b, r, 0, TAU);
        g.fill();
    }
    g.restore();
    // Clouds of blossom under each cluster.
    for (const [cx, cy, r] of B.clusters) {
        if (r === 168) continue; // the moon is behind that one
        f = g.createRadialGradient(cx, cy, 0, cx, cy, r + 50);
        f.addColorStop(0, '#ff8cc62b');
        f.addColorStop(0.7, '#ff8cc616');
        f.addColorStop(1, '#ff8cc600');
        g.fillStyle = f;
        g.beginPath();
        g.arc(cx, cy, r + 50, 0, TAU);
        g.fill();
        for (let i = 0; i < r / 3; i++) {
            const a = rnd() * TAU, d = r + 4 + rnd() * 40;
            g.save();
            g.translate(cx + Math.cos(a) * d, cy + Math.sin(a) * d);
            g.rotate(rnd() * TAU);
            g.fillStyle = `rgba(255, ${150 + rnd() * 70 | 0}, 210, ${0.16 + rnd() * 0.3})`;
            g.beginPath();
            g.ellipse(0, 0, 5.5, 3, 0, 0, TAU);
            g.fill();
            g.restore();
        }
    }
    night = c;
    twigs = new Path2D();
    buds = new Path2D();
    for (const e of E) {
        for (let i = 1; i < e.p.length; i++) {
            const [a, b] = [e.p[i - 1], e.p[i]], L = Math.hypot(b[0] - a[0], b[1] - a[1]);
            if (rnd() > L / 60) continue;
            const t = 0.3 + rnd() * 0.4, px = a[0] + (b[0] - a[0]) * t, py = a[1] + (b[1] - a[1]) * t;
            const ang = Math.atan2(b[1] - a[1], b[0] - a[0]) + (rnd() < 0.5 ? 1 : -1) * (0.6 + rnd() * 0.6), len = 12 + rnd() * 11;
            const qx = px + Math.cos(ang) * len, qy = py + Math.sin(ang) * len;
            twigs.moveTo(px, py);
            twigs.lineTo(qx, qy);
            for (const [ox, oy, r] of [[0, 0, 3.4], [-4 + rnd() * 8, -5, 2.4]]) {
                buds.moveTo(qx + ox + r, qy + oy);
                buds.arc(qx + ox, qy + oy, r, 0, TAU);
            }
        }
    }
}

const labelFont = (big) => `${big ? '700 19px' : '600 16px'} "Petrov Sans", sans-serif`;
const line = (path, layers) => {
    for (const [c, w] of layers) {
        x.strokeStyle = c;
        x.lineWidth = w;
        x.stroke(path);
    }
};

/** clamp keeps the board inside the window. */
function clamp() {
    const w = bd.clientWidth, h = bd.clientHeight;
    V.z = Math.max(Math.min(w / B.w, h / B.h), Math.min(2, V.z));
    const hw = w / 2 / V.z, hh = h / 2 / V.z;
    V.x = hw * 2 >= B.w ? B.w / 2 : Math.max(hw, Math.min(B.w - hw, V.x));
    V.y = hh * 2 >= B.h ? B.h / 2 : Math.max(hh, Math.min(B.h - hh, V.y));
}

let queued = false;
function draw() {
    if (queued) return;
    queued = true;
    requestAnimationFrame(() => {
        queued = false;
        if (B && bd.clientWidth) paint();
    });
}

function paint() {
    if (!night) paintNight();
    const d = Math.min(2, devicePixelRatio || 1), w = Math.round(bd.clientWidth * d), h = Math.round(bd.clientHeight * d);
    if (cv.width !== w || cv.height !== h) {
        cv.width = w;
        cv.height = h;
    }
    clamp();
    x.setTransform(1, 0, 0, 1, 0, 0);
    const k = V.z * d;
    x.setTransform(k, 0, 0, k, w / 2 - V.x * k, h / 2 - V.y * k);
    for (const f of [sky, stars]) {
        x.fillStyle = f;
        x.fillRect(V.x - w / 2 / k, V.y - h / 2 / k, w / k, h / k);
    }
    x.drawImage(night, -EDGE, -EDGE, B.w + EDGE * 2, B.h + EDGE * 2);
    x.lineJoin = x.lineCap = 'round';

    const lit = new Path2D(), bare = new Path2D(), way = new Path2D();
    const target = sel ?? hover;
    const w2 = me && target != null && !own.has(target) ? wayTo(target) : null;
    const onWay = new Set(w2 ? w2.path.slice(1).map((n, i) => `${Math.min(n, w2.path[i])}-${Math.max(n, w2.path[i])}`) : []);
    for (const e of E) {
        const trace = (p) => e.p.forEach((q, i) => (i ? p.lineTo(q[0], q[1]) : p.moveTo(q[0], q[1])));
        trace(own.has(e.a) && own.has(e.b) ? lit : bare);
        if (onWay.has(`${Math.min(e.a, e.b)}-${Math.max(e.a, e.b)}`)) trace(way);
    }
    if (V.z > 0.4) {
        line(twigs, [['#1c0b16', 4], ['#6d4148', 2.2]]);
        x.fillStyle = '#ff9fce';
        x.fill(buds);
    }
    line(bare, [['#1c0b16', 10], ['#6d4148', 6.8], ['#b07f7c', 1.7]]);
    line(lit, [['#ff8cc855', 20], ['#6b1f4a', 9.5], ['#ff8fc6', 6.5], ['#fff0f8', 2.2]]);
    x.setLineDash([9, 8]);
    line(way, [['#ffe08a', 3.6]]);
    x.setLineDash([]);

    for (const [i, lx, ly] of B.labels) {
        const n = N[i], a = abilities[n.id];
        x.strokeStyle = n.k === 'start' ? '#1c0b16' : a.big ? '#c99a2a' : '#a4568a';
        x.lineWidth = 4;
        x.beginPath();
        x.moveTo(n.x, n.y);
        x.lineTo(lx, ly);
        x.stroke();
    }
    N.forEach((n, i) => {
        const [pic, r] = picture(n, own.has(i));
        x.drawImage(pic, n.x - pic.size / 2, n.y - pic.size / 2, pic.size, pic.size);
        const near = me?.steps && !own.has(i) && cost(i) && ways?.dist[i] < 20000;
        if (!near && i !== sel && i !== hover) return;
        x.strokeStyle = i === sel || i === hover ? '#fff' : '#ffe08a';
        x.lineWidth = 2.6;
        x.setLineDash(i === sel || i === hover ? [] : [6, 5]);
        x.beginPath();
        x.arc(n.x, n.y, r + 6, 0, TAU);
        x.stroke();
        x.setLineDash([]);
    });
    x.textAlign = 'center';
    x.textBaseline = 'middle';
    if (V.z > 0.62) {
        x.font = '600 14px Rajdhani, sans-serif';
        x.lineWidth = 4;
        x.strokeStyle = '#1c0b1a';
        x.fillStyle = '#ffd9ea';
        for (const n of N) {
            if (n.k !== 'stat') continue;
            const t = amount(worth(n), stats[n.id].unit);
            x.strokeText(t, n.x + 18, n.y + 21);
            x.fillText(t, n.x + 18, n.y + 21);
        }
    }
    for (const [i, lx, ly] of B.labels) {
        const n = N[i], a = abilities[n.id], start = n.k === 'start', h2 = start ? 30 : 24;
        const t = start ? classes[n.id].name.toUpperCase() : a.name;
        x.font = labelFont(start);
        const wide = x.measureText(t).width + 20;
        x.fillStyle = start ? '#1c0b1a' : a.big ? '#7a5710' : '#7a2c62';
        x.strokeStyle = own.has(i) ? '#fff' : start ? COL[classes[n.id].kind] : a.big ? '#ffd866' : '#e58ec4';
        x.lineWidth = 2;
        x.beginPath();
        x.roundRect(lx - wide / 2, ly - h2 / 2, wide, h2, 7);
        x.fill();
        x.stroke();
        x.fillStyle = '#fff';
        x.fillText(t, lx, ly + 1);
    }
    // Everyone's pieces: name tags over their node, stacked where they meet; yours on top.
    const stack = {};
    const pin = (i, name, colour, mine) => {
        const n = N[i], up = stack[i] = (stack[i] || 0) + 1, s = Math.max(1, 0.75 / V.z);
        const y = n.y - 22 - 28 * s * (up - 0.5);
        x.font = `700 ${15 * s}px "Petrov Sans", sans-serif`;
        const wide = x.measureText(name).width + 14 * s;
        x.fillStyle = mine ? '#d02c84' : '#1c0b1a';
        x.strokeStyle = mine ? '#fff' : colour;
        x.lineWidth = 2.4 * s;
        x.beginPath();
        x.roundRect(n.x - wide / 2, y - 12 * s, wide, 24 * s, 6 * s);
        x.fill();
        x.stroke();
        if (up === 1) {
            x.beginPath();
            x.moveTo(n.x - 6 * s, y + 12 * s);
            x.lineTo(n.x + 6 * s, y + 12 * s);
            x.lineTo(n.x, y + 20 * s);
            x.fillStyle = mine ? '#fff' : colour;
            x.fill();
        }
        x.fillStyle = mine ? '#fff' : mix(colour, '#ffffff', 0.45);
        x.fillText(name, n.x, y + s);
    };
    if (me) pin(me.pos, 'YOU', '#fff', true);
    for (const p of pieces) pin(p.pos, p.name, COL[classes[p.class].kind], false);
}

/* ---- Moving about ---- */

function centre(i, z) {
    V = { x: N[i].x, y: N[i].y, z };
    draw();
}
function findMe() { if (me?.class) centre(me.pos, Math.max(0.85, placed ? V.z : 0)); }
function wholeBoard() {
    V = { x: B.w / 2, y: B.h / 2, z: 0 };
    draw();
}
for (const b of document.querySelectorAll('.grid-zoom button')) {
    b.addEventListener('click', () => {
        if (!B) return;
        if (b.dataset.zoom === 'me') findMe();
        else if (b.dataset.zoom === 'all') wholeBoard();
        else {
            V.z *= Number(b.dataset.zoom);
            draw();
        }
    });
}
const at = (e) => {
    const r = bd.getBoundingClientRect();
    return [(e.clientX - r.left - r.width / 2) / V.z + V.x, (e.clientY - r.top - r.height / 2) / V.z + V.y];
};
/** nodeAt is the node under the pointer, with a finger's width of slack. */
function nodeAt(e) {
    if (!B) return null;
    const [a, b] = at(e);
    let got = null, best = Math.max(24, (e.pointerType === 'touch' ? 20 : 12) / V.z);
    N.forEach((n, i) => {
        const d = Math.hypot(n.x - a, n.y - b);
        if (d < best) {
            best = d;
            got = i;
        }
    });
    return got;
}
const fingers = new Map();
let moved = 0;
cv.addEventListener('pointerdown', (e) => {
    cv.setPointerCapture(e.pointerId);
    fingers.set(e.pointerId, [e.clientX, e.clientY]);
    if (fingers.size === 1) moved = 0;
});
cv.addEventListener('pointermove', (e) => {
    if (!B) return;
    const was = fingers.get(e.pointerId);
    if (!was) {
        const h = nodeAt(e);
        if (h !== hover) {
            hover = h;
            cv.style.cursor = h == null ? '' : 'pointer';
            drawInfo();
            draw();
        }
        return;
    }
    const other = [...fingers].find(([id]) => id !== e.pointerId)?.[1];
    if (other) {
        V.z *= Math.hypot(e.clientX - other[0], e.clientY - other[1]) / (Math.hypot(was[0] - other[0], was[1] - other[1]) || 1);
        moved = 99;
    } else {
        V.x -= (e.clientX - was[0]) / V.z;
        V.y -= (e.clientY - was[1]) / V.z;
        moved += Math.abs(e.clientX - was[0]) + Math.abs(e.clientY - was[1]);
    }
    fingers.set(e.pointerId, [e.clientX, e.clientY]);
    draw();
});
cv.addEventListener('pointercancel', (e) => fingers.delete(e.pointerId));
cv.addEventListener('pointerup', (e) => {
    fingers.delete(e.pointerId);
    if (moved >= 7) return;
    sel = nodeAt(e); // pressing only picks it: walking there is the button's job
    hover = null;
    note = '';
    drawInfo();
    draw();
});
cv.addEventListener('pointerleave', () => {
    if (hover == null || fingers.size) return;
    hover = null;
    drawInfo();
    draw();
});
bd.addEventListener('wheel', (e) => {
    if (!B || e.target.closest('.grid-info')) return;
    e.preventDefault();
    const [a, b] = at(e), z = V.z;
    V.z *= Math.exp(-e.deltaY * (e.deltaMode ? 0.04 : 0.0014));
    clamp();
    V.x = a + ((V.x - a) * z) / V.z;
    V.y = b + ((V.y - b) * z) / V.z;
    draw();
}, { passive: false });
new ResizeObserver(() => { if (B) draw(); }).observe(bd);

/* ---- Falling petals ---- */

const pc = $('#grid-petals');
let petalTimer = 0, petals = [];
/** startPetals lets a few petals drift over the board, 20 frames a second; not in Ed Mode or with reduced motion. */
function startPetals() {
    if (petalTimer || reduced()) return;
    petals = Array.from({ length: 26 }, () => ({ x: Math.random(), y: Math.random(), s: 3 + Math.random() * 4, v: 0.3 + Math.random() * 0.5, a: Math.random() * TAU }));
    const c = pc.getContext('2d');
    const tick = () => {
        petalTimer = setTimeout(tick, 50);
        if (!live() || document.documentElement.classList.contains('still')) return;
        const w = bd.clientWidth, h = bd.clientHeight;
        if (pc.width !== w || pc.height !== h) {
            pc.width = w;
            pc.height = h;
        }
        c.clearRect(0, 0, w, h);
        for (const p of petals) {
            p.a += 0.035;
            p.y += (p.v * 1.6) / h;
            p.x += (0.5 + Math.sin(p.a) * 0.8) / w;
            if (p.y > 1.03) p.y = -0.03;
            if (p.x > 1.03) p.x = -0.03;
            c.save();
            c.translate(p.x * w, p.y * h);
            c.rotate(p.a);
            c.scale(1, 0.45 + 0.4 * Math.abs(Math.sin(p.a * 1.7)));
            c.fillStyle = '#ffc4e0b0';
            c.beginPath();
            c.ellipse(0, 0, p.s, p.s * 0.6, 0, 0, TAU);
            c.fill();
            c.restore();
        }
    };
    tick();
}
function stopPetals() {
    clearTimeout(petalTimer);
    petalTimer = 0;
}
