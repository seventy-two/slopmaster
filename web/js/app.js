/**
 * The Slopmaster page: draws the raid boss, the players bar, your own boss,
 * your gear and bag and the feed, and plays an effect for each new hit,
 * poison tick, Vorpal kill, boss kill and drop. The server pushes a notice
 * the moment there are new hits (/api/events); polling is only a fallback.
 *
 * This is the entry module: draw() puts each part of the page together from
 * the modules below, and the end of the file starts everything up.
 *
 *   util.js     small helpers: $, numbers, el, times
 *   state.js    what the page last drew (the state, what's been shown)
 *   api.js      fetching: poll, refresh, act (an action) and logout
 *   fx.js       effects: hits, kills, loot, chests, artefacts; toasts
 *   tips.js     hover tips, jargon terms, pinned cards
 *   items.js    item cards, sprites, power-up slots, DPC
 *   bossanim.js the bosses' moving pictures
 *   bosses.js   boss cards (raid and your own) and the top hitters
 *   raid.js     the raid boss's next attack, arrival clock and K.O. card
 *   players.js  the Players bar
 *   gear.js     your worn gear and the bag
 *   you.js      the You card: life, adrenaline, pet, finds, jobs, tips
 *   market.js   the shop, the Melting Pot and the Slop Exchange
 *   feed.js     Recent: the News, Chat and You tabs
 *   phone.js    phones: the menu, cards that open out, new drops
 *   page.js     phone tabs, the HUD strip, title, favicon, logo
 *   help.js     the Help and Changes views, and switching views
 *   wiki.js     the Wiki: reading, history and the editor (wikitext.js draws its text)
 *   season.js   the Season tab and the bestiary
 *   grid.js     the Slop Grid: the class picker and the board
 *   xmas.js     Christmas: the falling snow, and when it all comes down
 */
import { ed } from './pfx.js';
import { previewVorpal } from './vorpalcut.js';
import { $, el, fmt, live, nums, syncLoops } from './util.js';
import { knownItems, ko, lastEvent, lastHit, setKnownItems, setKo, setLastEvent, setLastHit, setState, state } from './state.js';
import { POLL_MS, logout, poll, refresh } from './api.js';
import { effects, youEffects } from './fx.js';
import { term, tip } from './tips.js';
import { drawBoss, drawMineFacts, drawSources, drawTop, drawTraits, weakMult } from './bosses.js';
import { KO_MS, drawThreat } from './raid.js';
import { drawPlayers } from './players.js';
import { drawGear, drawRetune } from './gear.js';
import { drawAdrenaline, drawFinds, drawJobs, drawLife, drawNextStep, lifeTip } from './you.js';
import { drawExchange, drawPots, drawShop } from './market.js';
import { drawFeed } from './feed.js';
import { drawHud, drawTitle, fitLogo, markMore, markTabs } from './page.js';
import { showTab } from './help.js';
import { drawCastStrip, loadCast } from './season.js';
import { gridNudge } from './grid.js';
import { drawDrops } from './phone.js';
import { startSnow } from './xmas.js';

/** What each section was last drawn from, as JSON. */
const drawn = new Map();

/** changed says whether `data` differs from what section `key` was last drawn from. */
function changed(key, data) {
    const s = JSON.stringify(data);
    if (drawn.get(key) === s) return false;
    drawn.set(key, s);
    return true;
}

/** render redraws the page from `st`, keeping the scroll where it was (the
 * panels are rebuilt by emptying them, which the browser can't anchor to). */
export function render(st) {
    const y = scrollY;
    draw(st);
    syncLoops();
    if (scrollY !== y) scrollTo(scrollX, y);
}

export function draw(st) {
    const prev = state;
    setState(st);
    const me = st.me;

    const who = $('#who');
    who.replaceChildren();
    if (me) {
        const out = el('button', '', 'Log out');
        out.addEventListener('click', logout);
        who.append(el('strong', '', me.name), el('span', 'coins', `${fmt(me.slopcoin)} slopcoin`), out);
    }

    // Logged out: How to play beside the raid boss (U19); the notice is
    // only for a link that has expired.
    const notice = $('#notice');
    const expired = new URLSearchParams(location.search).get('login') === 'expired';
    notice.hidden = !!me || !expired;
    notice.textContent = 'That link has expired. Ask Evelyn for a new one with /slop.';
    $('#how').hidden = !!me;
    if (!me) drawCastStrip();

    $('#everyone').textContent = `Everyone in ${st.channel}`;
    document.querySelectorAll('[data-channel]').forEach((e) => { e.textContent = st.channel; });
    $('main').classList.toggle('guest', !me);
    const mult = weakMult(me);
    drawBoss($('#raid'), st.raid);
    nums($('#raid-title'), `Raid ${fmt(st.raid.idx + 1)}`);
    drawTop(st.raid_top, me?.name);
    if (changed('players', [st.players, me?.id, me?.medkits])) drawPlayers(st.players, me?.id, me?.medkits || 0);
    $('#mine').hidden = !me;
    $('#gear').hidden = !me;
    $('#shop').hidden = !me;
    $('#pot').hidden = !me;
    $('#you').hidden = !me;
    document.querySelectorAll('.jump [data-me]').forEach((a) => { a.hidden = !me; });
    if (me) {
        drawBoss($('#mine'), me.boss);
        nums($('#mine-num'), `No. ${fmt(me.boss.idx + 1)}`);
        drawMineFacts(me.boss, st.threat);
        drawTraits($('#mine'), me.boss, mult);
        drawSources(me.boss_sources || []);
        drawNextStep(me);
        drawLife(me, prev?.me);
        lifeTip(st);
        drawAdrenaline(me);
        drawFinds(me);
        if (changed('jobs', me.jobs)) drawJobs(me);
        // The bag, gear and shop are redrawn only when they change, so a
        // focused button or a click isn't lost to someone else's message.
        if (changed('gear', me.items)) drawGear(me);
        drawRetune(st);
        if (changed('shop', [st.shop, me.slopcoin, me.deal_bought])) drawShop(st, me);
        if (changed('pots', st.pots)) drawPots(st);
    }
    // Redrawn only when an auction changes (not as its clock runs), so a bid being typed survives.
    const auctions = (st.exchange || []).map(({ left, ...l }) => l);
    if (changed('exchange', [auctions, st.exchange_news, me?.id, me?.slopcoin])) drawExchange(st, me);
    // A raid kill seen live: her K.O. card shows for a few seconds (U5).
    if (prev && st.raid.idx > prev.raid.idx && st.threat.arrives) {
        const k = st.kills.find((x) => x.kind === 'raid');
        setKo({ boss: prev.raid, finisher: k?.finisher || '', outcome: k?.outcome || '', until: Date.now() + KO_MS });
    }
    drawThreat(st, mult);
    drawDrops(st);
    drawFeed(st);

    if (lastHit !== null) {
        effects(prev, st);
        youEffects(prev, me, st);
    }
    drawHud(st, prev);
    drawTitle(st, prev);
    gridNudge(me);
    markTabs();
    markMore();
    setLastHit(st.hits.length ? st.hits[0].id : 0);
    setLastEvent(st.events.length ? st.events[0].id : 0);
    previewVorpal(st);
    if (me) setKnownItems(new Set(me.items.map((i) => i.id)));
}
fitLogo();

window.addEventListener('hashchange', showTab);
showTab();
loadCast();

// Battery: while the tab is hidden nothing is fetched or redrawn (a chat
// message anywhere in the server would otherwise refetch the whole state);
// coming back fetches once. Looping decorations pause when idle (html.still).
let stale = false;
let events = null;
poll();
setInterval(() => { if (live() && !(ed() && events)) poll(); }, POLL_MS);
document.addEventListener('visibilitychange', () => {
    if (ed()) listen(live()); // no connection held open in a hidden tab
    if (live() && stale) {
        stale = false;
        refresh();
    }
    settle();
});
/** listen opens (or closes) the server's stream of "something changed" notices. */
function listen(on) {
    if (!('EventSource' in window) || on === !!events) return;
    if (!on) {
        events.close();
        events = null;
        stale = true;
        return;
    }
    events = new EventSource('/api/events');
    events.onmessage = () => {
        if (!live()) stale = true;
        else if (ed()) refreshSlowly();
        else refresh();
    };
}
listen(true);

/** In Ed Mode everyone else's messages are gathered up: one fetch and redraw every 15 seconds at most. */
let slowTimer = 0, slowLast = 0;
function refreshSlowly() {
    if (slowTimer) return;
    slowTimer = setTimeout(() => {
        slowTimer = 0;
        slowLast = Date.now();
        if (live()) refresh();
        else stale = true;
    }, Math.max(0, slowLast + POLL_MS - Date.now()));
}

// Ed Mode's switch. It reloads: nothing already moving has to be hunted down.
const edButton = $('#ed-mode');
edButton.setAttribute('aria-pressed', String(ed()));
tip(edButton, ed() ? 'Ed Mode is on: nothing moves, and the page updates every 15 seconds. Press to turn it off.'
    : 'Turns off all animations and updates less often, to save battery.');
edButton.addEventListener('click', () => {
    try { localStorage.setItem('slop:ed', ed() ? '0' : '1'); } catch { return; }
    location.reload();
});

/** Five minutes with the window unfocused (or the tab hidden) stills the
    loops, but only on battery: a plugged-in machine (or a desktop, which
    reports itself as charging) keeps them running. Browsers without the
    Battery API (Firefox, Safari) keep the saver, as we can't tell. */
const IDLE_MS = 5 * 60 * 1000;
let idleTimer;
let onBattery = true;
navigator.getBattery?.().then(b => {
    const check = () => { onBattery = !b.charging; settle(); };
    b.addEventListener('chargingchange', check);
    check();
}).catch(() => {});
function settle() {
    clearTimeout(idleTimer);
    const away = onBattery && !(live() && document.hasFocus());
    if (!away) document.documentElement.classList.remove('still');
    else idleTimer = setTimeout(() => document.documentElement.classList.add('still'), IDLE_MS);
}
for (const e of ['pointerdown', 'keydown', 'focus', 'blur']) {
    window.addEventListener(e, settle, { passive: true });
}
settle();
startSnow();
