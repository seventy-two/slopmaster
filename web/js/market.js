/** Spending slopcoin: the shop, the Melting Pot and the Slop Exchange. */
import { ed } from './pfx.js';
import { $, ago, clock, confirmTwice, el, fmt, nums, short, timeLeft } from './util.js';
import { state } from './state.js';
import { act } from './api.js';
import { closePin, pinCard, pinned, tip, tipCard } from './tips.js';
import { icon, itemCard } from './items.js';

/** potButton adds "Pot" to a bag stack that can go into the Melting Pot. */
export function potButtons(row, it, count) {
    if (!state?.me || it.equipped) return;
    if (!it.pot) return;
    const b = el('button', 'forge', 'Pot');
    tip(b, `Put ${it.name} into the Melting Pot: ${it.pot} point${it.pot === 1 ? '' : 's'}${it.kind === 'weapon' ? '' : ' each'}.`).tabIndex = 0;
    b.addEventListener('click', () => potDialog(it, count));
    row.append(b);
}

/** POTS is each pot's heading and what goes in it. */
const POTS = { powerup: ['Power-ups', 'power-ups'], artefact: ['Artefacts', 'artefacts'], weapon: ['Weapons', 'weapons'] };

/** makes is what a melt gives: "a Rare Artefact Chest", "3 Ancient Crates". */
const makes = (p, t) => (p.makes > 1 ? `${p.makes} ${t.name}s` : `${/^[AEIOU]/.test(t.name) ? 'an' : 'a'} ${t.name}`);

/** potOf is the player's pot for a bag item's kind. */
const potOf = (kind) => (state?.pots || []).find((p) => p.kind === kind);

/** potTier is the best chest `points` make in a pot, and the next one up. */
function potTier(p, points) {
    let best = null;
    let next = null;
    for (const t of p.tiers) {
        if (points >= t.points) best = t;
        else if (!next) next = t;
    }
    return { best, next };
}

/** potDialog asks how many of a stack go into the pot, and shows what that makes. */
function potDialog(it, count) {
    const d = $('#sell-dialog');
    const p = potOf(it.kind) || { points: 0, tiers: [] };
    d.replaceChildren(el('h2', '', `${it.name} into the Melting Pot`));
    const list = el('div', 'forge-list');
    // With two, "all but 1" is the same as 1.
    const opts = count > 2 ? [1, count - 1, count] : count > 1 ? [1, count] : [1];
    for (const n of opts) {
        const after = p.points + n * it.pot;
        const { best } = potTier(p, after);
        const b = el('button', 'forge-opt');
        b.type = 'button';
        const what = el('span', 'fo-what');
        what.append(nums(el('span', 'fo-in'), n === 1 ? '1' : n === count ? `All ${n}` : 'All but 1'));
        const text = el('span', 'fo-text');
        text.append(nums(el('b', ''), `+${fmt(n * it.pot)} points (${fmt(after)} in the pot)`),
            el('small', '', best ? `Melting then makes ${makes(p, best)}` : `Melting needs ${p.tiers[0]?.points ?? 20} points`));
        what.append(text);
        b.append(what);
        b.addEventListener('click', () => {
            d.close();
            if (it.kind === 'weapon') act('/api/pot/weapons', { id: it.id });
            else act('/api/pot/add', { thing: it.thing, n: n === count ? 0 : n });
        });
        list.append(b);
    }
    const cancel = el('button', 'quiet', 'Cancel');
    cancel.addEventListener('click', () => d.close());
    d.append(el('p', 'muted', `What goes in can't come out. ${it.name} is worth ${it.pot} point${it.pot === 1 ? '' : 's'}.${it.powerups?.length ? ` The ${it.powerups.length} power-up${it.powerups.length === 1 ? '' : 's'} slotted into it go${it.powerups.length === 1 ? 'es' : ''} too, for nothing.` : ''}`), list, cancel);
    d.showModal();
}

/** drawPots fills the Melting Pot card: each pot's points, a bar to its next chest, and Melt. */
export function drawPots(st) {
    const help = $('#pot-help');
    if (!help.dataset.tip) {
        help.dataset.tip = '1';
        tip(help, 'Press Pot on spare things in your bag to put them in for points. Rarer ones are worth more. Melt turns the pot into the best chest you\'ve reached, and any points past it are lost. Guns from the pot\'s own crates can\'t go back in.').tabIndex = 0;
    }
    const ul = $('#pots');
    ul.replaceChildren();
    for (const p of st.pots || []) {
        const { best, next } = potTier(p, p.points);
        const li = el('li', 'pot');
        const head = el('div', 'pot-head');
        const pts = nums(el('span', 'pot-pts'), `${fmt(p.points)} points`);
        // Its chests on a track that fills as the pot does: lit once you've
        // reached them, gold for the one you'd get now.
        const track = el('div', 'pot-track');
        let lo = 0, fill = 0;
        for (const t of p.tiers) {
            fill += Math.max(0, Math.min(1, (p.points - lo) / (t.points - lo))) / p.tiers.length;
            lo = t.points;
            const c = el('div', `pot-chest${p.points >= t.points ? ' ok' : ''}${t === best ? ' now' : ''}`);
            const pic = el('img');
            pic.src = `/sprites/items/${t.chest}.png`;
            pic.alt = '';
            c.append(pic, el('span', 'n', fmt(t.points)));
            const short = t.points - p.points;
            tip(c, `${makes(p, t)}${t.key ? (p.makes > 1 ? ' and their keys' : ' and its key') : ''}: ${fmt(t.points)} points${t === best ? '. This is what you\'d get now.' : short > 0 ? `, ${fmt(short)} to go.` : '.'}`.replace(/^a/, 'A'));
            track.append(c);
        }
        track.style.setProperty('--f', String(fill));
        const melt = el('button', 'pot-melt', 'Melt');
        melt.type = 'button';
        melt.disabled = !best;
        if (best) {
            tip(melt, next ? `Empties the pot into ${makes(p, best)}. The ${fmt(p.points - best.points)} points past it are lost.` : `Empties the pot into ${makes(p, best)}.`);
            melt.addEventListener('click', () => (p.points > best.points && next
                ? confirmTwice(melt, 'Sure?', () => act('/api/pot/melt', { kind: p.kind }, melt))
                : act('/api/pot/melt', { kind: p.kind }, melt)));
        }
        head.append(el('span', 'pot-name', POTS[p.kind][0]), pts, melt);
        li.append(head, track);
        ul.append(li);
    }
}

/** COUNTER is the shop's grid of crates and chests: a kind a row, better ones to the right. */
const COUNTER = [
    ['Weapons', 'crate', 'crate7', 'crate8', 'crate9'],
    ['Power-ups', 'pupchest', 'pupchest2', 'pupchest3'],
    ['Artefacts', 'artchest', 'artchest2', 'artchest3'],
];

/** price is a price short enough for a small button: "300", "2,500", "15k". */
const price = (n) => (n >= 10000 && n % 1000 === 0 ? `${n / 1000}k` : fmt(n));

/**
 * drawShop lays the shop out as a counter: today's deal, the crates and
 * chests as a grid, then kits and keys. Each is its picture and price (faded
 * when you can't afford it), its full card on hover, pinned open with Buy on
 * a click or tap: one stray click can't spend 150,000.
 */
export function drawShop(st, me) {
    nums($('#shop-coins'), `${fmt(me.slopcoin)} slopcoin`);
    const box = $('#shop-list');
    // A card pinned open stays open across a redraw (coins came in), on the new button.
    // Its focused button too, so the keyboard can buy again.
    const open = pinned && box.contains(pinned.li) ? pinned.li.dataset.thing : '';
    const focus = open ? [...pinned.box.querySelectorAll('button')].indexOf(document.activeElement) : -1;
    if (open) closePin();
    box.replaceChildren();
    const goods = st.shop.filter((x) => !x.deal);
    const cell = (s) => {
        const b = el('button', `sc-cell${me.slopcoin < s.price ? ' no' : ''}`);
        b.type = 'button';
        b.dataset.thing = s.thing;
        b.setAttribute('aria-expanded', 'false');
        b.setAttribute('aria-label', `${s.name}, ${fmt(s.price)} slopcoin`);
        const i = icon({ kind: 'kit', thing: s.thing });
        if (i) b.append(i);
        b.append(el('span', 'n', price(s.price)));
        tipCard(b, () => shopCard(s, me));
        b.addEventListener('click', () => {
            if (pinned?.li === b) closePin();
            else pinCard(b, () => shopCard(s, me));
        });
        return b;
    };
    const deal = st.shop.find((x) => x.deal);
    if (deal) box.append(dealBox(deal, me));
    const grid = el('div', 'sc-grid');
    const placed = new Set();
    for (const [name, ...things] of COUNTER) {
        grid.append(el('span', 'sc-kind', name));
        things.forEach((thing) => {
            const s = goods.find((x) => x.thing === thing);
            if (!s) return;
            placed.add(s);
            grid.append(cell(s));
        });
        for (let n = things.length; n < 4; n++) grid.append(el('span', 'sc-gap'));
    }
    const kits = el('div', 'sc-kits');
    for (const s of goods) if (!placed.has(s)) kits.append(cell(s));
    box.append(grid, kits);
    if (open) {
        const b = box.querySelector(`[data-thing="${open}"]`);
        if (b) {
            pinCard(b, () => shopCard(goods.find((x) => x.thing === open), me));
            pinned.box.querySelectorAll('button')[focus]?.focus({ preventScroll: true });
        }
    }
}

/** dealBox is today's deal, along the top of the shop. */
function dealBox(s, me) {
    const box = el('div', 'sc-deal');
    const i = icon({ kind: 'kit', thing: s.thing });
    if (i) box.append(i);
    const text = el('div');
    text.append(el('span', 'sc-lab', 'Today\'s deal'), el('b', '', s.name), el('span', 'sc-desc', s.desc));
    box.append(text, buyButton(s, me, me.deal_bought ? 'Bought' : fmt(s.price)));
    return box;
}

/** buyButton buys n of s; off when it's too dear, or today's deal is gone. */
function buyButton(s, me, label, n = 1) {
    const b = nums(el('button'), label);
    b.disabled = me.slopcoin < s.price * n || (s.deal && me.deal_bought);
    if (s.deal && me.deal_bought) b.title = 'Bought today: a new deal at midnight (UTC)';
    else if (b.disabled) b.title = `Costs ${fmt(s.price * n)} slopcoin`;
    b.addEventListener('click', () => act('/api/buy', { thing: s.thing, n }, b));
    return b;
}

/** shopCard is one thing in the shop: sprite, name, blurb and Buy, for one, five or ten. It stays open to buy more. */
function shopCard(s, me) {
    const box = el('div', 'item shop-item');
    const head = el('div', 'item-head');
    const i = icon({ kind: 'kit', thing: s.thing });
    if (i) head.append(i);
    head.append(el('div', 'item-name', s.name));
    box.append(head, el('div', 'lines', s.desc));
    const row = el('div', 'item-actions');
    for (const n of [1, 5, 10]) {
        const b = buyButton(s, me, `Buy ${n}`, n);
        b.append(el('span', 'n', short(s.price * n)));
        row.append(b);
    }
    box.append(row);
    return box;
}

/* ---- The Slop Exchange ---- */

/** Listing lengths a seller can pick, in hours (matching ListingHours). */
const LISTING_HOURS = [1, 6, 12, 24, 48];

/** Each listing's countdown and when it ends, ticked once a second. */
let auctionClocks = [];
let clockBeat = 0;
setInterval(() => {
    if (document.hidden || (ed() && ++clockBeat % 10)) return;
    for (const c of auctionClocks) c.e.textContent = auctionLeft(Math.max(0, (c.ends - Date.now()) / 1000));
}, 1000);

/** auctionLeft is "2 h 5 min", "12 min" or, at the very end, "45 s". */
function auctionLeft(secs) {
    if (secs <= 0) return 'ending';
    return secs < 60 ? `${Math.ceil(secs)} s` : timeLeft(secs);
}

/** drawExchange lists the power-ups for sale (cheapest first for each) and the newest sales. */
export function drawExchange(st, me) {
    const ls = st.exchange || [];
    nums($('#exchange-count'), ls.length ? `${ls.length} for sale` : '');
    $('#exchange-empty').hidden = ls.length > 0;
    $('#exchange-empty').textContent = me
        ? 'Nothing for sale. Press Sell on a power-up in your bag to put it up here.'
        : 'Nothing for sale just now.';
    const ul = $('#listings');
    ul.replaceChildren();
    auctionClocks = [];
    for (const l of ls) {
        const it = l.item;
        // One compact row: sprite, name and seller, then price, time left and Buy.
        const box = el('div', `item listing pu${l.mine ? ' mine' : ''}`);
        if (it.color) box.style.setProperty('--pc', it.color);
        const head = tipCard(el('div', 'item-head'), () => itemCard(it));
        const i = icon(it, 1);
        if (i) head.append(i);
        const text = el('div', 'ltext');
        const nm = el('div', 'item-name', it.name);
        nm.style.color = `color-mix(in srgb, ${it.color}, var(--ink) var(--pc-ink))`;
        const clock = el('span', 'left');
        auctionClocks.push({ e: clock, ends: Date.now() + l.left * 1000 });
        clock.textContent = auctionLeft(l.left);
        // A long seller's name is cut short; the time left always shows.
        const who = el('div', 'who-line');
        const seller = el('span', 'seller', l.mine ? 'Yours' : l.seller);
        if (!l.mine) seller.title = l.seller;
        who.append(seller, '·', clock);
        text.append(nm, who);
        head.append(text);
        box.append(head);
        if (me) box.append(listingActions(l, me));
        else box.append(nums(el('span', 'bid'), fmt(l.price)));
        const li = el('li');
        li.append(box);
        ul.append(li);
    }
    const news = $('#exchange-news');
    news.replaceChildren(...(st.exchange_news || []).map((e) => {
        const li = el('li');
        li.append(el('span', '', e.text.replace(/^🏷️\s*/, '')), el('span', 'n', ago(e.at)));
        return li;
    }));
}

/** listingActions: the seller can take it back; others buy it at the price. */
function listingActions(l, me) {
    const row = el('div', 'item-actions');
    if (l.mine) {
        const b = el('button', '', 'Take back');
        b.title = 'Take it off the Exchange and put it back in your bag';
        b.addEventListener('click', () => confirmTwice(b, 'Take it back?', () => act('/api/exchange/withdraw', { id: l.id }, b)));
        row.append(b);
        return row;
    }
    const b = nums(el('button', 'buy-now'), `Buy · ${fmt(l.price)}`);
    b.disabled = me.slopcoin < l.price;
    if (b.disabled) b.title = `Costs ${fmt(l.price)} slopcoin; you have ${fmt(me.slopcoin)}`;
    b.addEventListener('click', () => confirmTwice(b, `Pay ${fmt(l.price)}?`, () => act('/api/exchange/buy', { id: l.id }, b)));
    row.append(b);
    return row;
}

/** sellDialog asks how to sell a power-up: to the game now, or on the Exchange at a price. */
export function sellDialog(it) {
    const d = $('#sell-dialog');
    d.replaceChildren();
    // A power-up in its own colour, as on its tile in the bag.
    const card = el('div', it.kind === 'powerup' ? 'item powerup' : `item r${it.rarity}`);
    if (it.color) card.style.setProperty('--pc', it.color);
    const head = el('div', 'item-head');
    const i = icon(it);
    if (i) head.append(i);
    head.append(el('div', 'item-name', it.name));
    card.append(head);
    d.append(el('h2', '', 'Sell'), card);

    const choose = el('div', 'sell-choices');
    const now = nums(el('button'), `Sell now · ${fmt(it.sell)}`);
    now.addEventListener('click', () => {
        d.close();
        act('/api/sell', { id: it.id });
    });
    const list = el('button', 'primary', 'Put it on the Exchange');
    choose.append(now, list);
    const blurb = el('p', 'muted', 'Sell it to the game now, or set your own price and let another player buy it.');
    const cancel = el('button', 'quiet', 'Cancel');
    cancel.addEventListener('click', () => d.close());
    d.append(blurb, choose, cancel);

    list.addEventListener('click', () => {
        const form = el('form', 'list-form');
        form.method = 'dialog';
        const field = (label, input, hint) => {
            const l = el('label', '');
            l.append(el('span', '', label), input);
            if (hint) l.append(el('small', 'muted', hint));
            return l;
        };
        const price = el('input');
        Object.assign(price, { type: 'number', min: 1, step: 1, required: true, value: Math.max(1, it.sell * 3) });
        price.inputMode = 'numeric';
        const hours = el('select');
        for (const h of LISTING_HOURS) {
            const o = el('option', '', `${h} hour${h === 1 ? '' : 's'}`);
            o.value = h;
            o.selected = h === 24;
            hours.append(o);
        }
        form.append(
            field('Price', price, `The game would pay ${fmt(it.sell)}. The first player to pay your price gets it.`),
            field('For sale for', hours),
        );
        const go = el('button', 'primary', 'List it');
        go.type = 'submit';
        const back = el('button', 'quiet', 'Cancel');
        back.type = 'button';
        back.addEventListener('click', () => d.close());
        const row = el('div', 'sell-choices');
        row.append(go, back);
        form.append(row);
        form.addEventListener('submit', (e) => {
            e.preventDefault();
            d.close();
            act('/api/exchange/list', { id: it.id, price: Math.floor(Number(price.value)), hours: Number(hours.value) });
        });
        blurb.replaceWith(form);
        choose.remove();
        cancel.remove();
        price.focus();
    });
    d.showModal();
}
