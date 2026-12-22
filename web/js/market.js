/** Spending slopcoin: the shop, the Melting Pot and the Slop Exchange. */
import { $, ago, clock, confirmTwice, el, fmt, nums, short, timeLeft } from './util.js';
import { state } from './state.js';
import { act } from './api.js';
import { closePin, pinCard, pinned, tip, tipCard } from './tips.js';
import { icon, itemCard } from './items.js';
import { markMore } from './page.js';

/** potButton adds "Pot" to a bag stack that can go into the Melting Pot. */
export function potButtons(row, it, count) {
    if (!state?.me || it.equipped) return;
    if (it.kind !== 'weapon') {
        // Copies from the pot's own chests stack with the rest, but can't go back in.
        const can = state.me.items.filter((i) => i.thing === it.thing && !i.equipped && i.pot);
        if (!can.length) return;
        it = can[0];
        count = can.length;
    }
    if (!it.pot) return;
    const b = el('button', 'forge', 'Pot');
    tip(b, `Put ${it.name} into the Melting Pot: ${it.pot} point${it.pot === 1 ? '' : 's'}${it.kind === 'weapon' ? '' : ' each'}.`).tabIndex = 0;
    b.addEventListener('click', () => potDialog(it, count));
    row.append(b);
}

/** POTS is each pot's heading and what goes in it. */
const POTS = { powerup: ['Power-ups', 'power-ups'], artefact: ['Artefacts', 'artefacts'], weapon: ['Weapons', 'weapons'] };

/** makes is what a melt gives: "3 Rare Artefact Chests". */
const makes = (p, t) => `${p.makes} ${t.name}s`;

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
    const opts = count > 1 ? [1, count] : [1];
    for (const n of opts) {
        const after = p.points + n * it.pot;
        const { best } = potTier(p, after);
        const b = el('button', 'forge-opt');
        b.type = 'button';
        const what = el('span', 'fo-what');
        what.append(nums(el('span', 'fo-in'), n === count && n > 1 ? `All ${n}` : `${n}`));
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
        tip(help, 'Put power-ups, artefacts or weapons in from your bag (the Pot button) for points: rarer ones are worth more. Melt empties a pot into three of the best chest its points reach; anything past that chest is lost, so save up for a better one. What comes out can\'t go back in.').tabIndex = 0;
    }
    const ul = $('#pots');
    ul.replaceChildren();
    for (const p of st.pots || []) {
        const { best, next } = potTier(p, p.points);
        const li = el('li', 'pot');
        const shown = best || p.tiers[0];
        const pic = el('img', `pot-chest${best ? '' : ' dim'}`);
        pic.src = `/sprites/items/${shown.chest}.png`;
        pic.alt = '';
        const body = el('div', 'pot-body');
        const head = el('div', 'pot-head');
        head.append(el('span', 'pot-name', POTS[p.kind][0]),
            nums(el('span', 'pot-pts'), `${fmt(p.points)} pts`));
        // One segment per chest; each fills as the pot climbs from the chest below.
        const bar = el('div', 'pot-bar');
        let lo = 0;
        for (const t of p.tiers) {
            const seg = el('span', 'pot-seg');
            const f = Math.max(0, Math.min(1, (p.points - lo) / (t.points - lo)));
            seg.style.setProperty('--f', String(f));
            if (f >= 1) seg.classList.add('full');
            tip(seg, `${makes(p, t)}${t.key ? ' and their keys' : ''}: ${fmt(t.points)} points`);
            bar.append(seg);
            lo = t.points;
        }
        const note = el('div', 'pot-note');
        if (best) nums(note, `Makes ${makes(p, best)}${next ? ` · ${fmt(next.points - p.points)} more for ${next.name.replace(/ ((Power-up|Artefact) Chest|Crate)$/, '')}` : ''}`);
        else nums(note, p.points ? `${fmt(shown.points - p.points)} more points for ${makes(p, shown)}` : `Put ${POTS[p.kind][1]} in from your bag (the Pot button)`);
        body.append(head, bar, note);
        const melt = el('button', 'pot-melt', 'Melt');
        melt.type = 'button';
        melt.disabled = !best;
        if (best) {
            tip(melt, next ? `Empties the pot into ${makes(p, best)}. The ${fmt(p.points - best.points)} points past it are lost.` : `Empties the pot into ${makes(p, best)}.`);
            melt.addEventListener('click', () => (p.points > best.points && next
                ? confirmTwice(melt, 'Sure?', () => act('/api/pot/melt', { kind: p.kind }, melt))
                : act('/api/pot/melt', { kind: p.kind }, melt)));
        }
        li.append(pic, body, melt);
        ul.append(li);
    }
}

/** The shop's crates and chests start folded (U18); opening them is remembered. */
const SHOP_KEY = 'slop:shop-chests';

/** drawShop lists what slopcoin buys in two groups (U18): the everyday
 * things (kits, keys, today's deal) open, the crates and chests folded to a
 * line with their count and prices. Each is a short row, its full card on
 * hover and pinned open (blurb whole, with Buy) on a click or tap. */
export function drawShop(st, me) {
    nums($('#shop-coins'), `${fmt(me.slopcoin)} slopcoin`);
    const ul = $('#shop-list');
    // A card pinned open stays open across a redraw (coins came in), on the new row.
    const open = pinned && ul.contains(pinned.li) ? pinned.li.dataset.thing : '';
    if (open) closePin();
    ul.replaceChildren();
    const chests = st.shop.filter((x) => x.kind === 'chest' && !x.deal);
    const everyday = [...st.shop.filter((x) => x.deal), ...st.shop.filter((x) => x.kind !== 'chest' && !x.deal)];
    const shut = localStorage.getItem(SHOP_KEY) !== 'open';
    const row = (s) => {
        const r = shopCard(s, me);
        r.classList.add('row');
        tipCard(r, () => shopCard(s, me));
        r.dataset.thing = s.thing;
        r.setAttribute('role', 'button');
        r.setAttribute('aria-expanded', 'false');
        r.addEventListener('click', (ev) => {
            if (ev.target.closest('button')) return; // Buy buys; the rest of the row opens the card
            if (pinned?.li === r) closePin();
            else pinCard(r, () => shopCard(s, me));
        });
        r.addEventListener('keydown', (ev) => {
            if (ev.target === r && (ev.key === 'Enter' || ev.key === ' ')) { ev.preventDefault(); r.click(); }
        });
        const li = el('li');
        li.append(r);
        return li;
    };
    for (const s of everyday) ul.append(row(s));
    if (chests.length) {
        const prices = chests.map((x) => x.price);
        const head = el('li', 'shop-fold');
        const t = el('button', 'shop-toggle');
        t.type = 'button';
        t.setAttribute('aria-expanded', String(!shut));
        t.append(el('span', 'st-name', 'Crates and chests'), nums(el('span', 'tag'), `${chests.length} · ${short(Math.min(...prices))}–${short(Math.max(...prices))}`));
        t.addEventListener('click', () => {
            localStorage.setItem(SHOP_KEY, shut ? 'open' : 'shut');
            closePin();
            drawShop(st, me);
            markMore();
        });
        head.append(t);
        ul.append(head);
        if (!shut) for (const s of chests) ul.append(row(s));
    }
    if (open) {
        const r = ul.querySelector(`[data-thing="${open}"]`);
        if (r) pinCard(r, () => shopCard(st.shop.find((x) => x.thing === open), me));
    }
}

/** shopCard is one thing in the shop: sprite, name, blurb and Buy. */
function shopCard(s, me) {
    const box = el('div', 'item shop-item');
    const head = el('div', 'item-head');
    const i = icon({ kind: 'kit', thing: s.thing });
    if (i) head.append(i);
    head.append(el('div', 'item-name', s.name));
    if (s.deal) {
        box.classList.add('deal');
        head.append(el('span', 'deal-tag', 'Today'));
    }
    box.append(head, el('div', 'lines', s.desc));
    const row = el('div', 'item-actions');
    const b = nums(el('button'), `Buy · ${fmt(s.price)}`);
    b.disabled = me.slopcoin < s.price || (s.deal && me.deal_bought);
    if (s.deal && me.deal_bought) b.title = 'Bought today: a new deal at midnight (UTC)';
    else if (b.disabled) b.title = `Costs ${fmt(s.price)} slopcoin`;
    b.addEventListener('click', () => act('/api/buy', { thing: s.thing }, b));
    row.append(b);
    box.append(row);
    return box;
}

/* ---- The Slop Exchange ---- */

/** Listing lengths a seller can pick, in hours (matching ListingHours). */
const LISTING_HOURS = [1, 6, 12, 24, 48];

/** Each listing's countdown and when it ends, ticked once a second. */
let auctionClocks = [];
setInterval(() => {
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
    const blurb = el('p', 'muted', 'Sell it to the game now, or put it on the Slop Exchange at your own price for another player to buy.');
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
            field('Length', hours),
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
